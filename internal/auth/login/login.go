// Package login decides how users can log in with OIDC and LDAP. The settings come from two places: the
// environment (OIDC_* / LDAP_*) and System → Settings → Login (stored in the database).
// An environment variable wins for its own field only; every other field uses the stored value.
// The built methods live in a Holder so a saved change applies without a restart.
package login

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync/atomic"

	"kubebound/internal/auth/ldap"
	"kubebound/internal/auth/oidc"
	"kubebound/internal/config"
)

// SettingKey is the settings row that holds Stored.
const SettingKey = "login"

// Encryption contexts of the two stored secrets.
const (
	SecretContextOIDC = "login/oidc-client-secret"
	SecretContextLDAP = "login/ldap-bind-password"
)

// Keys encrypts the stored secrets (the app key ring).
type Keys interface {
	Encrypt(plaintext []byte, context string) (string, error)
	Decrypt(text string, context string) ([]byte, error)
}

// OIDC is the stored OIDC part. The client secret is kept encrypted.
type OIDC struct {
	Enabled              bool     `json:"enabled"`
	Issuer               string   `json:"issuer"`
	ClientID             string   `json:"clientId"`
	ClientSecretEnc      string   `json:"clientSecretEnc,omitempty"`
	Scopes               []string `json:"scopes"`
	UsernameClaim        string   `json:"usernameClaim"`
	GroupsClaim          string   `json:"groupsClaim"` // dot path into the ID token, e.g. realm_access.roles
	RequireVerifiedEmail bool     `json:"requireVerifiedEmail"`
	// KeepProviderSession switches provider logout off. Stored inverted so settings saved before the option keep it on.
	KeepProviderSession bool `json:"keepProviderSession,omitempty"`
}

// LDAP is the stored LDAP part. The bind password is kept encrypted.
type LDAP struct {
	Enabled            bool   `json:"enabled"`
	URL                string `json:"url"`
	BindDN             string `json:"bindDn"`
	BindPasswordEnc    string `json:"bindPasswordEnc,omitempty"`
	UserBase           string `json:"userBase"`
	UserFilter         string `json:"userFilter"`
	GroupBase          string `json:"groupBase"`
	GroupFilter        string `json:"groupFilter"`
	InsecureSkipVerify bool   `json:"insecureSkipVerify"`
}

// Stored is what Settings → Login saves.
type Stored struct {
	OIDC OIDC `json:"oidc"`
	LDAP LDAP `json:"ldap"`
}

// Defaults are the values used when nothing is stored (the same defaults as the environment variables).
func Defaults() Stored {
	return Stored{
		OIDC: OIDC{Scopes: []string{"openid", "profile", "email"}, UsernameClaim: "preferred_username", GroupsClaim: "groups", RequireVerifiedEmail: true},
		LDAP: LDAP{UserFilter: "(sAMAccountName=%s)"},
	}
}

// Env is what the environment says: the values (with defaults) and which variables are really set.
type Env struct {
	OIDC config.OIDC
	LDAP config.LDAP
	Set  map[string]bool
}

// EnvFrom takes the login part of the loaded configuration.
func EnvFrom(cfg config.Config) Env {
	return Env{OIDC: cfg.OIDC, LDAP: cfg.LDAP, Set: cfg.LoginEnvSet}
}

// fieldVariables maps each form field to its environment variable(s); secrets also have a _FILE form.
var fieldVariables = map[string][]string{
	"oidc.enabled":              {"OIDC_ISSUER"}, // an issuer in the environment turns OIDC on
	"oidc.issuer":               {"OIDC_ISSUER"},
	"oidc.clientId":             {"OIDC_CLIENT_ID"},
	"oidc.clientSecret":         {"OIDC_CLIENT_SECRET", "OIDC_CLIENT_SECRET_FILE"},
	"oidc.scopes":               {"OIDC_SCOPES"},
	"oidc.usernameClaim":        {"OIDC_USERNAME_CLAIM"},
	"oidc.groupsClaim":          {"OIDC_GROUPS_CLAIM"},
	"oidc.requireVerifiedEmail": {"OIDC_REQUIRE_VERIFIED_EMAIL"},
	"oidc.providerLogout":       {"OIDC_PROVIDER_LOGOUT"},
	"ldap.enabled":              {"LDAP_URL"},
	"ldap.url":                  {"LDAP_URL"},
	"ldap.bindDn":               {"LDAP_BIND_DN"},
	"ldap.bindPassword":         {"LDAP_BIND_PASSWORD", "LDAP_BIND_PASSWORD_FILE"},
	"ldap.userBase":             {"LDAP_USER_BASE"},
	"ldap.userFilter":           {"LDAP_USER_FILTER"},
	"ldap.groupBase":            {"LDAP_GROUP_BASE"},
	"ldap.groupFilter":          {"LDAP_GROUP_FILTER"},
	"ldap.insecureSkipVerify":   {"LDAP_INSECURE_SKIP_VERIFY"},
}

