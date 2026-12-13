package oidc

import (
	"net/http"
	"net/url"
	"strings"
)

// Logout at the provider (OpenID Connect RP-Initiated Logout): after KubeBound ends its own session, the browser goes
// to the provider's end_session_endpoint, which ends the provider session and sends it back to KubeBound's login page.
// The ID token of the login goes along as id_token_hint, so the provider does not ask "Do you want to log out?".

// LogoutCookie keeps the login's ID token for the logout, sent only to the logout route. Like the login flow cookie
// it keeps KubeBound stateless: any replica can do the logout.
const LogoutCookie = "kubebound_oidc_logout"

const (
	logoutPath = "/api/v1/auth/logout"
	// Browsers drop cookies over about 4 KB; a bigger token (many groups) is not kept, only the fact of the OIDC login.
	maxTokenInCookie = 3500
	tooBigMarker     = "-"
	logoutCookieAge  = 24 * 60 * 60 // as long as the longest session
)

// rememberIDToken stores the ID token of a successful login for the logout (only when provider logout is on).
func (p *Provider) rememberIDToken(w http.ResponseWriter, rawID string) {
	if !p.cfg.ProviderLogout {
		return
	}
	value := rawID
	if len(value) > maxTokenInCookie {
		value = tooBigMarker
	}
	http.SetCookie(w, p.logoutCookie(value, logoutCookieAge))
}

// ForgetIDToken removes the logout cookie (at logout, and at a local or LDAP login).
func (p *Provider) ForgetIDToken(w http.ResponseWriter) {
	http.SetCookie(w, p.logoutCookie("", -1))
}

func (p *Provider) logoutCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: LogoutCookie, Value: value, Path: logoutPath, MaxAge: maxAge, HttpOnly: true,
		Secure: p.cfg.SecureCookie, SameSite: http.SameSiteLaxMode}
}

// LogoutURL is the provider address to send the browser to after a logout, or "" when there is nothing to do there:
// provider logout off, the session did not come from OIDC, or the provider has no end_session_endpoint.
// afterLogout is where the provider sends the browser back (it must be registered there as a post-logout redirect URI).
func (p *Provider) LogoutURL(r *http.Request, afterLogout string) (string, error) {
	cookie, err := r.Cookie(LogoutCookie)
	if !p.cfg.ProviderLogout || err != nil || cookie.Value == "" {
		return "", nil //nolint:nilerr // no cookie = not an OIDC session
	}
	if _, _, err := p.setup(r.Context()); err != nil {
		return "", err
	}
	if p.endSession == "" {
		return "", nil
	}
	query := url.Values{"client_id": {p.cfg.ClientID}, "post_logout_redirect_uri": {afterLogout}}
	if cookie.Value != tooBigMarker {
		query.Set("id_token_hint", cookie.Value)
	}
	separator := "?"
	if strings.Contains(p.endSession, "?") {
		separator = "&"
	}
	return p.endSession + separator + query.Encode(), nil
}
