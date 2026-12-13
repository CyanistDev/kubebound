package httpapi

// Backup and restore, full admins only, off with
// BACKUP_ENABLED=false. Restore needs a login session (not an API key), a
// typed confirmation, and the same ENCRYPTION_KEYS the backup was
// made with (checked before anything is changed).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"kubebound/internal/catalog"
	"kubebound/internal/store"
)

const (
	backupKeyCheck        = "kubebound-backup-key-check"
	backupKeyCheckContext = "backup/keycheck"
	maxRestoreBytes       = 512 << 20
	restoreConfirmHeader  = "X-KubeBound-Confirm"
)

func (s *Server) backupAllowed(w http.ResponseWriter, r *http.Request) bool {
	if !s.opts.Backup {
		writeError(w, http.StatusNotFound, "backups are turned off (BACKUP_ENABLED=false)")
		return false
	}
	return s.requireAdmin(w, r)
}

func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request) {
	if !s.backupAllowed(w, r) {
		return
	}
	// A read-only key must not be able to copy every password hash and secret.
	if key, ok := r.Context().Value(apiKeyKey{}).(store.APIKey); ok && key.ReadOnly {
		writeError(w, http.StatusForbidden, "backups need a read-write API key or a login")
		return
	}
	check, err := s.opts.Keys.Encrypt([]byte(backupKeyCheck), backupKeyCheckContext)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	charts := r.URL.Query().Get("helmCharts") == "true"
	subject := catalog.SubjectFrom(r.Context())
	name := fmt.Sprintf("kubebound-backup-%s.json", time.Now().UTC().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	err = s.opts.Store.WriteBackup(r.Context(), w, store.BackupHeader{
		AppVersion: s.opts.Version, CreatedAt: time.Now().UTC(), CreatedBy: subject.Name, HelmCharts: charts, KeyCheck: check,
	})
	result, detail := "ok", fmt.Sprintf("helm charts included: %v", charts)
	if err != nil {
		// Headers are already sent; the broken file fails to parse on restore.
		s.log.Error("backup failed", "error", err)
		result, detail = "failed", err.Error()
	}
	s.audit(r.Context(), "backup.download", "backup/"+name, result, detail)
}

func (s *Server) restoreBackup(w http.ResponseWriter, r *http.Request) {
	if !s.backupAllowed(w, r) || !s.requireSession(w, r) {
		return
	}
	if r.Header.Get(restoreConfirmHeader) != "RESTORE" {
		s.fail(w, r, &catalog.ValidationError{Message: "type RESTORE to confirm: all current data is replaced"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRestoreBytes))
	if err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: "backup file too large or unreadable (limit 512 MiB)"})
		return
	}
	var b store.Backup
	dec := json.NewDecoder(bytes.NewReader(body)) //nolint:forbidigo // a backup file already read (size checked above), not a request body
	if err := dec.Decode(&b); err != nil || b.Format != store.BackupFormat {
		s.fail(w, r, &catalog.ValidationError{Message: "this is not a KubeBound backup file"})
		return
	}
	if b.FormatVersion > store.BackupFormatVersion {
		s.fail(w, r, &catalog.ValidationError{Message: "this backup was made by a newer KubeBound; update KubeBound first"})
		return
	}
	if info, err := s.opts.Store.SchemaInfo(r.Context()); err == nil && b.SchemaVersion > info.LatestKnown {
		s.fail(w, r, &catalog.ValidationError{Message: (&store.BackupTooNewError{Have: b.SchemaVersion, Known: info.LatestKnown, App: b.AppVersion}).Error()})
		return
	}
	plain, err := s.opts.Keys.Decrypt(b.KeyCheck, backupKeyCheckContext)
	if err != nil || string(plain) != backupKeyCheck {
		s.audit(r.Context(), "backup.restore", "backup", "failed", "encryption keys do not match the backup")
		s.fail(w, r, &catalog.ValidationError{Message: "this backup was made with other encryption keys: start KubeBound with the same ENCRYPTION_KEYS, then restore"})
		return
	}
	if len(b.Tables["users"]) == 0 {
		s.fail(w, r, &catalog.ValidationError{Message: "the backup has no users; nothing was changed"})
		return
	}
	counts, err := s.opts.Store.RestoreBackup(r.Context(), &b)
	if err != nil {
		s.audit(r.Context(), "backup.restore", "backup", "failed", err.Error())
		var validation *catalog.ValidationError
		if !errors.As(err, &validation) {
			err = &catalog.ValidationError{Message: "restore failed, nothing was changed: " + err.Error()}
		}
		s.fail(w, r, err)
		return
	}
	s.opts.Clusters.ForgetAll()
	s.audit(r.Context(), "backup.restore", "backup", "ok",
		fmt.Sprintf("made %s by %s with %s (%s); users %d, apps %d, templates %d", b.CreatedAt.Format(time.RFC3339), b.CreatedBy,
			b.AppVersion, b.Database, counts["users"], counts["apps"], counts["templates"]))
	writeJSON(w, http.StatusOK, map[string]any{"restored": counts, "helmCharts": b.HelmCharts, "loggedOut": true})
}
