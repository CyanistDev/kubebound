package store

import (
	"context"
	"fmt"
	"strings"
)

// User management (Admin → Users & roles): disable, last login, password reset,
// delete, merge, app ownership transfer.

// UserAdminInfo is the extra data the admin user list shows.
type UserAdminInfo struct {
	Disabled    bool    `json:"disabled"`
	LastLoginAt *string `json:"lastLoginAt"`
	Apps        int     `json:"apps"`
}

// UserAdminInfos returns disabled flag, last login and app count per user id.
func (s *Store) UserAdminInfos(ctx context.Context) (map[string]UserAdminInfo, error) {
	lastLogin := `to_char(u.last_login_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')`
	if s.lite != nil {
		lastLogin = `strftime('%Y-%m-%dT%H:%M:%SZ', substr(u.last_login_at, 1, 19))`
	}
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.disabled, `+lastLogin+`,
		       (SELECT count(*) FROM apps a WHERE a.owner_id = u.id)
		FROM users u`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]UserAdminInfo{}
	for rows.Next() {
		var id string
		var info UserAdminInfo
		if err := rows.Scan(&id, &info.Disabled, &info.LastLoginAt, &info.Apps); err != nil {
			return nil, err
		}
		out[id] = info
	}
	return out, rows.Err()
}

// IsUserDisabled reports whether a user may not log in or use sessions.
func (s *Store) IsUserDisabled(ctx context.Context, id string) (bool, error) {
	var disabled bool
	err := s.pool.QueryRow(ctx, `SELECT disabled FROM users WHERE id = $1`, id).Scan(&disabled)
	return disabled, notFound(err)
}

// SetUserDisabled disables or enables a user; disabling ends their sessions.
func (s *Store) SetUserDisabled(ctx context.Context, id string, disabled bool) error {
	return s.inTx(ctx, func(tx querier) error {
		tag, err := tx.Exec(ctx, `UPDATE users SET disabled = $2 WHERE id = $1`, id, disabled)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if disabled {
			_, err = tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id)
		}
		return err
	})
}

// RecordLogin stores the time of a successful login.
func (s *Store) RecordLogin(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET last_login_at = now() WHERE id = $1`, id)
	return err
}

// SetLocalPassword replaces a local user's password hash, ends their sessions and forgets their failed logins
// (from every address), so a user blocked by failures can log in with the new password at once.
func (s *Store) SetLocalPassword(ctx context.Context, id, hash string) error {
	return s.inTx(ctx, func(tx querier) error {
		tag, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1 AND source = 'local'`, id, hash)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("only local users have a password here")
		}
		if _, err = tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM login_failures WHERE username = (SELECT lower(username) FROM users WHERE id = $1)`, id)
		return err
	})
}

// DeleteUser removes a user who owns no apps, with their grants, roles and quota rule.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	return s.inTx(ctx, func(tx querier) error {
		var apps int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM apps WHERE owner_id = $1`, id).Scan(&apps); err != nil {
			return err
		}
		if apps > 0 {
			return fmt.Errorf("the user owns %d app(s); transfer or delete them first (or merge the user into another)", apps)
		}
		for _, q := range []string{
			`DELETE FROM grants WHERE subject_kind = 'user' AND subject_id = $1`,
			`DELETE FROM role_bindings WHERE subject_kind = 'user' AND subject_id = $1`,
			`DELETE FROM quotas WHERE subject_kind = 'user' AND subject_id = $1`,
		} {
			if _, err := tx.Exec(ctx, q, id); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
}

// MergeUsers moves everything of user from into user into (apps, grants, roles,
// groups, created templates/SKUs, quota rule if into has none) and deletes from.
func (s *Store) MergeUsers(ctx context.Context, from, into string) error {
	if from == into {
		return fmt.Errorf("choose two different users")
	}
	return s.inTx(ctx, func(tx querier) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE id IN ($1, $2)`, from, into).Scan(&n); err != nil {
			return err
		}
		if n != 2 {
			return ErrNotFound
		}
		steps := []string{
			`UPDATE apps SET owner_id = $2 WHERE owner_id = $1`,
			`UPDATE templates SET created_by = $2 WHERE created_by = $1`,
			`UPDATE skus SET created_by = $2 WHERE created_by = $1`,
			// grants / roles: copy what into does not have yet, then drop from's
			`INSERT INTO grants (object_type, object_id, subject_kind, subject_id, level)
			   SELECT object_type, object_id, subject_kind, $2, level FROM grants WHERE subject_kind = 'user' AND subject_id = $1::text
			   ON CONFLICT DO NOTHING`,
			`DELETE FROM grants WHERE subject_kind = 'user' AND subject_id = $1::text`,
			`INSERT INTO role_bindings (role, subject_kind, subject_id)
			   SELECT role, subject_kind, $2 FROM role_bindings WHERE subject_kind = 'user' AND subject_id = $1::text
			   ON CONFLICT DO NOTHING`,
			`DELETE FROM role_bindings WHERE subject_kind = 'user' AND subject_id = $1::text`,
			`INSERT INTO user_groups (user_id, group_name) SELECT $2, group_name FROM user_groups WHERE user_id = $1 ON CONFLICT DO NOTHING`,
			`UPDATE quotas SET subject_id = $2 WHERE subject_kind = 'user' AND subject_id = $1::text
			   AND NOT EXISTS (SELECT 1 FROM quotas WHERE subject_kind = 'user' AND subject_id = $2::text)`,
			`DELETE FROM quotas WHERE subject_kind = 'user' AND subject_id = $1::text`,
			`DELETE FROM users WHERE id = $1`,
		}
		for _, q := range steps {
			args := []any{from}
			if strings.Contains(q, "$2") {
				args = append(args, into)
			}
			if _, err := tx.Exec(ctx, q, args...); err != nil {
				return err
			}
		}
		return nil
	})
}

// TransferApp gives an app to another user.
func (s *Store) TransferApp(ctx context.Context, appID, newOwner string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE apps SET owner_id = $2, updated_at = now() WHERE id = $1`, appID, newOwner)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
