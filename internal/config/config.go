// Package config loads KubeBound settings from environment variables
//. Every secret setting can instead be read from a file by
// setting <NAME>_FILE, which is how Kubernetes Secrets are usually mounted.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// LocalLogin controls who may use username/password accounts stored in KubeBound.
type LocalLogin string

const (
	LocalLoginEnabled   LocalLogin = "enabled"
	LocalLoginAdminOnly LocalLogin = "admin-only" // break-glass: admins only
)

// Config is the validated configuration.
type Config struct {
	// DBType: "bundled" (default, SQLite file at DBPath, one replica) or
	// "postgresql" (external database at DatabaseURL, any number of replicas).
	DBType      string
	DBPath      string
	DatabaseURL string
	// Backup: full admins may download and restore backups (default on).
	Backup         bool
	EncryptionKeys string
	BaseURL        string
	Listen         string
	LogLevel       string
	LogFormat      string

	LocalLogin             LocalLogin
	BootstrapAdminUser     string
	BootstrapAdminPassword string
	AdminGroups            []string
	// TrustedProxies are CIDRs of reverse proxies / gateways whose X-Forwarded-For
	// header is believed (client address for login limits and the audit log).
	TrustedProxies []string
	// ForwardedHeaders: use X-Forwarded-For / X-Real-IP for the client address (default off = source IP).
	ForwardedHeaders bool
	// Failed-login limits within 15 minutes: per username+address and per address (0 = off).
	LoginLimitPerUser int
	LoginLimitPerIP   int

	OIDC OIDC
	LDAP LDAP

	InCluster         bool
	LocalKubeconfig   string
	LocalServer       string
	LocalToken        string
	CustomCADirectory string

	// PodSecurity puts Pod Security Admission labels on namespaces KubeBound creates.
	PodSecurity bool

	// FilesImage is the storage explorer's helper image; empty = KubeBound's own image (kubebound/kubebound:<version>).
	// Air-gapped: point it at the internal registry.
	FilesImage string

	// ExtraLabels are added to every object and namespace KubeBound creates.
	ExtraLabels map[string]string

	// LoginEnvSet holds the LoginVariables that are set (non-empty).
	LoginEnvSet map[string]bool
}

// LoginVariables are the environment variables of the login methods. Each one, when set, wins over the value
// stored under System → Settings → Login (see internal/auth/login). Secrets count with their _FILE form too.
var LoginVariables = []string{
	"OIDC_ISSUER", "OIDC_CLIENT_ID", "OIDC_CLIENT_SECRET", "OIDC_CLIENT_SECRET_FILE",
	"OIDC_SCOPES", "OIDC_USERNAME_CLAIM", "OIDC_GROUPS_CLAIM", "OIDC_REQUIRE_VERIFIED_EMAIL",
	"OIDC_PROVIDER_LOGOUT",
	"LDAP_URL", "LDAP_BIND_DN", "LDAP_BIND_PASSWORD", "LDAP_BIND_PASSWORD_FILE",
	"LDAP_USER_BASE", "LDAP_USER_FILTER", "LDAP_GROUP_BASE", "LDAP_GROUP_FILTER",
	"LDAP_CA_FILE", "LDAP_INSECURE_SKIP_VERIFY",
}

// OIDC is enabled when Issuer is set.
type OIDC struct {
	Issuer               string
	ClientID             string
	ClientSecret         string
	Scopes               []string
	GroupsClaim          string
	UsernameClaim        string
	RequireVerifiedEmail bool
	// ProviderLogout also ends the session at the provider on logout (RP-initiated logout; default on).
	ProviderLogout bool
}

// LDAP is enabled when URL is set.
type LDAP struct {
	URL          string
	BindDN       string
	BindPassword string
	UserBase     string
	UserFilter   string
	GroupBase    string
	GroupFilter  string
	CAFile       string
	// InsecureSkipVerify: LDAP_INSECURE_SKIP_VERIFY=true accepts any certificate (warned at start).
	InsecureSkipVerify bool
}

// Source reads raw settings. FromEnvironment is the real one; tests pass a map.
type Source struct {
	Getenv   func(string) string
	ReadFile func(string) ([]byte, error)
}

// MapSource is a Source backed by maps (tests and tools).
func MapSource(env, files map[string]string) Source {
	return Source{
		Getenv: func(name string) string { return env[name] },
		ReadFile: func(path string) ([]byte, error) {
			if content, ok := files[path]; ok {
				return []byte(content), nil
			}
			return nil, errors.New("not found")
		},
	}
}

