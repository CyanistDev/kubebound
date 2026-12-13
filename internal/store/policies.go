package store

import (
	"context"
	"encoding/json"

	"kubebound/internal/lifecycle"
)

const policyColumns = `id, name, enabled, scope, age_basis, age_days, action, grace_days`

func scanPolicy(row Row) (lifecycle.Policy, error) {
	var p lifecycle.Policy
	var scope []byte
	if err := row.Scan(&p.ID, &p.Name, &p.Enabled, &scope, &p.AgeBasis, &p.AgeDays, &p.Action, &p.GraceDays); err != nil {
		return p, notFound(err)
	}
	return p, json.Unmarshal(scope, &p.Scope)
}

// ListPolicies returns all lifecycle policies by name.
func (s *Store) ListPolicies(ctx context.Context) ([]lifecycle.Policy, error) {
	return queryList(ctx, s.pool, scanPolicy, `SELECT `+policyColumns+` FROM lifecycle_policies ORDER BY name`)
}

// SavePolicy creates (empty ID) or updates a policy and returns its id.
func (s *Store) SavePolicy(ctx context.Context, p lifecycle.Policy) (string, error) {
	scope, err := json.Marshal(p.Scope)
	if err != nil {
		return "", err
	}
	var id string
	if p.ID == "" {
		err = s.pool.QueryRow(ctx, `
			INSERT INTO lifecycle_policies (name, enabled, scope, age_basis, age_days, action, grace_days)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
			p.Name, p.Enabled, scope, p.AgeBasis, p.AgeDays, p.Action, p.GraceDays).Scan(&id)
		return id, conflict(err)
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE lifecycle_policies SET name = $2, enabled = $3, scope = $4, age_basis = $5, age_days = $6, action = $7,
		       grace_days = $8, updated_at = now()
		WHERE id = $1`, p.ID, p.Name, p.Enabled, scope, p.AgeBasis, p.AgeDays, p.Action, p.GraceDays)
	if err != nil {
		return "", conflict(err)
	}
	if tag.RowsAffected() == 0 {
		return "", ErrNotFound
	}
	return p.ID, nil
}

// DeletePolicy removes a policy.
func (s *Store) DeletePolicy(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM lifecycle_policies WHERE id = $1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// GroupsByUser returns every user's groups (for policy group scopes).
func (s *Store) GroupsByUser(ctx context.Context) (map[string][]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT user_id, group_name FROM user_groups ORDER BY user_id, group_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := map[string][]string{}
	for rows.Next() {
		var user, group string
		if err := rows.Scan(&user, &group); err != nil {
			return nil, err
		}
		groups[user] = append(groups[user], group)
	}
	return groups, rows.Err()
}
