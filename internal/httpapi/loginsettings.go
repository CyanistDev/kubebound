package httpapi

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"kubebound/internal/auth/login"
	"kubebound/internal/catalog"
	"kubebound/internal/store"
)

// System → Settings → Login: OIDC and LDAP set up in the UI.
// A field set by an environment variable wins and is read-only here. Saving applies without a restart.

// loginMethods returns the current OIDC/LDAP methods (none in tests that set no holder).
func (s *Server) loginMethods() login.Methods {
	if s.opts.Login == nil {
		return login.Methods{}
	}
	return s.opts.Login.Get()
}

func (s *Server) loadLogin(ctx context.Context) (login.Stored, error) {
	st := login.Defaults()
	err := s.opts.Store.GetSetting(ctx, login.SettingKey, &st)
	if errors.Is(err, store.ErrNotFound) {
		err = nil
	}
	return st, err
}

// loginIn is what the form sends. Secrets: nil = keep the stored one, "" = remove it, text = replace it.
type loginIn struct {
	OIDC struct {
		Enabled              bool     `json:"enabled"`
		Issuer               string   `json:"issuer"`
		ClientID             string   `json:"clientId"`
		ClientSecret         *string  `json:"clientSecret"`
		Scopes               []string `json:"scopes"`
		UsernameClaim        string   `json:"usernameClaim"`
		GroupsClaim          string   `json:"groupsClaim"`
		RequireVerifiedEmail bool     `json:"requireVerifiedEmail"`
		ProviderLogout       *bool    `json:"providerLogout"` // nil = keep (older clients do not send it)
	} `json:"oidc"`
	LDAP struct {
		Enabled            bool    `json:"enabled"`
		URL                string  `json:"url"`
		BindDN             string  `json:"bindDn"`
		BindPassword       *string `json:"bindPassword"`
		UserBase           string  `json:"userBase"`
		UserFilter         string  `json:"userFilter"`
		GroupBase          string  `json:"groupBase"`
		GroupFilter        string  `json:"groupFilter"`
		InsecureSkipVerify bool    `json:"insecureSkipVerify"`
	} `json:"ldap"`
}