// Env reads one variable from the process environment, for the few settings read outside Load.
func Env(name string) string {
	return os.Getenv(name)
}

// EnvSecret reads a secret like Load does: NAME, or the file named by NAME_FILE.
func EnvSecret(name string) (string, error) {
	value, path := Env(name), Env(name+"_FILE")
	if value != "" && path != "" {
		return "", fmt.Errorf("set %s or %s_FILE, not both", name, name)
	}
	if path == "" {
		return value, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("%s_FILE: %w", name, err)
	}
	return strings.TrimSpace(string(data)), nil
}

// FromEnvironment reads the process environment and the file system.
func FromEnvironment() Source {
	return Source{Getenv: os.Getenv, ReadFile: os.ReadFile}
}

// Load reads and validates the configuration. All problems are reported together.
func Load(src Source) (Config, error) {
	r := reader{src: src}

	cfg := Config{
		DBType:         strings.ToLower(r.plain("DB_TYPE", "bundled")),
		DBPath:         r.plain("DB_PATH", "/data/kubebound.db"),
		DatabaseURL:    r.secret("DATABASE_URL"),
		Backup:         r.plain("BACKUP_ENABLED", "true") != "false",
		EncryptionKeys: r.secret("ENCRYPTION_KEYS"),
		BaseURL:        r.plain("BASE_URL", ""),
		Listen:         r.plain("LISTEN_ADDRESS", ":8080"),
		LogLevel:       r.plain("LOG_LEVEL", "info"),
		LogFormat:      r.plain("LOG_FORMAT", "json"),

		LocalLogin:             LocalLogin(r.plain("LOCAL_LOGIN", string(LocalLoginEnabled))),
		BootstrapAdminUser:     r.plain("BOOTSTRAP_ADMIN_USER", "admin"),
		BootstrapAdminPassword: r.secret("BOOTSTRAP_ADMIN_PASSWORD"),
		AdminGroups:            r.list("ADMIN_GROUPS", nil),
		TrustedProxies:         r.list("TRUSTED_PROXIES", nil),
		ForwardedHeaders:       r.plain("USE_FORWARDED_HEADERS", "false") == "true",
		LoginLimitPerUser:      r.number("LOGIN_LIMIT_PER_USER", 5),
		LoginLimitPerIP:        r.number("LOGIN_LIMIT_PER_IP", 20),

		OIDC: OIDC{
			Issuer:        r.plain("OIDC_ISSUER", ""),
			ClientID:      r.plain("OIDC_CLIENT_ID", ""),
			ClientSecret:  r.secret("OIDC_CLIENT_SECRET"),
			Scopes:        r.list("OIDC_SCOPES", []string{"openid", "profile", "email"}),
			GroupsClaim:   r.plain("OIDC_GROUPS_CLAIM", "groups"),
			UsernameClaim: r.plain("OIDC_USERNAME_CLAIM", "preferred_username"),
			// Default: only e-mails the provider verified (they identify the account). "false" turns the check off.
			RequireVerifiedEmail: r.plain("OIDC_REQUIRE_VERIFIED_EMAIL", "true") != "false",
			// Default: logging out of KubeBound also logs out at the provider. "false" keeps the provider session.
			ProviderLogout: r.plain("OIDC_PROVIDER_LOGOUT", "true") != "false",
		},
		LDAP: LDAP{
			URL:                r.plain("LDAP_URL", ""),
			BindDN:             r.plain("LDAP_BIND_DN", ""),
			BindPassword:       r.secret("LDAP_BIND_PASSWORD"),
			UserBase:           r.plain("LDAP_USER_BASE", ""),
			UserFilter:         r.plain("LDAP_USER_FILTER", "(sAMAccountName=%s)"),
			GroupBase:          r.plain("LDAP_GROUP_BASE", ""),
			GroupFilter:        r.plain("LDAP_GROUP_FILTER", ""),
			CAFile:             r.plain("LDAP_CA_FILE", ""),
			InsecureSkipVerify: r.plain("LDAP_INSECURE_SKIP_VERIFY", "false") == "true",
		},

		InCluster:         r.plain("IN_CLUSTER", "true") != "false",
		LocalKubeconfig:   r.plain("LOCAL_CLUSTER_KUBECONFIG", ""),
		LocalServer:       r.plain("LOCAL_CLUSTER_SERVER", ""),
		LocalToken:        r.secret("LOCAL_CLUSTER_TOKEN"),
		CustomCADirectory: r.plain("EXTRA_CA_DIR", "/etc/kubebound/ca"),
		ExtraLabels:       r.labels("EXTRA_LABELS"),
		// Default: Pod Security labels on every namespace KubeBound creates. "false" = no labels
		// (pods may run as root/privileged/hostPath; needed where KubeBound may not set them).
		PodSecurity: r.plain("POD_SECURITY", "true") != "false",
		FilesImage:  r.plain("FILES_IMAGE", ""),
	}

	cfg.LoginEnvSet = map[string]bool{}
	for _, name := range LoginVariables {
		if strings.TrimSpace(src.Getenv(name)) != "" {
			cfg.LoginEnvSet[name] = true
		}
	}
	r.errs = append(r.errs, cfg.validate()...)
	if len(r.errs) > 0 {
		return Config{}, errors.Join(r.errs...)
	}
	return cfg, nil
}

