package store

import (
	"context"
	"encoding/json"
	"time"
)

// Quota subject kinds.
const (
	QuotaDefault = "default" // everyone (SubjectID "")
	QuotaUser    = "user"    // SubjectID = user id
	QuotaGroup   = "group"   // SubjectID = group name, e.g. "oidc:devs"
)

// QuotaRule sets maximum totals for the apps a user owns.
type QuotaRule struct {
	SubjectKind string            `json:"subjectKind"`
	SubjectID   string            `json:"subjectId"`
	SubjectName string            `json:"subjectName"` // username for users, group name for groups
	Limits      map[string]string `json:"limits"`      // resource -> quantity, e.g. "cpu": "4"
	Note        string            `json:"note"`
	UpdatedAt   time.Time         `json:"updatedAt"`
}

// ListQuotaRules returns all quota rules (default first, then groups, then users).
func (s *Store) ListQuotaRules(ctx context.Context) ([]QuotaRule, error) {
	return queryList(ctx, s.pool, scanQuotaRule, `
		SELECT q.subject_kind, q.subject_id,
		       CASE WHEN q.subject_kind = 'user' THEN coalesce((SELECT u.source || ':' || u.username FROM users u WHERE u.id::text = q.subject_id), '(deleted user)')
		            ELSE q.subject_id END,
		       q.limits, q.note, q.updated_at
		FROM quotas q
		ORDER BY CASE q.subject_kind WHEN 'default' THEN 0 WHEN 'group' THEN 1 ELSE 2 END, 3`)
}

// SaveQuotaRule creates or replaces the rule for one subject.
func (s *Store) SaveQuotaRule(ctx context.Context, q QuotaRule) error {
	limits, err := json.Marshal(q.Limits)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO quotas (subject_kind, subject_id, limits, note) VALUES ($1, $2, $3, $4)
		ON CONFLICT (subject_kind, subject_id) DO UPDATE SET limits = $3, note = $4, updated_at = now()`,
		q.SubjectKind, q.SubjectID, limits, q.Note)
	return err
}

// DeleteQuotaRule removes the rule for one subject (no error if missing).
func (s *Store) DeleteQuotaRule(ctx context.Context, kind, subjectID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM quotas WHERE subject_kind = $1 AND subject_id = $2`, kind, subjectID)
	return err
}

// OwnedFootprint is what one of a user's apps uses.
type OwnedFootprint struct {
	AppID     string
	State     string
	Footprint map[string]string
}

// FootprintsOfOwner returns the footprint of every app a user owns.
func (s *Store) FootprintsOfOwner(ctx context.Context, ownerID string) ([]OwnedFootprint, error) {
	return queryList(ctx, s.pool, scanFootprint, `SELECT id, state, footprint FROM apps WHERE owner_id = $1`, ownerID)
}

// SetAppFootprint records what an app needs (before an upgrade is applied).
func (s *Store) SetAppFootprint(ctx context.Context, appID string, footprint map[string]string) error {
	raw, err := jsonObject(footprint)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `UPDATE apps SET footprint = $2 WHERE id = $1`, appID, raw)
	return err
}

// AppOwners returns the ids of all users who own at least one app.
func (s *Store) AppOwners(ctx context.Context) ([]string, error) {
	return queryList(ctx, s.pool, scanString, `SELECT DISTINCT owner_id FROM apps`)
}

// WithWaitLock runs fn while holding (waiting for) a cluster-wide PostgreSQL advisory lock on
// key, so several KubeBound replicas never check and spend the same quota at
// the same time.
func (s *Store) WithWaitLock(ctx context.Context, key string, fn func() error) error {
	if s.lite != nil { // one process owns the bundled database
		m := s.locks.get("wait:" + key)
		m.Lock()
		defer m.Unlock()
		return fn()
	}
	conn, err := s.pg.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtext($1))`, key); err != nil {
		return err
	}
	defer conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtext($1))`, key) //nolint:errcheck
	return fn()
}

// scanQuotaRule reads one quota rule (limits stored as JSON).
func scanQuotaRule(row Row) (QuotaRule, error) {
	var q QuotaRule
	var limits []byte
	if err := row.Scan(&q.SubjectKind, &q.SubjectID, &q.SubjectName, &limits, &q.Note, &q.UpdatedAt); err != nil {
		return q, err
	}
	return q, json.Unmarshal(limits, &q.Limits)
}

// scanFootprint reads an app's id, state and stored footprint.
func scanFootprint(row Row) (OwnedFootprint, error) {
	var f OwnedFootprint
	var raw []byte
	if err := row.Scan(&f.AppID, &f.State, &raw); err != nil {
		return f, err
	}
	return f, json.Unmarshal(raw, &f.Footprint)
}
