package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"kubebound/internal/auth/ldap"
	"kubebound/internal/auth/local"
	"kubebound/internal/authz"
	"kubebound/internal/catalog"
	"kubebound/internal/store"
	"kubebound/internal/template"
)

// publicConfig tells the login page which methods exist and carries the
// branding (white-labeling reads from here later).
func (s *Server) publicConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"productName": s.opts.ProductName,
		"podSecurity": template.PodSecurityEnforced, // false: the template editor hides the level
		"loginMethods": map[string]bool{
			"local": true,
			"oidc":  s.loginMethods().OIDC != nil,
			"ldap":  s.loginMethods().LDAP != nil,
		},
	})
}

// Login limits (see login).
const (
	loginWindow = 15 * time.Minute // limits: LOGIN_LIMIT_PER_USER (5) and _PER_IP (20)
)

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Source   string `json:"source"` // "local" (default) or "ldap"
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	ctx := catalog.WithSubject(r.Context(), authz.Subject{Name: in.Username})
	action := "login.local"
	if in.Source == "ldap" && s.loginMethods().LDAP != nil {
		action = "login.ldap"
	}

	// Login limits per client address (local and LDAP): too many failures for
	// this username from this address, or from this address at all, are refused
	// before the password is checked. Other addresses are not affected, so
	// nobody can lock out another user (or the admin).
	ip, _ := r.Context().Value(ipKey{}).(string)
	fromIP, forUser, err := s.opts.Store.LoginFailures(r.Context(), ip, in.Username, time.Now().Add(-loginWindow))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if s.opts.LoginLimitPerIP > 0 && fromIP >= s.opts.LoginLimitPerIP {
		s.audit(ctx, action, "user/"+in.Username, "blocked", "too many failed logins from this address")
		writeError(w, http.StatusTooManyRequests, "Too many failed logins from your address. Please wait 15 minutes.")
		return
	}
	if s.opts.LoginLimitPerUser > 0 && forUser >= s.opts.LoginLimitPerUser {
		s.audit(ctx, action, "user/"+in.Username, "blocked", "too many failed logins for this username from this address")
		s.fail(w, r, local.ErrLocked) // same answer as a wrong password
		return
	}

	var user store.User
	if action == "login.ldap" {
		user, err = s.ldapLogin(r.Context(), in.Username, in.Password)
	} else {
		user, err = s.opts.Local.Login(r.Context(), in.Username, in.Password)
	}
	if err != nil {
		if errors.Is(err, local.ErrInvalidLogin) || errors.Is(err, ldap.ErrInvalidLogin) {
			if recErr := s.opts.Store.RecordLoginFailure(r.Context(), ip, in.Username); recErr != nil {
				s.log.Error("record login failure", "error", recErr)
			}
		}
		s.audit(ctx, action, "user/"+in.Username, "failed", err.Error())
		s.fail(w, r, err)
		return
	}
	if err := s.opts.Store.ClearLoginFailures(r.Context(), ip, in.Username); err != nil {
		s.log.Error("clear login failures", "error", err)
	}
	if disabled, _ := s.opts.Store.IsUserDisabled(r.Context(), user.ID); disabled {
		s.audit(ctx, action, "user/"+in.Username, "failed", "account is disabled")
		writeError(w, http.StatusForbidden, "This account is disabled. Ask an administrator.")
		return
	}
	_ = s.opts.Store.RecordLogin(r.Context(), user.ID)
	if err := s.opts.Sessions.Start(r.Context(), w, user.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	if p := s.loginMethods().OIDC; p != nil {
		p.ForgetIDToken(w) // a left-over OIDC logout cookie must not send this session's logout to the provider
	}
	s.audit(ctx, action, "user/"+user.Username, "ok", "")
	writeJSON(w, http.StatusOK, user)
}

// logout ends the KubeBound session. After an OIDC login it also returns the provider's logout address (the UI sends
// the browser there), so the provider session ends too; when the provider is not reachable, only KubeBound's ends.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if err := s.opts.Sessions.End(w, r); err != nil {
		s.fail(w, r, err)
		return
	}
	var redirect *string
	if p := s.loginMethods().OIDC; p != nil {
		target, err := p.LogoutURL(r, s.postLogoutURL())
		if err != nil {
			s.log.Warn("oidc logout: provider not reachable, logged out of KubeBound only", "error", err)
		}
		if target != "" {
			redirect = &target
		}
		p.ForgetIDToken(w)
	}
	s.audit(r.Context(), "logout", "", "ok", "")
	writeJSON(w, http.StatusOK, map[string]any{"redirect": redirect})
}

