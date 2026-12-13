package store

import (
	"context"
	"strings"
	"time"
)

// RecordLoginFailure remembers one failed login from an address.
func (s *Store) RecordLoginFailure(ctx context.Context, ip, username string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO login_failures (ip, username) VALUES ($1, $2)`, ip, strings.ToLower(username))
	return err
}

// LoginFailures counts failures from an address since t: all usernames, and
// the given username only.
func (s *Store) LoginFailures(ctx context.Context, ip, username string, since time.Time) (fromIP, forUser int, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE username = $2)
		FROM login_failures WHERE ip = $1 AND at > $3`, ip, strings.ToLower(username), since).Scan(&fromIP, &forUser)
	return fromIP, forUser, err
}

// ClearLoginFailures forgets a username's failures from an address (after a good login).
func (s *Store) ClearLoginFailures(ctx context.Context, ip, username string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM login_failures WHERE ip = $1 AND username = $2`, ip, strings.ToLower(username))
	return err
}
