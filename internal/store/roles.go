package store

import (
	"context"
	"time"
)

// Role names. No role = regular user.
const (
	RoleAdmin           = "admin"
	RoleTemplateCreator = "template-creator"
	RoleSKUCreator      = "catalog-creator"
)

// RoleBinding gives a role to a user (SubjectID = user id) or a group (SubjectID = group name).
type RoleBinding struct {
	Role        string    `json:"role"`
	SubjectKind string    `json:"subjectKind"`
	SubjectID   string    `json:"subjectId"`
	SubjectName string    `json:"subjectName"` // username for users, group name for groups
	CreatedAt   time.Time `json:"createdAt"`
}

// ListRoleBindings returns all role assignments.
func (s *Store) ListRoleBindings(ctx context.Context) ([]RoleBinding, error) {
	return queryList(ctx, s.pool, func(r Row) (RoleBinding, error) {
		var b RoleBinding
		err := r.Scan(&b.Role, &b.SubjectKind, &b.SubjectID, &b.SubjectName, &b.CreatedAt)
		return b, err
	}, `
		SELECT r.role, r.subject_kind, r.subject_id,
		       CASE WHEN r.subject_kind = 'user' THEN coalesce((SELECT u.source || ':' || u.username FROM users u WHERE u.id::text = r.subject_id), '(deleted user)')
		            ELSE r.subject_id END,
		       r.created_at
		FROM role_bindings r ORDER BY r.role, r.subject_kind, 4`)
}

// AddRoleBinding assigns a role (no error if it already exists).
func (s *Store) AddRoleBinding(ctx context.Context, role, kind, subjectID string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO role_bindings (role, subject_kind, subject_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
		role, kind, subjectID)
	return err
}

// RemoveRoleBinding removes one role assignment.
func (s *Store) RemoveRoleBinding(ctx context.Context, role, kind, subjectID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM role_bindings WHERE role = $1 AND subject_kind = $2 AND subject_id = $3`, role, kind, subjectID)
	return err
}

// RolesFor returns the roles a user has directly or through one of their groups.
func (s *Store) RolesFor(ctx context.Context, userID string, groups []string) ([]string, error) {
	return queryList(ctx, s.pool, scanString, `
		SELECT DISTINCT role FROM role_bindings
		WHERE (subject_kind = 'user' AND subject_id = $1) OR (subject_kind = 'group' AND subject_id = ANY($2))`,
		userID, groups)
}

// ListUsers returns every user with their groups, by source and name.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	users, err := queryList(ctx, s.pool, scanUser, `SELECT `+userColumns+` FROM users ORDER BY source, username`)
	if err != nil {
		return nil, err
	}
	groups, err := s.GroupsByUser(ctx) // every user's groups in one query, not one per user
	if err != nil {
		return nil, err
	}
	for i := range users {
		users[i].Groups = groups[users[i].ID]
		if users[i].Groups == nil {
			users[i].Groups = []string{} // "groups": [] in the API, as before
		}
	}
	return users, nil
}

// KnownGroups lists local groups and group names seen at login or used in role bindings (for suggestions).
func (s *Store) KnownGroups(ctx context.Context) ([]string, error) {
	return queryList(ctx, s.pool, scanString, `
		SELECT group_name FROM user_groups UNION SELECT subject_id FROM role_bindings WHERE subject_kind = 'group'
		UNION SELECT name FROM local_groups ORDER BY 1`)
}
