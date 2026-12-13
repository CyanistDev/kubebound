package store

import (
	"context"
	"encoding/json"
)

// Lists sized for large installs: each runs a fixed number of queries and reads only the rows it needs.

// ListAppsVisibleTo returns the apps a non-admin may see: their own and those shared with them or one of their
// groups (any level), newest first. Callers still apply authz.CanApp; this only keeps other people's apps out.
func (s *Store) ListAppsVisibleTo(ctx context.Context, userID string, groups []string) ([]App, error) {
	if groups == nil {
		groups = []string{}
	}
	return queryList(ctx, s.pool, scanApp, appSelect+`
		WHERE a.owner_id = $1 OR a.id IN (
			SELECT g.object_id FROM grants g WHERE g.object_type = 'app'
			  AND ((g.subject_kind = 'user' AND g.subject_id = $3) OR (g.subject_kind = 'group' AND g.subject_id = ANY($2))))
		ORDER BY a.created_at DESC`, userID, groups, userID) // $1 compares as uuid (owner index), $3 as text
}

// ListAppsInStates returns the apps in one of the given states, newest first.
func (s *Store) ListAppsInStates(ctx context.Context, states ...string) ([]App, error) {
	return queryList(ctx, s.pool, scanApp, appSelect+` WHERE a.state = ANY($1) ORDER BY a.created_at DESC`, states)
}

// UserLabel is what lists need to name a user (no groups, no roles).
type UserLabel struct {
	ID          string
	Username    string
	DisplayName string
	Source      string
}

// UserLabels returns every user's name fields, by source and username, in one query.
func (s *Store) UserLabels(ctx context.Context) ([]UserLabel, error) {
	return queryList(ctx, s.pool, func(r Row) (UserLabel, error) {
		var u UserLabel
		err := r.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Source)
		return u, err
	}, `SELECT id, username, display_name, source FROM users ORDER BY source, username`)
}

// CountUsers counts all users.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

// AllFootprints returns every app's footprint grouped by owner id, in one query (quota overview).
func (s *Store) AllFootprints(ctx context.Context) (map[string][]OwnedFootprint, error) {
	rows, err := s.pool.Query(ctx, `SELECT owner_id, id, state, footprint FROM apps`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]OwnedFootprint{}
	for rows.Next() {
		var owner string
		var f OwnedFootprint
		var raw []byte
		if err := rows.Scan(&owner, &f.AppID, &f.State, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &f.Footprint); err != nil {
			return nil, err
		}
		out[owner] = append(out[owner], f)
	}
	return out, rows.Err()
}
