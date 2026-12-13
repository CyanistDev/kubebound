// Package oidc implements login through an OpenID Connect provider such as
// Keycloak: the browser is redirected to the provider (authorization code
// flow with PKCE, state and nonce), so KubeBound never sees the password.
package oidc

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	flowCookie = "kubebound_oidc"
	flowMaxAge = 10 * time.Minute
)

// Config is the provider setup (from OIDC_* variables).
type Config struct {
	Issuer        string
	ClientID      string
	ClientSecret  string
	RedirectURL   string // <base URL>/api/v1/auth/oidc/callback
	Scopes        []string
	GroupsClaim   string
	UsernameClaim string
	SecureCookie  bool
	// RequireVerifiedEmail refuses logins whose e-mail the provider has not verified (default on).
	RequireVerifiedEmail bool
	// ProviderLogout sends the browser to the provider's end_session_endpoint on logout (default on).
	ProviderLogout bool
}

// Identity is the user as the provider describes them.
type Identity struct {
	Username    string
	DisplayName string
	Email       string
	Groups      []string // without the "oidc:" prefix
}

// Provider talks to the OIDC provider. Discovery happens on first use, so
// KubeBound starts even when the provider is down.
type Provider struct {
	cfg Config

	mu         sync.Mutex
	oauth      *oauth2.Config
	verifier   *gooidc.IDTokenVerifier
	endSession string // the provider's end_session_endpoint; "" when it has none
}

// New creates a provider.
func New(cfg Config) *Provider {
	return &Provider{cfg: cfg}
}

func (p *Provider) setup(ctx context.Context) (*oauth2.Config, *gooidc.IDTokenVerifier, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.oauth != nil {
		return p.oauth, p.verifier, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	provider, err := gooidc.NewProvider(ctx, p.cfg.Issuer)
	if err != nil {
		return nil, nil, fmt.Errorf("OIDC discovery for %s: %w", p.cfg.Issuer, err)
	}
	p.oauth = &oauth2.Config{
		ClientID:     p.cfg.ClientID,
		ClientSecret: p.cfg.ClientSecret,
		RedirectURL:  p.cfg.RedirectURL,
		Endpoint:     provider.Endpoint(),
		Scopes:       p.cfg.Scopes,
	}
	p.verifier = provider.Verifier(&gooidc.Config{ClientID: p.cfg.ClientID})
	var extra struct {
		EndSession string `json:"end_session_endpoint"`
	}
	_ = provider.Claims(&extra) // optional in the discovery document
	p.endSession = extra.EndSession
	return p.oauth, p.verifier, nil
}

// Check fetches the provider's discovery document (used before saving new settings and by the Test button).
func (p *Provider) Check(ctx context.Context) error {
	_, _, err := p.setup(ctx)
	return err
}

// Start redirects the browser to the provider's login page.
func (p *Provider) Start(w http.ResponseWriter, r *http.Request) error {
	oauth, _, err := p.setup(r.Context())
	if err != nil {
		return err
	}
	state, err1 := randomString()
	nonce, err2 := randomString()
	if err := errors.Join(err1, err2); err != nil {
		return err
	}
	verifier := oauth2.GenerateVerifier()

	// The flow values live in a short-lived cookie: no server-side state, any replica can finish the login.
	http.SetCookie(w, &http.Cookie{
		Name: flowCookie, Value: state + "." + nonce + "." + verifier, Path: "/api/v1/auth/oidc",
		MaxAge: int(flowMaxAge.Seconds()), HttpOnly: true, Secure: p.cfg.SecureCookie, SameSite: http.SameSiteLaxMode,
	})
	url := oauth.AuthCodeURL(state, gooidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier))
	http.Redirect(w, r, url, http.StatusFound)
	return nil
}

// Finish handles the provider's redirect back and returns the identity.
func (p *Provider) Finish(w http.ResponseWriter, r *http.Request) (Identity, error) {
	oauth, verifier, err := p.setup(r.Context())
	if err != nil {
		return Identity{}, err
	}

	cookie, err := r.Cookie(flowCookie)
	http.SetCookie(w, &http.Cookie{Name: flowCookie, Value: "", Path: "/api/v1/auth/oidc", MaxAge: -1, HttpOnly: true, Secure: p.cfg.SecureCookie})
	if err != nil {
		return Identity{}, errors.New("login took too long or cookies are blocked; please try again")
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 3 || r.URL.Query().Get("state") != parts[0] {
		return Identity{}, errors.New("login state does not match; please try again")
	}
	if e := r.URL.Query().Get("error"); e != "" {
		return Identity{}, fmt.Errorf("provider refused the login: %s", e)
	}

	token, err := oauth.Exchange(r.Context(), r.URL.Query().Get("code"), oauth2.VerifierOption(parts[2]))
	if err != nil {
		return Identity{}, fmt.Errorf("exchange code: %w", err)
	}
	rawID, ok := token.Extra("id_token").(string)
	if !ok {
		return Identity{}, errors.New("provider sent no id_token")
	}
	idToken, err := verifier.Verify(r.Context(), rawID)
	if err != nil {
		return Identity{}, fmt.Errorf("verify id_token: %w", err)
	}
	if idToken.Nonce != parts[1] {
		return Identity{}, errors.New("id_token nonce does not match")
	}
	p.rememberIDToken(w, rawID)

	var claims map[string]any
	if err := idToken.Claims(&claims); err != nil {
		return Identity{}, err
	}
	return p.identity(claims)
}

func (p *Provider) identity(claims map[string]any) (Identity, error) {
	username, _ := claims[p.cfg.UsernameClaim].(string)
	if username == "" {
		return Identity{}, fmt.Errorf("id_token has no %q claim", p.cfg.UsernameClaim)
	}
	id := Identity{Username: username}
	id.DisplayName, _ = claims["name"].(string)
	id.Email, _ = claims["email"].(string)
	// The e-mail identifies the KubeBound account (shared with LDAP logins), so
	// it must be one the provider has verified; otherwise anyone could claim it.
	if id.Email == "" {
		return Identity{}, errors.New("the identity provider did not send an e-mail address; it is needed to log in")
	}
	if verified, _ := claims["email_verified"].(bool); p.cfg.RequireVerifiedEmail && !verified {
		return Identity{}, errors.New("the identity provider did not send a verified e-mail address; it is needed to log in")
	}
	id.Groups = groupNames(claimAt(claims, p.cfg.GroupsClaim))
	return id, nil
}

// claimAt follows a dot path ("realm_access.roles") into the token's claims; nil when a step is missing.
func claimAt(claims map[string]any, path string) any {
	var value any = claims
	for _, step := range strings.Split(path, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = object[step]
	}
	return value
}

// groupNames accepts a list of strings or one string. Names keep their case and inner spaces ("Platform Team");
// Keycloak's leading "/" and outer spaces are removed, empty entries dropped.
func groupNames(value any) []string {
	var raw []any
	switch v := value.(type) {
	case []any:
		raw = v
	case string:
		raw = []any{v}
	}
	var names []string
	for _, item := range raw {
		name, ok := item.(string)
		if !ok {
			continue
		}
		if name = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "/")); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func randomString() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
