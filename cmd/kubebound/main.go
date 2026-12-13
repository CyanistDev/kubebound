// Command kubebound runs the KubeBound server. This file only wires the
// parts together; all logic lives in internal/.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"kubebound/internal/auth/local"
	"kubebound/internal/auth/login"
	"kubebound/internal/auth/session"
	"kubebound/internal/catalog"
	"kubebound/internal/cluster"
	"kubebound/internal/config"
	"kubebound/internal/crypto"
	"kubebound/internal/files"
	"kubebound/internal/httpapi"
	"kubebound/internal/store"
	"kubebound/internal/template"
	"kubebound/web"
)

// version is set at build time (-ldflags "-X main.version=...").
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "copy-to-postgres" {
		os.Exit(copyToPostgres())
	}
	if err := run(); err != nil {
		slog.Error("kubebound stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	// 1. Configuration (all problems reported at once).
	cfg, err := config.Load(config.FromEnvironment())
	if err != nil {
		return err
	}
	logger := newLogger(cfg)
	slog.SetDefault(logger)

	// Extra trusted CAs (e.g. an internal CA for OIDC/LDAP/clusters). Go reads
	// SSL_CERT_DIR in addition to the system bundle when it first needs the
	// trust store, so this must happen before any TLS connection.
	if certs, _ := filepath.Glob(filepath.Join(cfg.CustomCADirectory, "*.crt")); len(certs) > 0 {
		if err := os.Setenv("SSL_CERT_DIR", cfg.CustomCADirectory); err != nil {
			return fmt.Errorf("set SSL_CERT_DIR: %w", err)
		}
		logger.Info("trusting extra CA certificates", "dir", cfg.CustomCADirectory, "files", len(certs))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 2. Encryption keys are checked now so a bad key fails at startup, not later.
	keys, err := crypto.ParseKeyRing(cfg.EncryptionKeys)
	if err != nil {
		return err
	}

	// 3. Database + migrations.
	var st *store.Store
	if cfg.DBType == store.PostgreSQL {
		st, err = store.Open(ctx, cfg.DatabaseURL)
	} else {
		st, err = store.OpenSQLite(ctx, cfg.DBPath)
	}
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(ctx, version); err != nil {
		return err
	}
	logger.Info("database ready", "type", st.Kind())

	// 4. First admin.
	created, err := local.EnsureBootstrapAdmin(ctx, st, cfg.BootstrapAdminUser, cfg.BootstrapAdminPassword)
	if err != nil {
		return err
	}
	if created {
		logger.Info("created bootstrap admin", "username", cfg.BootstrapAdminUser)
	}
	added, err := catalog.SeedBuiltins(ctx, st)
	if err != nil {
		return fmt.Errorf("built-in templates: %w", err)
	}
	if len(added) > 0 {
		logger.Info("added built-in templates and catalog items", "names", strings.Join(added, ", "))
	}

	// 5. Login methods: environment variables win per field over System → Settings → Login (database).
	secureCookies := strings.HasPrefix(cfg.BaseURL, "https://")
	loginEnv := login.EnvFrom(cfg)
	stored := login.Defaults()
	if err := st.GetSetting(ctx, login.SettingKey, &stored); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	effective, err := login.Merge(loginEnv, stored, keys)
	if err != nil {
		return err
	}
	methods, err := login.Build(effective, cfg.BaseURL, secureCookies)
	if err != nil {
		return fmt.Errorf("login settings (environment and Settings → Login): %w", err)
	}
	if methods.LDAP != nil {
		for _, warning := range methods.LDAP.Warnings() { // unsafe choices are repeated at every start
			logger.Warn("INSECURE LDAP: " + warning)
		}
	}
	loginHolder := &login.Holder{}
	loginHolder.Set(methods)

	// 6. Clusters ("local" = the cluster KubeBound runs in, if any).
	// Apps may never use KubeBound's own namespace (nor kube-*).
	template.ProtectOwnNamespace()
	template.PodSecurityEnforced = cfg.PodSecurity
	if !cfg.PodSecurity {
		logger.Warn("POD_SECURITY=false: app namespaces get no Pod Security labels (privileged pods allowed)")
	}
	clusters, err := cluster.NewRegistry(st, keys, cluster.LocalConfig{
		Enabled: cfg.InCluster, Kubeconfig: cfg.LocalKubeconfig, Server: cfg.LocalServer, Token: cfg.LocalToken,
	})
	if err != nil {
		return err
	}

	// 7. HTTP server. Client address: the source IP, unless USE_FORWARDED_HEADERS=true;
	// then X-Forwarded-For / X-Real-IP from the trusted proxies (or from anyone if none are listed).
	var trustedProxies []*net.IPNet
	if cfg.ForwardedHeaders && len(cfg.TrustedProxies) == 0 {
		logger.Warn("USE_FORWARDED_HEADERS=true without TRUSTED_PROXIES: forwarded headers are believed from every peer; only safe if KubeBound is reachable through the proxy alone")
		cfg.TrustedProxies = []string{"0.0.0.0/0", "::/0"}
	}
	if !cfg.ForwardedHeaders {
		if len(cfg.TrustedProxies) > 0 {
			logger.Warn("TRUSTED_PROXIES is set but USE_FORWARDED_HEADERS is not true: using the source IP")
		}
		cfg.TrustedProxies = nil
	}
	for _, cidr := range cfg.TrustedProxies {
		_, network, err := net.ParseCIDR(strings.TrimSpace(cidr))
		if err != nil {
			return fmt.Errorf("TRUSTED_PROXIES: %q is not a CIDR (e.g. 10.42.0.0/16)", cidr)
		}
		trustedProxies = append(trustedProxies, network)
	}
	handler := httpapi.New(httpapi.Options{
		Store:             st,
		Sessions:          session.NewManager(st, secureCookies),
		Local:             local.New(st, cfg.LocalLogin == config.LocalLoginAdminOnly),
		Login:             loginHolder,
		LoginEnv:          loginEnv,
		AdminGroups:       cfg.AdminGroups,
		TrustedProxies:    trustedProxies,
		LoginLimitPerUser: cfg.LoginLimitPerUser,
		LoginLimitPerIP:   cfg.LoginLimitPerIP,
		Clusters:          clusters,
		Keys:              keys,
		Backup:            cfg.Backup,
		ExtraLabels:       cfg.ExtraLabels,
		Version:           version,
		FilesImage:        filesImage(ctx, cfg, clusters, logger),
		BaseURL:           cfg.BaseURL,
		JobsContext:       ctx,
		ProductName:       "KubeBound",
		WebFiles:          web.Files(),
		Logger:            logger,
	})
	server := &http.Server{
		Addr:              cfg.Listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("listening", "address", cfg.Listen, "base_url", cfg.BaseURL)
		serverErr <- server.ListenAndServe()
	}()

	// 8. Run until stopped, then shut down gracefully.
	select {
	case err := <-serverErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		logger.Info("shutting down")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

func newLogger(cfg config.Config) *slog.Logger {
	level := slog.LevelInfo
	if cfg.LogLevel == "debug" {
		level = slog.LevelDebug
	}
	opts := &slog.HandlerOptions{Level: level}
	if cfg.LogFormat == "text" {
		return slog.New(slog.NewTextHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, opts))
}

// copyToPostgres moves a bundled install to PostgreSQL (docs/guide/operate/postgresql.md). Run it with the app
// stopped: kubebound copy-to-postgres, with DB_PATH (default /data/kubebound.db) and DATABASE_URL (or
// DATABASE_URL_FILE). It prints table names and counts only, never values or the database address.
func copyToPostgres() int {
	path := config.Env("DB_PATH")
	if path == "" {
		path = "/data/kubebound.db"
	}
	url, err := config.EnvSecret("DATABASE_URL")
	if err != nil || url == "" {
		fmt.Println("Set DATABASE_URL (or DATABASE_URL_FILE) to the new, empty PostgreSQL database.")
		return 2
	}
	fmt.Println("Copying the bundled database to PostgreSQL (the bundled file is only read)…")
	counts, err := store.CopyToPostgres(context.Background(), path, url, version)
	if err != nil {
		var refused *store.CopyRefused
		if errors.As(err, &refused) {
			fmt.Println(refused.Reason)
		} else {
			fmt.Println("The copy stopped; nothing usable was saved in PostgreSQL.")
		}
		return 1
	}
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Printf("  %-20s %d rows\n", name, counts[name])
	}
	fmt.Println("Copied and checked. Start KubeBound with DB_TYPE=postgresql and DATABASE_URL, and check it.")
	fmt.Println("Everyone logs in again. Keep the bundled database file until you are sure (going back: start on it again).")
	return 0
}

// filesImage is the storage explorer's helper image: FILES_IMAGE; else, in a cluster, the image of KubeBound's own
// pod (same registry, nothing to configure); else this build's public name.
func filesImage(ctx context.Context, cfg config.Config, clusters *cluster.Registry, logger *slog.Logger) string {
	if cfg.FilesImage != "" {
		return cfg.FilesImage
	}
	fallback := "kubebound/kubebound:" + version
	if !cfg.InCluster || cfg.LocalKubeconfig != "" || cfg.LocalServer != "" {
		return fallback
	}
	c, err := clusters.Get(ctx, "local")
	if err == nil {
		var image string
		if image, err = files.OwnImage(ctx, c); err == nil {
			return image
		}
	}
	logger.Warn("storage explorer: could not read KubeBound's own image; set FILES_IMAGE", "using", fallback, "error", err)
	return fallback
}
