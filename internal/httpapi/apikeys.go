package httpapi

// API keys. A key acts as its user — never more — and can be
// read-only (GET/HEAD only). It works only while the user is enabled and still
// may create keys (role api-user, or admin). Managing keys and restoring
// backups need a real login session; a key cannot create other keys.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kubebound/internal/catalog"
	"kubebound/internal/store"
)

const (
	apiKeyPrefix      = "kb_"
	apiKeyLength      = 40 // random characters after the prefix (~238 bits)
	maxAPIKeysPerUser = 20
)

type apiKeyKey struct{}

var apiKeyName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,62}$`)

func hasBearer(r *http.Request) bool {
	return strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ")
}

func hashAPIKey(key string) []byte {
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}

func newAPIKey() (string, error) {
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, apiKeyLength)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(letters))))
		if err != nil {
			return "", err
		}
		b[i] = letters[n.Int64()]
	}
	return apiKeyPrefix + string(b), nil
}

// loadAPIKeySubject authenticates a request with "Authorization: Bearer kb_…".
// A wrong, expired or no-longer-allowed key is refused (401) — the request is
// never treated as anonymous or as the browser session.
func (s *Server) loadAPIKeySubject(w http.ResponseWriter, r *http.Request, next http.Handler) {
	ctx := r.Context()
	// Only refusals of real keys are audited; unknown or malformed keys are not,
	// so anonymous requests cannot fill the audit log.
	refuse := func(reason string) {
		if reason != "" {
			s.audit(ctx, "auth.apikey", "", "failed", reason)
		}
		writeError(w, http.StatusUnauthorized, "invalid or expired API key")
	}
	key := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if !strings.HasPrefix(key, apiKeyPrefix) || len(key) != len(apiKeyPrefix)+apiKeyLength {
		refuse("")
		return
	}
	stored, err := s.opts.Store.APIKeyByHash(ctx, hashAPIKey(key))
	if errors.Is(err, store.ErrNotFound) {
		refuse("")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if stored.ExpiresAt != nil && time.Now().After(*stored.ExpiresAt) {
		refuse("expired key " + stored.Prefix + "…")
		return
	}
	user, err := s.opts.Store.UserByID(ctx, stored.UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if disabled, err := s.opts.Store.IsUserDisabled(ctx, user.ID); err != nil || disabled {
		refuse("user " + user.Username + " is disabled")
		return
	}
	subject, err := s.subjectFor(ctx, user)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !subject.Admin && !subject.APIUser {
		refuse("user " + user.Username + " may no longer use API keys")
		return
	}
	ctx = catalog.WithSubject(ctx, subject)
	ctx = context.WithValue(ctx, userKey{}, user)
	ctx = context.WithValue(ctx, apiKeyKey{}, stored)
	safe := r.Method == http.MethodGet || r.Method == http.MethodHead
	if stored.ReadOnly && !safe {
		writeError(w, http.StatusForbidden, "this API key is read-only")
		return
	}
	s.opts.Store.TouchAPIKey(ctx, stored.ID) //nolint:errcheck // last-used time is informational
	next.ServeHTTP(w, r.WithContext(ctx))
}

// viaAPIKey reports whether the request was authenticated with an API key.
func viaAPIKey(r *http.Request) bool {
	_, ok := r.Context().Value(apiKeyKey{}).(store.APIKey)
	return ok
}

// requireSession refuses API-key requests (key management, restore).
func (s *Server) requireSession(w http.ResponseWriter, r *http.Request) bool {
	if viaAPIKey(r) {
		writeError(w, http.StatusForbidden, "not allowed with an API key; log in to KubeBound")
		return false
	}
	return true
}

func (s *Server) listMyAPIKeys(w http.ResponseWriter, r *http.Request) {
	list, err := s.opts.Store.ListAPIKeys(r.Context(), catalog.SubjectFrom(r.Context()).UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) createAPIKey(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	subject := catalog.SubjectFrom(r.Context())
	if !subject.Admin && !subject.APIUser {
		s.fail(w, r, catalog.ErrForbidden)
		return
	}
	var in struct {
		Name          string `json:"name"`
		ReadOnly      bool   `json:"readOnly"`
		ExpiresInDays int    `json:"expiresInDays"` // 0 = never
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if !apiKeyName.MatchString(in.Name) {
		s.fail(w, r, &catalog.ValidationError{Message: "name: 1-63 letters, digits, space, . _ -"})
		return
	}
	if in.ExpiresInDays < 0 || in.ExpiresInDays > 3650 {
		s.fail(w, r, &catalog.ValidationError{Message: "expiresInDays must be 0 (never) to 3650"})
		return
	}
	if n, err := s.opts.Store.CountAPIKeys(r.Context(), subject.UserID); err != nil || n >= maxAPIKeysPerUser {
		if err == nil {
			err = &catalog.ValidationError{Message: "at most 20 API keys per user; delete an old one first"}
		}
		s.fail(w, r, err)
		return
	}
	var expires *time.Time
	if in.ExpiresInDays > 0 {
		t := time.Now().Add(time.Duration(in.ExpiresInDays) * 24 * time.Hour)
		expires = &t
	}
	key, err := newAPIKey()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	stored, err := s.opts.Store.CreateAPIKey(r.Context(), subject.UserID, in.Name, key[:len(apiKeyPrefix)+6], hashAPIKey(key), in.ReadOnly, expires)
	if errors.Is(err, store.ErrConflict) {
		s.fail(w, r, &catalog.ValidationError{Message: "you already have a key with this name"})
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	detail := "read-write"
	if in.ReadOnly {
		detail = "read-only"
	}
	s.audit(r.Context(), "apikey.create", "apikey/"+in.Name, "ok", detail+", prefix "+stored.Prefix)
	// The key itself is returned only here, once.
	writeJSON(w, http.StatusCreated, map[string]any{"key": key, "apiKey": stored})
}

func (s *Server) deleteMyAPIKey(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	k, err := s.opts.Store.DeleteAPIKey(r.Context(), chi.URLParam(r, "id"), catalog.SubjectFrom(r.Context()).UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(r.Context(), "apikey.delete", "apikey/"+k.Name, "ok", "prefix "+k.Prefix)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listAllAPIKeys(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	list, err := s.opts.Store.ListAPIKeys(r.Context(), "")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) adminDeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) || !s.requireSession(w, r) {
		return
	}
	k, err := s.opts.Store.DeleteAPIKey(r.Context(), chi.URLParam(r, "id"), "")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(r.Context(), "apikey.delete", "apikey/"+k.Username+"/"+k.Name, "ok", "by admin, prefix "+k.Prefix)
	w.WriteHeader(http.StatusNoContent)
}
