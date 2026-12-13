package store

import (
	"context"
	"time"
)

// RoleAPIUser may create API keys (admins always may).
const RoleAPIUser = "api-user"

// APIKey is a stored key (never the key itself, only its hash and prefix).
type APIKey struct {
	ID         string     `json:"id"`
	UserID     string     `json:"userId"`
	Username   string     `json:"username"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"` // first characters, to tell keys apart
	ReadOnly   bool       `json:"readOnly"`
	ExpiresAt  *time.Time `json:"expiresAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	CreatedAt  time.Time  `json:"createdAt"`
}

const apiKeySelect = `
	SELECT k.id, k.user_id, u.username, k.name, k.prefix, k.read_only, k.expires_at, k.last_used_at, k.created_at
	FROM api_keys k JOIN users u ON u.id = k.user_id`

func scanAPIKey(row Row) (APIKey, error) {
	var k APIKey
	err := row.Scan(&k.ID, &k.UserID, &k.Username, &k.Name, &k.Prefix, &k.ReadOnly, &k.ExpiresAt, &k.LastUsedAt, &k.CreatedAt)
	return k, notFound(err)
}

// CreateAPIKey stores a new key (hash only).
func (s *Store) CreateAPIKey(ctx context.Context, userID, name, prefix string, hash []byte, readOnly bool, expires *time.Time) (APIKey, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO api_keys (user_id, name, prefix, key_hash, read_only, expires_at) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		userID, name, prefix, hash, readOnly, expires).Scan(&id)
	if err != nil {
		return APIKey{}, conflict(err)
	}
	return scanAPIKey(s.pool.QueryRow(ctx, apiKeySelect+` WHERE k.id = $1`, id))
}

// APIKeyByHash finds the key for an incoming request.
func (s *Store) APIKeyByHash(ctx context.Context, hash []byte) (APIKey, error) {
	return scanAPIKey(s.pool.QueryRow(ctx, apiKeySelect+` WHERE k.key_hash = $1`, hash))
}

// ListAPIKeys returns the keys of one user, or of everyone when userID is "".
func (s *Store) ListAPIKeys(ctx context.Context, userID string) ([]APIKey, error) {
	query, args := apiKeySelect+` ORDER BY u.username, k.name`, []any{}
	if userID != "" {
		query, args = apiKeySelect+` WHERE k.user_id = $1 ORDER BY k.name`, []any{userID}
	}
	return queryList(ctx, s.pool, scanAPIKey, query, args...)
}

// CountAPIKeys counts a user's keys (limit per user).
func (s *Store) CountAPIKeys(ctx context.Context, userID string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM api_keys WHERE user_id = $1`, userID).Scan(&n)
	return n, err
}

// DeleteAPIKey removes a key; with userID set only if it belongs to that user.
func (s *Store) DeleteAPIKey(ctx context.Context, id, userID string) (APIKey, error) {
	k, err := scanAPIKey(s.pool.QueryRow(ctx, apiKeySelect+` WHERE k.id = $1`, id))
	if err != nil {
		return APIKey{}, err
	}
	if userID != "" && k.UserID != userID {
		return APIKey{}, ErrNotFound
	}
	_, err = s.pool.Exec(ctx, `DELETE FROM api_keys WHERE id = $1`, id)
	return k, err
}

// TouchAPIKey records the last use, at most once a minute (no write per request).
func (s *Store) TouchAPIKey(ctx context.Context, id string) error {
	now := time.Now()
	_, err := s.pool.Exec(ctx, `UPDATE api_keys SET last_used_at = $2 WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < $3)`,
		id, now, now.Add(-time.Minute))
	return err
}
