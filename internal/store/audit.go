package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// AuditEvent is one audit log entry. Detail must never contain secret values.
type AuditEvent struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	Actor  string    `json:"actor"`
	IP     string    `json:"ip"`
	Action string    `json:"action"`
	Object string    `json:"object"`
	Result string    `json:"result"`
	Detail string    `json:"detail"`
}

// AuditFilter narrows ListAudit. Empty fields are ignored.
type AuditFilter struct {
	Actor    string    // exact username
	Action   string    // exact action, or a prefix ending in "." (e.g. "app.")
	Object   string    // substring
	Result   string    // "ok" / "failed"
	Text     string    // substring of object or detail
	From, To time.Time // time range
	BeforeID int64     // paging: only entries older than this id
	Limit    int
}

// AddAudit appends an audit event.
func (s *Store) AddAudit(ctx context.Context, e AuditEvent) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO audit_events (actor, ip, action, object, result, detail) VALUES ($1, $2, $3, $4, $5, $6)`,
		e.Actor, e.IP, e.Action, e.Object, e.Result, e.Detail)
	return err
}

// ListAudit returns matching events, newest first.
func (s *Store) ListAudit(ctx context.Context, f AuditFilter) ([]AuditEvent, error) {
	var where []string
	var args []any
	add := func(condition string, value any) {
		args = append(args, value)
		where = append(where, fmt.Sprintf(condition, len(args)))
	}
	if f.Actor != "" {
		add("actor = $%d", f.Actor)
	}
	if strings.HasSuffix(f.Action, ".") {
		add("action LIKE $%d || '%%'", f.Action)
	} else if f.Action != "" {
		add("action = $%d", f.Action)
	}
	if f.Object != "" {
		add("object ILIKE '%%' || $%d || '%%'", f.Object)
	}
	if f.Result != "" {
		add("result = $%d", f.Result)
	}
	if f.Text != "" {
		add("(object || ' ' || detail) ILIKE '%%' || $%d || '%%'", f.Text)
	}
	if !f.From.IsZero() {
		add("at >= $%d", f.From)
	}
	if !f.To.IsZero() {
		add("at < $%d", f.To)
	}
	if f.BeforeID > 0 {
		add("id < $%d", f.BeforeID)
	}
	query := `SELECT id, at, actor, ip, action, object, result, detail FROM audit_events`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	args = append(args, f.Limit)
	query += fmt.Sprintf(" ORDER BY id DESC LIMIT $%d", len(args))

	return queryList(ctx, s.pool, func(r Row) (AuditEvent, error) {
		var e AuditEvent
		err := r.Scan(&e.ID, &e.At, &e.Actor, &e.IP, &e.Action, &e.Object, &e.Result, &e.Detail)
		return e, err
	}, query, args...)
}

// AuditFacets returns the distinct actors and actions (for filter dropdowns).
func (s *Store) AuditFacets(ctx context.Context) (actors, actions []string, err error) {
	read := func(query string) ([]string, error) {
		return queryList(ctx, s.pool, scanString, query)
	}
	if actors, err = read(`SELECT DISTINCT actor FROM audit_events ORDER BY 1`); err != nil {
		return nil, nil, err
	}
	actions, err = read(`SELECT DISTINCT action FROM audit_events ORDER BY 1`)
	return actors, actions, err
}

// DeleteAuditBefore removes events older than t and returns how many were removed.
func (s *Store) DeleteAuditBefore(ctx context.Context, t time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM audit_events WHERE at < $1`, t)
	return tag.RowsAffected(), err
}

// GetSetting reads a setting into value; a missing setting leaves value unchanged.
func (s *Store) GetSetting(ctx context.Context, key string, value any) error {
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM settings WHERE key = $1`, key).Scan(&raw)
	if err != nil {
		if errors.Is(notFound(err), ErrNotFound) {
			return nil
		}
		return err
	}
	return json.Unmarshal(raw, value)
}

// PutSetting stores a setting.
func (s *Store) PutSetting(ctx context.Context, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, raw)
	return err
}

// WithLock runs fn only if this replica gets the PostgreSQL advisory lock
// `key` (other replicas skip). It reports whether fn ran.
func (s *Store) WithLock(ctx context.Context, key int64, fn func(context.Context) error) (bool, error) {
	if s.lite != nil { // one process owns the bundled database
		m := s.locks.get(fmt.Sprintf("try:%d", key))
		if !m.TryLock() {
			return false, nil
		}
		defer m.Unlock()
		return true, fn(ctx)
	}
	conn, err := s.pg.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&got); err != nil || !got {
		return false, err
	}
	defer conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, key) //nolint:errcheck // lock also ends with the session
	return true, fn(ctx)
}
