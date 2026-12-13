package store

import (
	"context"
	"time"
)

// CreateSession stores a new session by the hash of its cookie value.
func (s *Store) CreateSession(ctx context.Context, idHash []byte, userID string, expires time.Time) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO sessions (id_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
		idHash, userID, expires)
	return err
}

// TouchSession returns the session's user id if the session is valid, and
// marks it as used now. idle is the idle timeout.
func (s *Store) TouchSession(ctx context.Context, idHash []byte, idle time.Duration) (string, error) {
	var userID string
	err := s.pool.QueryRow(ctx, `
		UPDATE sessions SET last_seen_at = now()
		WHERE id_hash = $1 AND expires_at > $2 AND last_seen_at > $3
		RETURNING user_id`, idHash, time.Now(), time.Now().Add(-idle)).Scan(&userID)
	return userID, notFound(err)
}

// DeleteSession ends a session (logout).
func (s *Store) DeleteSession(ctx context.Context, idHash []byte) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE id_hash = $1`, idHash)
	return err
}
