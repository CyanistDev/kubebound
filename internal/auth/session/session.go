// Package session manages login sessions: a random id in an HttpOnly cookie,
// only its SHA-256 hash in PostgreSQL, idle and absolute timeouts.
package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"time"

	"kubebound/internal/store"
)

// CookieName is the session cookie.
const CookieName = "kubebound_session"

// Timeouts.
const (
	IdleTimeout     = 8 * time.Hour
	AbsoluteTimeout = 24 * time.Hour
)

// Store is the part of store.Store sessions need.
type Store interface {
	CreateSession(ctx context.Context, idHash []byte, userID string, expires time.Time) error
	TouchSession(ctx context.Context, idHash []byte, idle time.Duration) (string, error)
	DeleteSession(ctx context.Context, idHash []byte) error
}

// Manager creates, reads and ends sessions.
type Manager struct {
	store        Store
	secureCookie bool // false only for plain-http local testing
}

// NewManager creates a Manager. secureCookie should be true unless the base URL is http://.
func NewManager(s Store, secureCookie bool) *Manager {
	return &Manager{store: s, secureCookie: secureCookie}
}

// Start creates a session for userID and sets the cookie.
func (m *Manager) Start(ctx context.Context, w http.ResponseWriter, userID string) error {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	id := base64.RawURLEncoding.EncodeToString(raw)
	if err := m.store.CreateSession(ctx, hash(id), userID, time.Now().Add(AbsoluteTimeout)); err != nil {
		return err
	}
	http.SetCookie(w, m.cookie(id, int(AbsoluteTimeout.Seconds())))
	return nil
}

// UserID returns the logged-in user's id, or "" if there is no valid session.
func (m *Manager) UserID(r *http.Request) (string, error) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return "", nil //nolint:nilerr // no cookie = not logged in
	}
	userID, err := m.store.TouchSession(r.Context(), hash(c.Value), IdleTimeout)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil // expired or unknown: logged out
	}
	return userID, err
}

// End deletes the session and clears the cookie.
func (m *Manager) End(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
		if err := m.store.DeleteSession(r.Context(), hash(c.Value)); err != nil {
			return err
		}
	}
	http.SetCookie(w, m.cookie("", -1))
	return nil
}

func (m *Manager) cookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   m.secureCookie,
		SameSite: http.SameSiteLaxMode,
	}
}

func hash(id string) []byte {
	sum := sha256.Sum256([]byte(id))
	return sum[:]
}