// Fields returns, for every form field, the environment variable that sets it ("" = editable in the UI).
func Fields(env Env) map[string]string {
	out := map[string]string{}
	for field, names := range fieldVariables {
		out[field] = ""
		for _, name := range names {
			if env.Set[name] {
				out[field] = name
				break
			}
		}
	}
	return out
}

// Effective is the merged result KubeBound logs in with. Secrets are plain here: never send it to a browser.
type Effective struct {
	OIDCOn, LDAPOn bool
	OIDC           config.OIDC
	LDAP           config.LDAP
}

// Merge applies the environment over the stored settings, field by field, and decrypts the stored secrets.
func Merge(env Env, st Stored, keys Keys) (Effective, error) {
	locked := Fields(env)
	str := func(field, fromEnv, stored string) string {
		if locked[field] != "" {
			return fromEnv
		}
		return strings.TrimSpace(stored)
	}
	flag := func(field string, fromEnv, stored bool) bool {
		if locked[field] != "" {
			return fromEnv
		}
		return stored
	}
	secret := func(field, fromEnv, enc, context string) (string, error) {
		if locked[field] != "" || enc == "" {
			return fromEnv, nil
		}
		plain, err := keys.Decrypt(enc, context)
		if err != nil {
			return "", fmt.Errorf("cannot decrypt the stored %s: %w", field, err)
		}
		return string(plain), nil
	}
	var e Effective
	var err1, err2 error
	e.OIDCOn = flag("oidc.enabled", env.OIDC.Issuer != "", st.OIDC.Enabled)
	e.OIDC = config.OIDC{
		Issuer:               str("oidc.issuer", env.OIDC.Issuer, st.OIDC.Issuer),
		ClientID:             str("oidc.clientId", env.OIDC.ClientID, st.OIDC.ClientID),
		Scopes:               st.OIDC.Scopes,
		UsernameClaim:        str("oidc.usernameClaim", env.OIDC.UsernameClaim, st.OIDC.UsernameClaim),
		GroupsClaim:          str("oidc.groupsClaim", env.OIDC.GroupsClaim, st.OIDC.GroupsClaim),
		RequireVerifiedEmail: flag("oidc.requireVerifiedEmail", env.OIDC.RequireVerifiedEmail, st.OIDC.RequireVerifiedEmail),
		ProviderLogout:       flag("oidc.providerLogout", env.OIDC.ProviderLogout, !st.OIDC.KeepProviderSession),
	}
	if locked["oidc.scopes"] != "" || len(e.OIDC.Scopes) == 0 {
		e.OIDC.Scopes = env.OIDC.Scopes
	}
	e.OIDC.ClientSecret, err1 = secret("oidc.clientSecret", env.OIDC.ClientSecret, st.OIDC.ClientSecretEnc, SecretContextOIDC)

	e.LDAPOn = flag("ldap.enabled", env.LDAP.URL != "", st.LDAP.Enabled)
	e.LDAP = config.LDAP{
		URL:                str("ldap.url", env.LDAP.URL, st.LDAP.URL),
		BindDN:             str("ldap.bindDn", env.LDAP.BindDN, st.LDAP.BindDN),
		UserBase:           str("ldap.userBase", env.LDAP.UserBase, st.LDAP.UserBase),
		UserFilter:         str("ldap.userFilter", env.LDAP.UserFilter, st.LDAP.UserFilter),
		GroupBase:          str("ldap.groupBase", env.LDAP.GroupBase, st.LDAP.GroupBase),
		GroupFilter:        str("ldap.groupFilter", env.LDAP.GroupFilter, st.LDAP.GroupFilter),
		CAFile:             env.LDAP.CAFile, // a file path: environment only
		InsecureSkipVerify: flag("ldap.insecureSkipVerify", env.LDAP.InsecureSkipVerify, st.LDAP.InsecureSkipVerify),
	}
	e.LDAP.BindPassword, err2 = secret("ldap.bindPassword", env.LDAP.BindPassword, st.LDAP.BindPasswordEnc, SecretContextLDAP)
	return e, errors.Join(err1, err2)
}