func (s *Server) getLoginSettings(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	st, err := s.loadLogin(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	eff, err := login.Merge(s.opts.LoginEnv, st, s.opts.Keys)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	current := s.loginMethods()
	var warnings []string
	if current.LDAP != nil {
		warnings = current.LDAP.Warnings()
	}
	// Values shown are the effective ones (environment values appear read-only); secrets only as "set or not".
	writeJSON(w, http.StatusOK, map[string]any{
		"oidc": map[string]any{
			"enabled": eff.OIDCOn, "issuer": eff.OIDC.Issuer, "clientId": eff.OIDC.ClientID, "hasClientSecret": eff.OIDC.ClientSecret != "",
			"scopes": eff.OIDC.Scopes, "usernameClaim": eff.OIDC.UsernameClaim, "groupsClaim": eff.OIDC.GroupsClaim,
			"requireVerifiedEmail": eff.OIDC.RequireVerifiedEmail, "providerLogout": eff.OIDC.ProviderLogout,
			"redirectUrl":           strings.TrimSuffix(s.opts.BaseURL, "/") + "/api/v1/auth/oidc/callback",
			"postLogoutRedirectUrl": s.postLogoutURL(),
		},
		"ldap": map[string]any{
			"enabled": eff.LDAPOn, "url": eff.LDAP.URL, "bindDn": eff.LDAP.BindDN, "hasBindPassword": eff.LDAP.BindPassword != "",
			"userBase": eff.LDAP.UserBase, "userFilter": eff.LDAP.UserFilter, "groupBase": eff.LDAP.GroupBase,
			"groupFilter": eff.LDAP.GroupFilter, "insecureSkipVerify": eff.LDAP.InsecureSkipVerify, "caFile": eff.LDAP.CAFile,
		},
		"env":      envList(login.Fields(s.opts.LoginEnv)),
		"active":   map[string]bool{"oidc": current.OIDC != nil, "ldap": current.LDAP != nil},
		"warnings": orEmpty(warnings),
	})
}

// mergeLogin applies the form to the stored settings. Fields set by the environment keep their stored value.
func (s *Server) mergeLogin(ctx context.Context, in loginIn) (login.Stored, error) {
	st, err := s.loadLogin(ctx)
	if err != nil {
		return st, err
	}
	env := login.Fields(s.opts.LoginEnv)
	set := func(field string, target *string, value string) {
		if env[field] == "" {
			*target = strings.TrimSpace(value)
		}
	}
	setFlag := func(field string, target *bool, value bool) {
		if env[field] == "" {
			*target = value
		}
	}
	setSecret := func(field string, target *string, value *string, context string) error {
		if env[field] != "" || value == nil {
			return nil
		}
		*target = ""
		if *value == "" {
			return nil
		}
		enc, err := s.opts.Keys.Encrypt([]byte(*value), context)
		*target = enc
		return err
	}
	o, l := &st.OIDC, &st.LDAP
	setFlag("oidc.enabled", &o.Enabled, in.OIDC.Enabled)
	set("oidc.issuer", &o.Issuer, strings.TrimRight(strings.TrimSpace(in.OIDC.Issuer), "/"))
	set("oidc.clientId", &o.ClientID, in.OIDC.ClientID)
	set("oidc.usernameClaim", &o.UsernameClaim, in.OIDC.UsernameClaim)
	set("oidc.groupsClaim", &o.GroupsClaim, in.OIDC.GroupsClaim)
	setFlag("oidc.requireVerifiedEmail", &o.RequireVerifiedEmail, in.OIDC.RequireVerifiedEmail)
	if in.OIDC.ProviderLogout != nil {
		setFlag("oidc.providerLogout", &o.KeepProviderSession, !*in.OIDC.ProviderLogout)
	}
	if env["oidc.scopes"] == "" && in.OIDC.Scopes != nil {
		o.Scopes = nil
		for _, scope := range in.OIDC.Scopes {
			if scope = strings.TrimSpace(scope); scope != "" {
				o.Scopes = append(o.Scopes, scope)
			}
		}
	}
	setFlag("ldap.enabled", &l.Enabled, in.LDAP.Enabled)
	set("ldap.url", &l.URL, in.LDAP.URL)
	set("ldap.bindDn", &l.BindDN, in.LDAP.BindDN)
	set("ldap.userBase", &l.UserBase, in.LDAP.UserBase)
	set("ldap.userFilter", &l.UserFilter, in.LDAP.UserFilter)
	set("ldap.groupBase", &l.GroupBase, in.LDAP.GroupBase)
	set("ldap.groupFilter", &l.GroupFilter, in.LDAP.GroupFilter)
	setFlag("ldap.insecureSkipVerify", &l.InsecureSkipVerify, in.LDAP.InsecureSkipVerify)
	err = errors.Join(
		setSecret("oidc.clientSecret", &o.ClientSecretEnc, in.OIDC.ClientSecret, login.SecretContextOIDC),
		setSecret("ldap.bindPassword", &l.BindPasswordEnc, in.LDAP.BindPassword, login.SecretContextLDAP))
	return st, err
}

// buildLogin merges with the environment and builds the methods; problems come back as a 400 with the reason.
func (s *Server) buildLogin(st login.Stored) (login.Methods, error) {
	eff, err := login.Merge(s.opts.LoginEnv, st, s.opts.Keys)
	if err != nil {
		return login.Methods{}, err
	}
	m, err := login.Build(eff, s.opts.BaseURL, strings.HasPrefix(s.opts.BaseURL, "https://"))
	if err != nil {
		return m, &catalog.ValidationError{Message: err.Error()}
	}
	return m, nil
}

func (s *Server) saveLoginSettings(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var in loginIn
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	st, err := s.mergeLogin(r.Context(), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	m, err := s.buildLogin(st)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// New OIDC settings must reach the provider before they replace working ones.
	before := s.loginMethods().Effective
	if m.OIDC != nil && (!before.OIDCOn || !reflect.DeepEqual(before.OIDC, m.Effective.OIDC)) {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if err := m.OIDC.Check(ctx); err != nil {
			s.fail(w, r, &catalog.ValidationError{Message: "not saved: " + err.Error()})
			return
		}
	}
	if err := s.opts.Store.PutSetting(r.Context(), login.SettingKey, st); err != nil {
		s.fail(w, r, err)
		return
	}
	if s.opts.Login != nil {
		s.opts.Login.Set(m)
	}
	if m.LDAP != nil {
		for _, warning := range m.LDAP.Warnings() {
			s.log.Warn("INSECURE LDAP: " + warning)
		}
	}
	s.audit(r.Context(), "login.save", "settings/login", "ok", "oidc "+onOff(m.OIDC != nil)+", ldap "+onOff(m.LDAP != nil))
	s.respond(w, r, map[string]bool{"ok": true}, nil)
}

// testLogin checks one method with the form's values (nothing is saved): OIDC fetches the discovery
// document, LDAP connects and binds with the search account.
func (s *Server) testLogin(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var in struct {
		loginIn
		Method string `json:"method"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if in.Method != "oidc" && in.Method != "ldap" {
		s.fail(w, r, &catalog.ValidationError{Message: "method must be oidc or ldap"})
		return
	}
	in.OIDC.Enabled, in.LDAP.Enabled = in.Method == "oidc", in.Method == "ldap" // test only the asked method
	st, err := s.mergeLogin(r.Context(), in.loginIn)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	eff, err := login.Merge(s.opts.LoginEnv, st, s.opts.Keys)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	eff.OIDCOn, eff.LDAPOn = in.Method == "oidc", in.Method == "ldap"
	m, err := login.Build(eff, s.opts.BaseURL, false)
	if err == nil {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if m.OIDC != nil {
			err = m.OIDC.Check(ctx)
		} else {
			err = m.LDAP.Ping()
		}
	}
	out := map[string]any{"ok": err == nil}
	if err != nil {
		out["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

// envList lists the fields an environment variable sets, as {field, variable} (sorted; editable fields left out).
// A list, not a map: a key like "oidc.clientSecret" holding text would look like a leaked secret.
func envList(fields map[string]string) []map[string]string {
	out := []map[string]string{}
	for _, field := range slices.Sorted(maps.Keys(fields)) {
		if fields[field] != "" {
			out = append(out, map[string]string{"field": field, "variable": fields[field]})
		}
	}
	return out
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}
