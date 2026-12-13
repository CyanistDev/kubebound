// Package ldap implements login against LDAP / Active Directory with
// bind-search-bind: bind with a search account, find the user, bind as the
// user to check the password, then read their groups. LDAPS or StartTLS with
// verified certificates is the default; plain ldap:// and unverified
// certificates are allowed when configured, and each logs a warning at start.
package ldap

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	goldap "github.com/go-ldap/ldap/v3"
)

// ErrInvalidLogin is returned for unknown users and wrong passwords alike.
var ErrInvalidLogin = errors.New("invalid username or password")

const timeout = 10 * time.Second

// Config comes from LDAP_*.
type Config struct {
	URL          string // ldaps://dc:636, ldap+starttls://dc:389, or ldap://dc:389 (plain: passwords in clear text)
	BindDN       string // search account
	BindPassword string
	UserBase     string // where users are searched
	UserFilter   string // %s = escaped username, e.g. (sAMAccountName=%s)
	GroupBase    string // empty = use the user's memberOf attribute
	GroupFilter  string // %s = escaped user DN; AD nested groups: (member:1.2.840.113556.1.4.1941:=%s)
	CAFile       string // optional extra CA (the system/EXTRA_CA_DIR trust is used too)
	// InsecureSkipVerify accepts any server certificate (LDAP_INSECURE_SKIP_VERIFY).
	InsecureSkipVerify bool
}

// Identity is the user as the directory describes them.
type Identity struct {
	Username    string
	DisplayName string
	Email       string
	Groups      []string // group CNs, without the "ldap:" prefix
}

// Authenticator checks LDAP logins.
type Authenticator struct {
	cfg   Config
	host  string
	tls   bool // true = ldaps://
	plain bool // true = ldap:// (no TLS at all); both false = StartTLS
	addr  string
}

// New validates the configuration.
func New(cfg Config) (*Authenticator, error) {
	u, err := url.Parse(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("LDAP_URL: %w", err)
	}
	a := &Authenticator{cfg: cfg, host: u.Hostname()}
	switch u.Scheme {
	case "ldaps":
		a.tls, a.addr = true, hostPort(u, "636")
	case "ldap+starttls":
		a.addr = hostPort(u, "389")
	case "ldap":
		a.plain, a.addr = true, hostPort(u, "389")
	default:
		return nil, errors.New("LDAP_URL must start with ldap://, ldaps:// or ldap+starttls://")
	}
	if cfg.BindDN == "" || cfg.BindPassword == "" || cfg.UserBase == "" {
		return nil, errors.New("LDAP needs LDAP_BIND_DN, _BIND_PASSWORD and _USER_BASE")
	}
	if a.cfg.UserFilter == "" {
		a.cfg.UserFilter = "(sAMAccountName=%s)"
	}
	if a.cfg.GroupFilter == "" {
		a.cfg.GroupFilter = "(member=%s)"
	}
	return a, nil
}

func hostPort(u *url.URL, defaultPort string) string {
	if u.Port() != "" {
		return u.Host
	}
	return net.JoinHostPort(u.Hostname(), defaultPort)
}

// Login checks username + password and returns the user's identity.
func (a *Authenticator) Login(username, password string) (Identity, error) {
	username = strings.TrimSpace(username)
	// An empty password would be an "unauthenticated bind", which LDAP servers accept. Never allow it.
	if username == "" || password == "" {
		return Identity{}, ErrInvalidLogin
	}

	conn, err := a.connect()
	if err != nil {
		return Identity{}, err
	}
	defer conn.Close()

	// 1. Find the user with the search account.
	if err := conn.Bind(a.cfg.BindDN, a.cfg.BindPassword); err != nil {
		return Identity{}, fmt.Errorf("LDAP search account bind failed: %w", err)
	}
	search := goldap.NewSearchRequest(a.cfg.UserBase, goldap.ScopeWholeSubtree, goldap.NeverDerefAliases, 2, int(timeout.Seconds()), false,
		fillFilter(a.cfg.UserFilter, username),
		[]string{"dn", "displayName", "cn", "mail", "memberOf"}, nil)
	found, err := conn.Search(search)
	if err != nil {
		return Identity{}, fmt.Errorf("LDAP user search failed: %w", err)
	}
	if len(found.Entries) != 1 {
		return Identity{}, ErrInvalidLogin
	}
	entry := found.Entries[0]

	// 2. Check the password by binding as the user.
	if err := conn.Bind(entry.DN, password); err != nil {
		if goldap.IsErrorWithCode(err, goldap.LDAPResultInvalidCredentials) {
			return Identity{}, ErrInvalidLogin
		}
		return Identity{}, fmt.Errorf("LDAP user bind failed: %w", err)
	}

	id := Identity{
		Username:    strings.ToLower(username),
		DisplayName: first(entry.GetAttributeValue("displayName"), entry.GetAttributeValue("cn")),
		Email:       entry.GetAttributeValue("mail"),
	}

	// 3. Groups: a group search (supports AD nested groups) or the memberOf attribute.
	if a.cfg.GroupBase == "" {
		id.Groups = cnsOf(entry.GetAttributeValues("memberOf"))
		return id, nil
	}
	if err := conn.Bind(a.cfg.BindDN, a.cfg.BindPassword); err != nil {
		return Identity{}, fmt.Errorf("LDAP search account bind failed: %w", err)
	}
	groupSearch := goldap.NewSearchRequest(a.cfg.GroupBase, goldap.ScopeWholeSubtree, goldap.NeverDerefAliases, 1000, int(timeout.Seconds()), false,
		fillFilter(a.cfg.GroupFilter, entry.DN), []string{"cn"}, nil)
	groups, err := conn.Search(groupSearch)
	if err != nil {
		return Identity{}, fmt.Errorf("LDAP group search failed: %w", err)
	}
	for _, g := range groups.Entries {
		if cn := g.GetAttributeValue("cn"); cn != "" {
			id.Groups = append(id.Groups, cn)
		}
	}
	return id, nil
}

