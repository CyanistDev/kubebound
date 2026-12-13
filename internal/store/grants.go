package store

import (
	"context"

	"kubebound/internal/authz"
)

// ListGrants returns the grants on one object.
func (s *Store) ListGrants(ctx context.Context, objectType, objectID string) ([]authz.Grant, error) {
	return queryList(ctx, s.pool, func(r Row) (authz.Grant, error) {
		var g authz.Grant
		err := r.Scan(&g.Kind, &g.SubjectID, &g.Level)
		return g, err
	}, `
		SELECT subject_kind, subject_id, level FROM grants
		WHERE object_type = $1 AND object_id = $2 ORDER BY subject_kind, subject_id`, objectType, objectID)
}

// GrantsByObject returns the grants of every object of one type, keyed by
// object id, in one query (lists check many objects at once).
func (s *Store) GrantsByObject(ctx context.Context, objectType string) (map[string][]authz.Grant, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT object_id, subject_kind, subject_id, level FROM grants
		WHERE object_type = $1 ORDER BY object_id, subject_kind, subject_id`, objectType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byObject := map[string][]authz.Grant{}
	for rows.Next() {
		var id string
		var g authz.Grant
		if err := rows.Scan(&id, &g.Kind, &g.SubjectID, &g.Level); err != nil {
			return nil, err
		}
		byObject[id] = append(byObject[id], g)
	}
	return byObject, rows.Err()
}

// ReplaceGrants sets the complete grant list of one object.
func (s *Store) ReplaceGrants(ctx context.Context, objectType, objectID string, grants []authz.Grant) error {
	return s.inTx(ctx, func(tx querier) error {
		if _, err := tx.Exec(ctx, `DELETE FROM grants WHERE object_type = $1 AND object_id = $2`, objectType, objectID); err != nil {
			return err
		}
		for _, g := range grants {
			_, err := tx.Exec(ctx, `
				INSERT INTO grants (object_type, object_id, subject_kind, subject_id, level) VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT DO NOTHING`, objectType, objectID, string(g.Kind), g.SubjectID, string(g.Level))
			if err != nil {
				return err
			}
		}
		return nil
	})
}
