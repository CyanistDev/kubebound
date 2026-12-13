package store

// Portable backup: every table as JSON rows, the same format
// for SQLite and PostgreSQL, so a backup restores into either. Login sessions
// and login failures are not included. Helm chart archives only on request.
// Secrets stay as stored: password hashes, API-key hashes, and values
// encrypted with ENCRYPTION_KEYS (restoring needs the same keys).

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// Column kinds: how a value is read, written to JSON and restored.
const (
	kText     = "s"  // text / uuid
	kTextNull = "sn" // nullable text / uuid
	kInt      = "i"
	kBool     = "b"
	kTime     = "t"
	kTimeNull = "tn"
	kJSON     = "j" // jsonb / JSON text
	kBytes    = "x" // bytea / BLOB → base64
	kList     = "a" // text[] / JSON list
)

type backupColumn struct{ name, kind string }

type backupTable struct {
	name    string
	columns []backupColumn
}

func cols(spec string) []backupColumn {
	var out []backupColumn
	for _, part := range strings.Fields(spec) {
		name, kind, _ := strings.Cut(part, ":")
		out = append(out, backupColumn{name, kind})
	}
	return out
}

// backupTables in restore order (parents before children).
var backupTables = []backupTable{
	{"users", cols("id:s username:s display_name:s email:s source:s password_hash:sn is_admin:b failed_logins:i locked_until:tn created_at:t disabled:b last_login_at:tn")},
	{"user_groups", cols("user_id:s group_name:s")},
	{"local_groups", cols("name:s description:s created_at:t")},
	{"templates", cols("id:s name:s display_name:s description:s created_by:sn created_at:t updated_at:t tags:a")},
	{"template_versions", cols("template_id:s version:i spec:j published_at:tn created_at:t")},
	{"skus", cols("id:s name:s display_name:s description:s template_id:s template_version:i form:j settings:j published:b created_by:sn created_at:t updated_at:t")},
	{"grants", cols("object_type:s object_id:s subject_kind:s subject_id:s level:s")},
	{"clusters", cols("name:s display_name:s api_url:s ca_bundle:s token_enc:s created_at:t client_cert:s client_key_enc:s")},
	{"apps", cols("id:s name:s sku_id:s template_version:i cluster:s namespace:s created_namespace:b owner_id:s answers:j randoms_enc:s outputs_enc:s inventory:j state:s message:s created_at:t updated_at:t expires_at:tn pinned:b disabled_at:tn paused_replicas:j footprint:j decided_by:s decision_comment:s decided_at:tn")},
	{"role_bindings", cols("role:s subject_kind:s subject_id:s created_at:t")},
	{"quotas", cols("subject_kind:s subject_id:s limits:j note:s updated_at:t")},
	{"lifecycle_policies", cols("id:s name:s enabled:b scope:j age_basis:s age_days:i action:s grace_days:i created_at:t updated_at:t")},
	{"settings", cols("key:s value:j")},
	{"helm_charts", cols("id:s repo:s name:s version:s digest:s size:i archive:x source:s created_by:s created_at:t")},
	{"api_keys", cols("id:s user_id:s name:s prefix:s key_hash:x read_only:b expires_at:tn last_used_at:tn created_at:t")},
	{"audit_events", cols("id:i at:t actor:s ip:s action:s object:s result:s detail:s")},
}

// BackupFormat identifies backup files.
const BackupFormat = "kubebound-backup"

// BackupFormatVersion changes only when old files can no longer be restored.
const BackupFormatVersion = 1

// BackupHeader is the first part of a backup file.
type BackupHeader struct {
	Format        string    `json:"format"`
	FormatVersion int       `json:"formatVersion"`
	AppVersion    string    `json:"appVersion"`
	SchemaVersion int64     `json:"schemaVersion,omitempty"` // database version (newest migration); 0 in backups before 0.0.10
	Database      string    `json:"database"`
	CreatedAt     time.Time `json:"createdAt"`
	CreatedBy     string    `json:"createdBy"`
	HelmCharts    bool      `json:"helmCharts"` // chart archives included
	KeyCheck      string    `json:"keyCheck"`   // encrypted marker: restore needs the same keys
}

// WriteBackup streams the backup as JSON to w, one table at a time.
func (s *Store) WriteBackup(ctx context.Context, w io.Writer, h BackupHeader) error {
	h.Format, h.FormatVersion, h.Database = BackupFormat, BackupFormatVersion, s.kind
	version, err := s.schemaVersion(ctx)
	if err != nil {
		return err
	}
	h.SchemaVersion = version
	head, err := json.Marshal(h)
	if err != nil {
		return err
	}
	// {"format":…, …, "tables": {"users": [...], …}}
	if _, err := fmt.Fprintf(w, "%s,\"tables\":{", strings.TrimSuffix(string(head), "}")); err != nil {
		return err
	}
	for i, t := range backupTables {
		if t.name == "helm_charts" && !h.HelmCharts {
			continue
		}
		if i > 0 {
			io.WriteString(w, ",") //nolint:errcheck
		}
		fmt.Fprintf(w, "%q:[", t.name) //nolint:errcheck
		if err := s.writeTable(ctx, w, t); err != nil {
			return fmt.Errorf("backup %s: %w", t.name, err)
		}
		io.WriteString(w, "]") //nolint:errcheck
	}
	_, err = io.WriteString(w, "}}\n")
	return err
}