// validate never puts secret values into error messages.
func (c Config) validate() []error {
	var errs []error
	require := func(value, name string) {
		if value == "" {
			errs = append(errs, fmt.Errorf("%s is required", name))
		}
	}
	switch c.DBType {
	case "bundled":
	case "postgresql":
		require(c.DatabaseURL, "DATABASE_URL")
	default:
		errs = append(errs, errors.New("DB_TYPE must be bundled or postgresql"))
	}
	require(c.EncryptionKeys, "ENCRYPTION_KEYS")
	require(c.BaseURL, "BASE_URL")

	if c.BaseURL != "" {
		if u, err := url.Parse(c.BaseURL); err != nil || u.Scheme == "" || u.Host == "" {
			errs = append(errs, errors.New("BASE_URL must be a full URL like https://kubebound.example.com"))
		}
	}
	if c.LocalLogin != LocalLoginEnabled && c.LocalLogin != LocalLoginAdminOnly {
		errs = append(errs, errors.New("LOCAL_LOGIN must be enabled or admin-only"))
	}
	// Missing OIDC/LDAP values are checked after merging with Settings → Login (internal/auth/login).
	if c.LDAP.URL != "" {
		if !strings.HasPrefix(c.LDAP.URL, "ldaps://") && !strings.HasPrefix(c.LDAP.URL, "ldap+starttls://") && !strings.HasPrefix(c.LDAP.URL, "ldap://") {
			errs = append(errs, errors.New("LDAP_URL must use ldap://, ldaps:// or ldap+starttls://"))
		}
	}
	if (c.LocalServer == "") != (c.LocalToken == "") {
		errs = append(errs, errors.New("LOCAL_CLUSTER_SERVER and LOCAL_CLUSTER_TOKEN must be set together"))
	}
	return errs
}

// reader collects errors while reading so Load can report them all at once.
type reader struct {
	src  Source
	errs []error
}

func (r *reader) plain(name, fallback string) string {
	if value := strings.TrimSpace(r.src.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

// secret reads NAME, or the file named by NAME_FILE. Setting both is an error.
func (r *reader) secret(name string) string {
	value := r.src.Getenv(name)
	path := r.src.Getenv(name + "_FILE")
	if value != "" && path != "" {
		r.errs = append(r.errs, fmt.Errorf("set %s or %s_FILE, not both", name, name))
		return ""
	}
	if path == "" {
		return value
	}
	content, err := r.src.ReadFile(path)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s_FILE: cannot read %s", name, path))
		return ""
	}
	return strings.TrimRight(string(content), "\r\n")
}

// labels reads "key=value,key2=value2".
func (r *reader) labels(name string) map[string]string {
	labels := map[string]string{}
	for _, item := range r.list(name, nil) {
		key, value, ok := strings.Cut(item, "=")
		if !ok || key == "" {
			r.errs = append(r.errs, fmt.Errorf("%s: %q must look like key=value", name, item))
			continue
		}
		labels[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return labels
}

func (r *reader) list(name string, fallback []string) []string {
	raw := r.plain(name, "")
	if raw == "" {
		return fallback
	}
	var items []string
	for _, item := range strings.Split(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

// number reads a whole number >= 0; anything else falls back to the default
// and is reported by Load.
func (r *reader) number(name string, fallback int) int {
	v := r.plain(name, "")
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		r.errs = append(r.errs, fmt.Errorf("%s must be a whole number >= 0", name))
		return fallback
	}
	return n
}