// postLogoutURL is where the provider sends the browser after its logout; register it there.
func (s *Server) postLogoutURL() string {
	return strings.TrimSuffix(s.opts.BaseURL, "/") + "/login"
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userKey{}).(store.User)
	user.Roles = orEmpty(user.Roles)
	subject := catalog.SubjectFrom(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"user":                  user,
		"isAdmin":               subject.Admin,
		"canCreateTemplates":    subject.Admin || subject.TemplateCreator,
		"canCreateCatalogItems": subject.Admin || subject.SKUCreator,
		"canAuthor":             subject.Admin || subject.TemplateCreator || subject.SKUCreator,
		"canCreateApiKeys":      subject.Admin || subject.APIUser,
		"backupEnabled":         subject.Admin && s.opts.Backup,
		"viaApiKey":             viaAPIKey(r),
		"assistant":             s.assistantOn(r.Context()),
	})
}

func (s *Server) oidcStart(w http.ResponseWriter, r *http.Request) {
	if s.loginMethods().OIDC == nil {
		writeError(w, http.StatusNotFound, "OIDC login is not configured")
		return
	}
	if err := s.loginMethods().OIDC.Start(w, r); err != nil {
		s.log.Error("oidc start", "error", err)
		redirectToLogin(w, r, "The login provider is not reachable.")
	}
}

func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	if s.loginMethods().OIDC == nil {
		writeError(w, http.StatusNotFound, "OIDC login is not configured")
		return
	}
	identity, err := s.loginMethods().OIDC.Finish(w, r)
	if err != nil {
		s.log.Warn("oidc login failed", "error", err)
		s.audit(r.Context(), "login.oidc", "", "failed", err.Error())
		redirectToLogin(w, r, "Login failed: "+err.Error())
		return
	}

	groups := make([]string, 0, len(identity.Groups))
	for _, g := range identity.Groups {
		groups = append(groups, "oidc:"+g)
	}
	user, err := s.opts.Store.UpsertExternalUser(r.Context(), "oidc", identity.Username, identity.DisplayName, identity.Email, groups)
	if errors.Is(err, store.ErrNoEmail) {
		s.audit(r.Context(), "login.oidc", "user/"+identity.Username, "failed", err.Error())
		redirectToLogin(w, r, "Login failed: "+err.Error())
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if disabled, _ := s.opts.Store.IsUserDisabled(r.Context(), user.ID); disabled {
		s.audit(r.Context(), "login.oidc", "user/"+user.Username, "failed", "account is disabled")
		redirectToLogin(w, r, "This account is disabled. Ask an administrator.")
		return
	}
	_ = s.opts.Store.RecordLogin(r.Context(), user.ID)
	if err := s.opts.Sessions.Start(r.Context(), w, user.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(catalog.WithSubject(r.Context(), authz.Subject{UserID: user.ID, Name: user.Username}), "login.oidc", "user/"+user.Username, "ok", "")
	// The UI's /login route sends a signed-in user to their landing page (admins: Overview).
	http.Redirect(w, r, "/login", http.StatusFound)
}

func redirectToLogin(w http.ResponseWriter, r *http.Request, message string) {
	http.Redirect(w, r, "/login?error="+url.QueryEscape(message), http.StatusFound)
}

// ldapLogin checks the password against the directory and stores the user
// with their groups as "ldap:<group>" (replaced at every login).
func (s *Server) ldapLogin(ctx context.Context, username, password string) (store.User, error) {
	id, err := s.loginMethods().LDAP.Login(username, password)
	if err != nil {
		if !errors.Is(err, ldap.ErrInvalidLogin) {
			s.log.Error("ldap login", "error", err)
		}
		return store.User{}, err
	}
	groups := make([]string, 0, len(id.Groups))
	for _, g := range id.Groups {
		groups = append(groups, "ldap:"+g)
	}
	return s.opts.Store.UpsertExternalUser(ctx, "ldap", id.Username, id.DisplayName, id.Email, groups)
}