func (s *Store) writeTable(ctx context.Context, w io.Writer, t backupTable) error {
	names := make([]string, len(t.columns))
	for i, c := range t.columns {
		names[i] = c.name
	}
	rows, err := s.pool.Query(ctx, "SELECT "+strings.Join(names, ", ")+" FROM "+t.name)
	if err != nil {
		return err
	}
	defer rows.Close()
	first := true
	for rows.Next() {
		dest := make([]any, len(t.columns))
		for i, c := range t.columns {
			dest[i] = newDest(c.kind)
		}
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		row := make(map[string]any, len(t.columns))
		for i, c := range t.columns {
			row[c.name] = toJSONValue(c.kind, dest[i])
		}
		b, err := json.Marshal(row)
		if err != nil {
			return err
		}
		if !first {
			io.WriteString(w, ",") //nolint:errcheck
		}
		first = false
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	return rows.Err()
}

func newDest(kind string) any {
	switch kind {
	case kText:
		return new(string)
	case kTextNull:
		return new(*string)
	case kInt:
		return new(int64)
	case kBool:
		return new(bool)
	case kTime:
		return new(time.Time)
	case kTimeNull:
		return new(*time.Time)
	case kJSON:
		return new(json.RawMessage)
	case kBytes:
		return new([]byte)
	case kList:
		return new([]string)
	}
	panic("unknown column kind " + kind)
}

func toJSONValue(kind string, p any) any {
	switch kind {
	case kTime:
		return p.(*time.Time).UTC().Format(time.RFC3339Nano)
	case kTimeNull:
		if t := *p.(**time.Time); t != nil {
			return t.UTC().Format(time.RFC3339Nano)
		}
		return nil
	case kJSON:
		if raw := *p.(*json.RawMessage); len(raw) > 0 {
			return raw
		}
		return nil
	case kBytes:
		return base64.StdEncoding.EncodeToString(*p.(*[]byte))
	}
	return deref(p)
}

func deref(p any) any {
	switch v := p.(type) {
	case *string:
		return *v
	case **string:
		return *v
	case *int64:
		return *v
	case *bool:
		return *v
	case *[]string:
		return *v
	}
	return p
}

// Backup is a parsed backup file.
type Backup struct {
	BackupHeader
	Tables map[string][]map[string]json.RawMessage `json:"tables"`
}

// RestoreBackup replaces all data with the backup in one transaction (all or
// nothing). Sessions and login failures are cleared, so everyone logs in again.
// Without chart archives in the file, the stored Helm charts are kept.
func (s *Store) RestoreBackup(ctx context.Context, b *Backup) (map[string]int, error) {
	// A backup from a newer database may hold columns this version would drop: refuse before any change.
	files, err := s.migrationFiles()
	if err != nil {
		return nil, err
	}
	if _, known, err := migrationApps(files); err != nil {
		return nil, err
	} else if b.SchemaVersion > known {
		return nil, &BackupTooNewError{Have: b.SchemaVersion, Known: known, App: b.AppVersion}
	}
	upgradeOldBackup(b)
	counts := map[string]int{}
	err = s.inTx(ctx, func(tx querier) error {
		emptied := []string{"sessions", "login_failures"}
		for i := len(backupTables) - 1; i >= 0; i-- {
			if backupTables[i].name == "helm_charts" && !b.HelmCharts {
				continue
			}
			emptied = append(emptied, backupTables[i].name)
		}
		// Children before parents (apps reference skus and users, etc.).
		order := []string{"sessions", "login_failures", "audit_events", "api_keys", "helm_charts", "settings", "lifecycle_policies",
			"quotas", "role_bindings", "apps", "clusters", "grants", "skus", "template_versions", "templates", "local_groups", "user_groups", "users"}
		for _, name := range order {
			if !containsString(emptied, name) {
				continue
			}
			if _, err := tx.Exec(ctx, "DELETE FROM "+name); err != nil {
				return fmt.Errorf("clear %s: %w", name, err)
			}
		}
		for _, t := range backupTables {
			if t.name == "helm_charts" && !b.HelmCharts {
				continue
			}
			for n, row := range b.Tables[t.name] {
				var names, marks []string
				var args []any
				for _, c := range t.columns {
					raw, ok := row[c.name]
					if !ok {
						continue // column added after the backup was made: default value
					}
					v, err := fromJSONValue(c.kind, raw)
					if err != nil {
						return fmt.Errorf("%s row %d, %s: %w", t.name, n+1, c.name, err)
					}
					names = append(names, c.name)
					args = append(args, v)
					marks = append(marks, fmt.Sprintf("$%d", len(args)))
				}
				q := "INSERT INTO " + t.name + " (" + strings.Join(names, ", ") + ") VALUES (" + strings.Join(marks, ", ") + ")"
				if _, err := tx.Exec(ctx, q, args...); err != nil {
					return fmt.Errorf("%s row %d: %w", t.name, n+1, err)
				}
			}
			counts[t.name] = len(b.Tables[t.name])
		}
		if s.kind == PostgreSQL {
			_, err := tx.Exec(ctx, `SELECT setval(pg_get_serial_sequence('audit_events', 'id'), greatest((SELECT max(id) FROM audit_events), 1))`)
			return err
		}
		return nil
	})
	return counts, err
}

func fromJSONValue(kind string, raw json.RawMessage) (any, error) {
	if string(raw) == "null" {
		switch kind {
		case kTextNull, kTimeNull:
			return nil, nil
		case kJSON: // JSON columns are NOT NULL: a stored JSON null stays the JSON value null
			return json.RawMessage("null"), nil
		}
		return nil, fmt.Errorf("null not allowed")
	}
	switch kind {
	case kText, kTextNull:
		var v string
		err := json.Unmarshal(raw, &v)
		return v, err
	case kInt:
		var v int64
		err := json.Unmarshal(raw, &v)
		return v, err
	case kBool:
		var v bool
		err := json.Unmarshal(raw, &v)
		return v, err
	case kTime, kTimeNull:
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return time.Parse(time.RFC3339Nano, v)
	case kJSON:
		if !json.Valid(raw) {
			return nil, fmt.Errorf("invalid JSON")
		}
		return json.RawMessage(raw), nil
	case kBytes:
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return base64.StdEncoding.DecodeString(v)
	case kList:
		v := []string{}
		err := json.Unmarshal(raw, &v)
		return v, err
	}
	return nil, fmt.Errorf("unknown column kind %s", kind)
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// oldFormatsMigration is migration 00019, which rewrote old data forms. A backup made before it gets the same
// rewrite before its rows are inserted, so it restores into the current schema.
const oldFormatsMigration = 19

// catalogItemBuiltinMigration is migration 00020: the template built-in sku.name became catalogItem.name.
const catalogItemBuiltinMigration = 20

// builtinRename turns the placeholder name sku.name into catalogItem.name (after a space, {{ or (, as in 00020).
var builtinRename = strings.NewReplacer(" sku.name", " catalogItem.name", "{{sku.name", "{{catalogItem.name", "(sku.name", "(catalogItem.name")

// upgradeOldBackup rewrites rows of a backup made before 0.0.10: role "sku-creator" → "catalog-creator", lifecycle
// scope "sku" → "catalogItem", a template's single "manifests" text (before 0.0.8) → one file "manifests.yaml", and
// the built-in sku.name → catalogItem.name in templates and catalog-item outputs.
func upgradeOldBackup(b *Backup) {
	if b.SchemaVersion < catalogItemBuiltinMigration {
		for table, column := range map[string]string{"template_versions": "spec", "skus": "form"} {
			for _, row := range b.Tables[table] {
				if raw, ok := row[column]; ok {
					row[column] = json.RawMessage(builtinRename.Replace(string(raw)))
				}
			}
		}
	}
	if b.SchemaVersion >= oldFormatsMigration {
		return
	}
	for _, row := range b.Tables["role_bindings"] {
		if string(row["role"]) == `"sku-creator"` {
			row["role"] = json.RawMessage(`"catalog-creator"`)
		}
	}
	for _, row := range b.Tables["lifecycle_policies"] {
		row["scope"] = rewriteJSONObject(row["scope"], func(m map[string]any) {
			if old, ok := m["sku"]; ok {
				if current, _ := m["catalogItem"].(string); current == "" {
					m["catalogItem"] = old
				}
				delete(m, "sku")
			}
		})
	}
	for _, row := range b.Tables["template_versions"] {
		row["spec"] = rewriteJSONObject(row["spec"], func(m map[string]any) {
			text, _ := m["manifests"].(string)
			files, _ := m["files"].([]any)
			if m["engine"] == "manifests" && len(files) == 0 && text != "" {
				m["files"] = []any{map[string]any{"name": "manifests.yaml", "content": text}}
			}
			delete(m, "manifests")
		})
	}
}

// rewriteJSONObject decodes a JSON object, lets change edit it and encodes it again (numbers and text unchanged).
// Anything that is not an object is returned as it was.
func rewriteJSONObject(raw json.RawMessage, change func(map[string]any)) json.RawMessage {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil || m == nil {
		return raw
	}
	change(m)
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if enc.Encode(m) != nil {
		return raw
	}
	return json.RawMessage(bytes.TrimSpace(out.Bytes()))
}
