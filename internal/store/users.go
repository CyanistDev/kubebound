package store

import (
	"context"
	"errors"
	"strings"
	"time"
)

// User is a KubeBound user with their groups.
type User struct {
	ID          string   `json:"id"`
	Username    string   `json:"username"`
	DisplayName string   `json:"displayName"`
	Email       string   `json:"email"`
	Source      string   `json:"source"`
	IsAdmin     bool     `json:"isAdmin"`
	Roles       []string `json:"roles"` // filled by the admin user list
	Groups      []string `json:"groups"`
}

// LocalLogin is what the local login check needs.
type LocalLogin struct {
	User         User
	PasswordHash string
	FailedLogins int
	LockedUntil  *time.Time
}

// NewLocalUser is the input for CreateLocalUser.
type NewLocalUser struct {
	Username     string
	DisplayName  string
	Email        string
	PasswordHash string
	IsAdmin      bool
}

const userColumns = `id, username, display_name, email, source, is_admin`

// scanUser reads the userColumns (groups are loaded separately).
func scanUser(row Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Source, &u.IsAdmin)
	return u, err
}

// CreateLocalUser adds a local user.
func (s *Store) CreateLocalUser(ctx context.Context, u NewLocalUser) (User, error) {
	user, err := scanUser(s.pool.QueryRow(ctx, `
		INSERT INTO users (username, display_name, email, source, password_hash, is_admin)
		VALUES ($1, $2, $3, 'local', $4, $5)
		RETURNING `+userColumns,
		u.Username, u.DisplayName, u.Email, u.PasswordHash, u.IsAdmin))
	return user, conflict(err)
}

// HasAdmin reports whether any admin user exists.
func (s *Store) HasAdmin(ctx context.Context) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE is_admin)`).Scan(&exists)
	return exists, err
}

// LocalLoginByUsername loads a local user's login data.
func (s *Store) LocalLoginByUsername(ctx context.Context, username string) (LocalLogin, error) {
	var l LocalLogin
	u := &l.User
	err := s.pool.QueryRow(ctx, `
		SELECT `+userColumns+`, coalesce(password_hash, ''), failed_logins, locked_until
		FROM users WHERE username = $1 AND source = 'local'`, username,
	).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Source, &u.IsAdmin,
		&l.PasswordHash, &l.FailedLogins, &l.LockedUntil)
	if err != nil {
		return LocalLogin{}, notFound(err)
	}
	u.Groups, err = s.userGroups(ctx, u.ID)
	return l, err
}

// UserByID loads a user with groups.
func (s *Store) UserByID(ctx context.Context, id string) (User, error) {
	u, err := scanUser(s.pool.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1`, id))
	if err != nil {
		return User{}, notFound(err)
	}
	u.Groups, err = s.userGroups(ctx, u.ID)
	return u, err
}

func (s *Store) userGroups(ctx context.Context, userID string) ([]string, error) {
	return queryList(ctx, s.pool, scanString, `SELECT group_name FROM user_groups WHERE user_id = $1 ORDER BY group_name`, userID)
}

// ErrNoEmail: external logins need an e-mail address (it identifies the account).
var ErrNoEmail = errors.New("your account has no e-mail address; ask an administrator to add one in the directory or identity provider")

// UpsertExternalUser creates or updates an LDAP/OIDC user at login. External
// users are identified by e-mail (case-insensitive): an LDAP and an OIDC login
// with the same address use the same account. The username shown is the one
// of the first login. Only this source's groups (prefix "ldap:" or "oidc:")
// are replaced, so the other login method's groups stay.
func (s *Store) UpsertExternalUser(ctx context.Context, source, username, displayName, email string, groups []string) (User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return User{}, ErrNoEmail
	}
	var id string
	err := s.inTx(ctx, func(tx querier) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO users (username, display_name, email, source) VALUES ($1, $2, $3, $4)
			ON CONFLICT (lower(email)) WHERE source <> 'local' AND email <> ''
			DO UPDATE SET display_name = CASE WHEN excluded.display_name <> '' THEN excluded.display_name ELSE users.display_name END
			RETURNING id`, username, displayName, email, source).Scan(&id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM user_groups WHERE user_id = $1 AND group_name LIKE $2`, id, source+":%"); err != nil {
			return err
		}
		for _, g := range groups {
			if _, err := tx.Exec(ctx, `INSERT INTO user_groups (user_id, group_name) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, g); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return User{}, err
	}
	return s.UserByID(ctx, id)
}

// EnsureSystemUser returns the id of a built-in account that cannot log in
// (disabled, no password), e.g. "_gitops" as creator of synced templates.
func (s *Store) EnsureSystemUser(ctx context.Context, username, displayName string) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO users (username, display_name, source, password_hash, disabled) VALUES ($1, $2, 'local', NULL, true)
		ON CONFLICT (username) WHERE source = 'local' DO UPDATE SET disabled = true
		RETURNING id`, username, displayName).Scan(&id)
	return id, err
}
