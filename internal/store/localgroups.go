package store

import (
	"context"
	"encoding/json"
	"slices"
	"time"
)

// LocalGroup is a group made in KubeBound (name "local:<name>"); members are users of any source.
type LocalGroup struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	MemberIDs   []string  `json:"memberIds"`
	CreatedAt   time.Time `json:"createdAt"`
}

// ListLocalGroups returns every local group with its members, by name.
func (s *Store) ListLocalGroups(ctx context.Context) ([]LocalGroup, error) {
	groups, err := queryList(ctx, s.pool, func(r Row) (LocalGroup, error) {
		g := LocalGroup{MemberIDs: []string{}}
		err := r.Scan(&g.Name, &g.Description, &g.CreatedAt)
		return g, err
	}, `SELECT name, description, created_at FROM local_groups ORDER BY name`)
	if err != nil {
		return nil, err
	}
	members, err := s.groupMembers(ctx)
	if err != nil {
		return nil, err
	}
	for i := range groups {
		if m := members[groups[i].Name]; m != nil {
			groups[i].MemberIDs = m
		}
	}
	return groups, nil
}

// groupMembers maps each group name to its member user ids.
func (s *Store) groupMembers(ctx context.Context) (map[string][]string, error) {
	type pair struct{ group, user string }
	pairs, err := queryList(ctx, s.pool, func(r Row) (pair, error) {
		var p pair
		err := r.Scan(&p.group, &p.user)
		return p, err
	}, `SELECT group_name, user_id FROM user_groups ORDER BY group_name, user_id`)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, p := range pairs {
		out[p.group] = append(out[p.group], p.user)
	}
	return out, nil
}

// GroupMemberCounts maps every group with members (any source) to how many users it has.
func (s *Store) GroupMemberCounts(ctx context.Context) (map[string]int, error) {
	members, err := s.groupMembers(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for g, m := range members {
		out[g] = len(m)
	}
	return out, nil
}

// CreateLocalGroup adds a group (name already "local:<name>"); ErrConflict when it exists.
func (s *Store) CreateLocalGroup(ctx context.Context, name, description string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO local_groups (name, description) VALUES ($1, $2)`, name, description)
	return conflict(err)
}

// SetGroupMembers replaces the members of a local group; ErrNotFound when there is no such group.
func (s *Store) SetGroupMembers(ctx context.Context, name string, userIDs []string) error {
	return s.inTx(ctx, func(tx querier) error {
		if err := localGroupExists(ctx, tx, name); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM user_groups WHERE group_name = $1`, name); err != nil {
			return err
		}
		for _, id := range userIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO user_groups (user_id, group_name) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, name); err != nil {
				return err
			}
		}
		return nil
	})
}

func localGroupExists(ctx context.Context, q querier, name string) error {
	var found string
	return notFound(q.QueryRow(ctx, `SELECT name FROM local_groups WHERE name = $1`, name).Scan(&found))
}

