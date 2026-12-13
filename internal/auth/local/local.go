// Package local handles username/password accounts stored in KubeBound:
// argon2id hashing, login and the bootstrap admin. Failed-login limits
// (per address, local and LDAP alike) are enforced by the HTTP layer.
package local

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"

	"kubebound/internal/store"
)

// argon2id parameters (OWASP recommendation: m=19 MiB, t=2, p=1).
const (
	argonMemoryKiB = 19 * 1024
	argonTime      = 2
	argonThreads   = 1
	argonKeyLen    = 32
	saltLen        = 16
)

// ErrInvalidLogin is returned for a wrong username or password. Both cases
// give the same error so usernames cannot be guessed.
var ErrInvalidLogin = errors.New("invalid username or password")

// ErrLocked is returned while a username is blocked for the caller's address
// after too many failures (see httpapi login limits).
var ErrLocked = errors.New("too many failed logins for this account from this address")

// HashPassword returns an encoded argon2id hash.
func HashPassword(password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemoryKiB, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// CheckPassword compares a password with an encoded hash in constant time.
func CheckPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var memory, iterations uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &threads); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, iterations, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// Store is the part of store.Store this package needs.
type Store interface {
	LocalLoginByUsername(ctx context.Context, username string) (store.LocalLogin, error)
	HasAdmin(ctx context.Context) (bool, error)
	CreateLocalUser(ctx context.Context, u store.NewLocalUser) (store.User, error)
}

// Authenticator checks local logins.
type Authenticator struct {
	store     Store
	adminOnly bool // LOCAL_LOGIN=admin-only
	now       func() time.Time
}

// New creates an Authenticator. adminOnly limits local login to admins (break-glass).
func New(s Store, adminOnly bool) *Authenticator {
	return &Authenticator{store: s, adminOnly: adminOnly, now: time.Now}
}

// dummyHash is checked when the user does not exist, so both paths take the same time. Made on first use: at
// start-up it cost every process (also the storage helper) 19 MiB and about 30 ms.
var dummyHash = sync.OnceValue(func() string { h, _ := HashPassword("not-a-real-password"); return h })

// Login returns the user if username and password are right.
func (a *Authenticator) Login(ctx context.Context, username, password string) (store.User, error) {
	login, err := a.store.LocalLoginByUsername(ctx, username)
	if errors.Is(err, store.ErrNotFound) {
		CheckPassword(password, dummyHash())
		return store.User{}, ErrInvalidLogin
	}
	if err != nil {
		return store.User{}, err
	}
	if !CheckPassword(password, login.PasswordHash) {
		return store.User{}, ErrInvalidLogin
	}
	if a.adminOnly && !login.User.IsAdmin {
		return store.User{}, ErrInvalidLogin
	}
	return login.User, nil
}

// EnsureBootstrapAdmin creates the first admin when no admin exists and a
// password is configured. It reports whether a user was created.
func EnsureBootstrapAdmin(ctx context.Context, s Store, username, password string) (bool, error) {
	hasAdmin, err := s.HasAdmin(ctx)
	if err != nil || hasAdmin || password == "" {
		return false, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return false, err
	}
	_, err = s.CreateLocalUser(ctx, store.NewLocalUser{
		Username: username, DisplayName: "Administrator", PasswordHash: hash, IsAdmin: true,
	})
	if errors.Is(err, store.ErrConflict) {
		return false, fmt.Errorf("bootstrap admin %q exists but is not an admin; fix it in the database", username)
	}
	return err == nil, err
}