// Validate reports everything missing at once. Messages name the field, never a secret value.
func (e Effective) Validate() error {
	var errs []error
	need := func(value, what string) {
		if value == "" {
			errs = append(errs, errors.New(what))
		}
	}
	if e.OIDCOn {
		if u, err := url.Parse(e.OIDC.Issuer); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			errs = append(errs, errors.New("OIDC needs an issuer URL like https://keycloak.example.com/realms/main"))
		}
		need(e.OIDC.ClientID, "OIDC needs a client ID")
		need(e.OIDC.ClientSecret, "OIDC needs a client secret")
		need(e.OIDC.UsernameClaim, "OIDC needs a username claim (usually preferred_username)")
	}
	if e.LDAPOn {
		if !strings.HasPrefix(e.LDAP.URL, "ldaps://") && !strings.HasPrefix(e.LDAP.URL, "ldap+starttls://") && !strings.HasPrefix(e.LDAP.URL, "ldap://") {
			errs = append(errs, errors.New("the LDAP URL must start with ldap://, ldaps:// or ldap+starttls://"))
		}
		need(e.LDAP.BindDN, "LDAP needs a bind DN (the search account)")
		need(e.LDAP.BindPassword, "LDAP needs the search account's bind password")
		need(e.LDAP.UserBase, "LDAP needs a user base (where users are searched)")
	}
	return errors.Join(errs...)
}

// Methods are the built login methods (nil = off) and the settings they were built from.
type Methods struct {
	OIDC      *oidc.Provider
	LDAP      *ldap.Authenticator
	Effective Effective
}

// Build validates and creates the methods. OIDC discovery happens on first use (or with Check).
func Build(e Effective, baseURL string, secureCookie bool) (Methods, error) {
	if err := e.Validate(); err != nil {
		return Methods{}, err
	}
	m := Methods{Effective: e}
	if e.OIDCOn {
		m.OIDC = oidc.New(oidc.Config{
			Issuer: e.OIDC.Issuer, ClientID: e.OIDC.ClientID, ClientSecret: e.OIDC.ClientSecret,
			RedirectURL: strings.TrimSuffix(baseURL, "/") + "/api/v1/auth/oidc/callback",
			Scopes:      e.OIDC.Scopes, GroupsClaim: e.OIDC.GroupsClaim, UsernameClaim: e.OIDC.UsernameClaim,
			SecureCookie: secureCookie, RequireVerifiedEmail: e.OIDC.RequireVerifiedEmail, ProviderLogout: e.OIDC.ProviderLogout,
		})
	}
	if e.LDAPOn {
		a, err := ldap.New(ldap.Config{
			URL: e.LDAP.URL, BindDN: e.LDAP.BindDN, BindPassword: e.LDAP.BindPassword,
			UserBase: e.LDAP.UserBase, UserFilter: e.LDAP.UserFilter, GroupBase: e.LDAP.GroupBase, GroupFilter: e.LDAP.GroupFilter,
			CAFile: e.LDAP.CAFile, InsecureSkipVerify: e.LDAP.InsecureSkipVerify,
		})
		if err != nil {
			return Methods{}, err
		}
		m.LDAP = a
	}
	return m, nil
}

// Holder keeps the current methods; Set swaps them in for every following request.
type Holder struct {
	current atomic.Pointer[Methods]
}

// Get returns the current methods (none when nothing was set).
func (h *Holder) Get() Methods {
	if m := h.current.Load(); m != nil {
		return *m
	}
	return Methods{}
}

// Set replaces the methods.
func (h *Holder) Set(m Methods) {
	h.current.Store(&m)
}