// Warnings lists the unsafe choices in this setup; KubeBound logs each one at start.
func (a *Authenticator) Warnings() []string {
	var w []string
	if a.plain {
		w = append(w, "LDAP uses plain ldap:// without TLS: every login password and the search account's password cross the network in clear text. Use ldaps:// or ldap+starttls://.")
	}
	if a.cfg.InsecureSkipVerify && !a.plain {
		w = append(w, "LDAP server certificate is not verified (LDAP_INSECURE_SKIP_VERIFY=true): anyone who can intercept the connection can read passwords. Trust the CA instead (LDAP_CA_FILE or EXTRA_CA_DIR).")
	}
	return w
}

// Ping connects and binds with the search account (the Test button in Settings → Login).
func (a *Authenticator) Ping() error {
	conn, err := a.connect()
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.Bind(a.cfg.BindDN, a.cfg.BindPassword); err != nil {
		return fmt.Errorf("the search account could not bind: %w", err)
	}
	return nil
}

func (a *Authenticator) connect() (*goldap.Conn, error) {
	tlsConfig, err := a.tlsConfig()
	if err != nil {
		return nil, err
	}
	dialer := goldap.DialWithDialer(&net.Dialer{Timeout: timeout})
	var conn *goldap.Conn
	switch {
	case a.plain:
		conn, err = goldap.DialURL("ldap://"+a.addr, dialer)
	case a.tls:
		conn, err = goldap.DialURL("ldaps://"+a.addr, dialer, goldap.DialWithTLSConfig(tlsConfig))
	default:
		conn, err = goldap.DialURL("ldap://"+a.addr, dialer)
		if err == nil {
			if err = conn.StartTLS(tlsConfig); err != nil {
				conn.Close()
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("cannot reach LDAP server %s: %w", a.addr, err)
	}
	conn.SetTimeout(timeout)
	return conn, nil
}

func (a *Authenticator) tlsConfig() (*tls.Config, error) {
	cfg := &tls.Config{ServerName: a.host, MinVersion: tls.VersionTLS12, InsecureSkipVerify: a.cfg.InsecureSkipVerify} //nolint:gosec // owner's opt-in, warned at start
	if a.cfg.CAFile == "" {
		return cfg, nil // system trust incl. EXTRA_CA_DIR
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	pem, err := os.ReadFile(a.cfg.CAFile)
	if err != nil || !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("LDAP_CA_FILE: cannot read a PEM certificate from %s", a.cfg.CAFile)
	}
	cfg.RootCAs = pool
	return cfg, nil
}

// fillFilter puts the escaped value in place of every %s, so a filter may use it more than once, e.g.
// (|(sAMAccountName=%s)(userPrincipalName=%s)).
func fillFilter(pattern, value string) string {
	return strings.ReplaceAll(pattern, "%s", goldap.EscapeFilter(value))
}

// cnsOf turns group DNs (memberOf) into their CN values.
func cnsOf(dns []string) []string {
	var names []string
	for _, dn := range dns {
		parsed, err := goldap.ParseDN(dn)
		if err != nil || len(parsed.RDNs) == 0 {
			continue
		}
		for _, attr := range parsed.RDNs[0].Attributes {
			if strings.EqualFold(attr.Type, "cn") {
				names = append(names, attr.Value)
			}
		}
	}
	return names
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