// GroupUsage lists, in plain words, everything that names the group: roles, grants, quota rules, lifecycle rules
// and approver lists. The UI shows it as the warning before a delete.
func (s *Store) GroupUsage(ctx context.Context, name string) ([]string, error) {
	var out []string
	roles, err := queryList(ctx, s.pool, scanString, `SELECT role FROM role_bindings WHERE subject_kind = 'group' AND subject_id = $1 ORDER BY role`, name)
	if err != nil {
		return nil, err
	}
	for _, r := range roles {
		out = append(out, "role "+r)
	}
	grants, err := queryList(ctx, s.pool, func(r Row) (string, error) {
		var level, kind, object string
		err := r.Scan(&level, &kind, &object)
		return level + " on " + kind + " " + object, err
	}, `SELECT g.level,
	           CASE g.object_type WHEN 'sku' THEN 'catalog item' ELSE g.object_type END,
	           coalesce(CASE g.object_type
	               WHEN 'sku' THEN (SELECT k.name FROM skus k WHERE k.id::text = g.object_id::text)
	               WHEN 'template' THEN (SELECT t.name FROM templates t WHERE t.id::text = g.object_id::text)
	               WHEN 'app' THEN (SELECT a.name FROM apps a WHERE a.id::text = g.object_id::text) END, g.object_id::text)
	    FROM grants g WHERE g.subject_kind = 'group' AND g.subject_id = $1 ORDER BY 2, 3`, name)
	if err != nil {
		return nil, err
	}
	out = append(out, grants...)
	var quotas int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM quotas WHERE subject_kind = 'group' AND subject_id = $1`, name).Scan(&quotas); err != nil {
		return nil, err
	}
	if quotas > 0 {
		out = append(out, "quota rule")
	}
	policies, err := s.policiesForGroup(ctx, s.pool, name)
	if err != nil {
		return nil, err
	}
	for _, p := range policies {
		out = append(out, "lifecycle rule "+p.name+" (deleted with the group)")
	}
	items, err := s.itemsWithApprover(ctx, s.pool, name)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		out = append(out, "approver of "+it.name)
	}
	return out, nil
}

// DeleteLocalGroup removes a local group and everything that names it: memberships, roles, grants, its quota rule,
// lifecycle rules scoped to it (they would apply to everyone without the scope) and its place in approver lists.
func (s *Store) DeleteLocalGroup(ctx context.Context, name string) error {
	return s.inTx(ctx, func(tx querier) error {
		if err := localGroupExists(ctx, tx, name); err != nil {
			return err
		}
		for _, q := range []string{
			`DELETE FROM user_groups WHERE group_name = $1`,
			`DELETE FROM role_bindings WHERE subject_kind = 'group' AND subject_id = $1`,
			`DELETE FROM grants WHERE subject_kind = 'group' AND subject_id = $1`,
			`DELETE FROM quotas WHERE subject_kind = 'group' AND subject_id = $1`,
		} {
			if _, err := tx.Exec(ctx, q, name); err != nil {
				return err
			}
		}
		policies, err := s.policiesForGroup(ctx, tx, name)
		if err != nil {
			return err
		}
		for _, p := range policies {
			if _, err := tx.Exec(ctx, `DELETE FROM lifecycle_policies WHERE id = $1`, p.id); err != nil {
				return err
			}
		}
		items, err := s.itemsWithApprover(ctx, tx, name)
		if err != nil {
			return err
		}
		for _, it := range items {
			if _, err := tx.Exec(ctx, `UPDATE skus SET settings = $2 WHERE id = $1`, it.id, it.settingsWithout); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `DELETE FROM local_groups WHERE name = $1`, name)
		return err
	})
}

type namedRow struct{ id, name, settingsWithout string }

// policiesForGroup returns the lifecycle rules whose scope names the group.
func (s *Store) policiesForGroup(ctx context.Context, q querier, name string) ([]namedRow, error) {
	rows, err := queryList(ctx, q, func(r Row) (namedRow, error) {
		var n namedRow
		err := r.Scan(&n.id, &n.name, &n.settingsWithout)
		return n, err
	}, `SELECT id::text, name, scope::text FROM lifecycle_policies ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var out []namedRow
	for _, r := range rows {
		var scope struct {
			Group string `json:"group"`
		}
		if json.Unmarshal([]byte(r.settingsWithout), &scope) == nil && scope.Group == name {
			out = append(out, r)
		}
	}
	return out, nil
}

// itemsWithApprover returns the catalog items whose approver list names the group, with their settings minus it.
func (s *Store) itemsWithApprover(ctx context.Context, q querier, name string) ([]namedRow, error) {
	rows, err := queryList(ctx, q, func(r Row) (namedRow, error) {
		var n namedRow
		err := r.Scan(&n.id, &n.name, &n.settingsWithout)
		return n, err
	}, `SELECT id::text, name, settings::text FROM skus ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var out []namedRow
	for _, r := range rows {
		changed := false
		rewritten := rewriteJSONObject(json.RawMessage(r.settingsWithout), func(settings map[string]any) {
			approval, _ := settings["approval"].(map[string]any)
			list, _ := approval["approvers"].([]any)
			kept := slices.DeleteFunc(slices.Clone(list), func(v any) bool { return v == name })
			if len(kept) != len(list) {
				approval["approvers"] = kept
				changed = true
			}
		})
		if changed {
			r.settingsWithout = string(rewritten)
			out = append(out, r)
		}
	}
	return out, nil
}
