// Package httpapi is the REST API (/api/v1) and serves the web UI. Handlers
// are thin: decode the request, call a service, encode the answer.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgconn"

	"kubebound/internal/app"
	"kubebound/internal/auth/ldap"
	"kubebound/internal/auth/local"
	"kubebound/internal/auth/login"
	"kubebound/internal/auth/session"
	"kubebound/internal/authz"
	"kubebound/internal/catalog"
	"kubebound/internal/cluster"
	"kubebound/internal/crypto"
	"kubebound/internal/files"
	"kubebound/internal/helmengine"
	"kubebound/internal/jobs"
	"kubebound/internal/store"
)

// csrfHeader must be sent with every state-changing API request. Browsers
// cannot add custom headers to cross-site form posts, and cross-origin fetch
// with it needs a CORS preflight that this server never allows.
const csrfHeader = "X-KubeBound-Request"

// Options configures the server.
type Options struct {
	Store    *store.Store
	Sessions *session.Manager
	Local    *local.Authenticator
	// Login holds the current OIDC/LDAP methods (swapped when Settings → Login is saved); LoginEnv is what the
	// environment sets (those fields win and are read-only in the UI).
	Login       *login.Holder
	LoginEnv    login.Env
	AdminGroups []string
	// TrustedProxies: X-Forwarded-For is only believed from these addresses.
	TrustedProxies []*net.IPNet
	// LoginLimitPerUser / LoginLimitPerIP: failed logins allowed in 15 minutes (0 = no limit).
	LoginLimitPerUser int
	LoginLimitPerIP   int
	Clusters          *cluster.Registry
	Keys              *crypto.KeyRing
	ExtraLabels       map[string]string
	Version           string
	FilesImage        string // storage explorer helper image
	BaseURL           string
	// JobsContext starts the background cleanup loop when set (nil in tests).
	JobsContext context.Context
	ProductName string
	Backup      bool  // BACKUP_ENABLED: admins may download/restore backups
	WebFiles    fs.FS // built web UI (index.html + assets)
	Logger      *slog.Logger
}

// Server holds the dependencies of all handlers.
type Server struct {
	opts    Options
	catalog *catalog.Service
	apps    *app.Service
	files   *files.Service
	cleanup *jobs.Cleanup
	helm    *helmengine.Renderer
	log     *slog.Logger
	router  chi.Router // for the generated API reference
}

// New builds the HTTP handler.
func New(opts Options) http.Handler {
	s := &Server{opts: opts, log: opts.Logger}
	helm := helmengine.New(filepath.Join(os.TempDir(), "kubebound-helm"), opts.Store)
	s.helm = helm
	s.catalog = catalog.New(opts.Store, helm, s.audit)
	s.apps = app.New(opts.Store, s.catalog, opts.Clusters, opts.Keys, opts.ExtraLabels, helm, s.audit)
	s.apps.SubjectOf = s.subjectOf
	s.apps.AllSubjects = s.allSubjects
	s.files = files.New(opts.Store, opts.Clusters, s.apps, opts.FilesImage, s.audit)
	s.cleanup = &jobs.Cleanup{Store: opts.Store, Apps: s.apps, Audit: s.systemAudit, Log: opts.Logger, SessionIdle: session.IdleTimeout}
	s.cleanup.GitSync = s.gitSyncDue
	if opts.JobsContext != nil {
		go s.cleanup.Loop(opts.JobsContext)
		if opts.Clusters != nil {
			go s.files.RunSweeper(opts.JobsContext, opts.Logger)
		}
		if s.apps.Health != nil {
			go s.apps.Health.Run(opts.JobsContext)
		}
	}

	s.router = s.routes()
	return s.router
}

// routes builds the HTTP routes (also used by the API documentation test).
func (s *Server) routes() chi.Router {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, s.clientAddress, s.requestLog, middleware.Recoverer, s.securityHeaders)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	r.Get("/readyz", s.ready)

	r.Route("/api/v1", func(api chi.Router) {
		api.Use(s.csrf, s.loadSubject)

		// Public: needed before login.
		api.Get("/config", s.publicConfig)
		api.Post("/auth/login", s.login)
		api.Get("/auth/oidc/start", s.oidcStart)
		api.Get("/auth/oidc/callback", s.oidcCallback)

		api.Group(func(p chi.Router) {
			p.Use(requireLogin)
			p.Post("/auth/logout", s.logout)
			p.Get("/auth/me", s.me)
			p.Get("/version", s.getVersion)
			p.Post("/assistant/chat", s.assistantChat)
			p.Get("/admin/assistant", s.getAssistantSettings)
			p.Put("/admin/assistant", s.saveAssistantSettings)
			p.Post("/admin/assistant/test", s.testAssistant)
			p.Get("/me/api-keys", s.listMyAPIKeys)
			p.Post("/me/api-keys", s.createAPIKey)
			p.Delete("/me/api-keys/{id}", s.deleteMyAPIKey)
			p.Get("/admin/api-keys", s.listAllAPIKeys)
			p.Delete("/admin/api-keys/{id}", s.adminDeleteAPIKey)
			p.Get("/admin/backup", s.downloadBackup)
			p.Post("/admin/backup/restore", s.restoreBackup)
			p.Get("/api-docs/openapi.json", s.openAPI)
			p.Get("/docs", s.guideIndex)
			p.Get("/docs/pages/{slug}", s.guidePage)
			p.Get("/docs/images/{name}", s.guideImage)
			p.Get("/me/quota", s.myQuota)

			p.Get("/catalog", s.listCatalog)
			p.Get("/catalog/{id}", s.getCatalogItem)
			p.Post("/catalog/{id}/check", s.checkCatalogItem)
			p.Get("/catalog/{id}/clusters", s.catalogClusters)
			p.Post("/catalog/{id}/deploy", s.deployCatalogItem)

			p.Get("/apps", s.listApps)
			p.Get("/apps/{id}", s.getApp)
			p.Post("/apps/{id}/reveal", s.revealApp)
			p.Get("/apps/{id}/events", s.appEvents)
			p.Get("/apps/{id}/logs", s.appLogs)
			p.Get("/volumes", s.listAllVolumes)
			p.Get("/apps/{id}/volumes", s.listAppVolumes)
			p.Get("/apps/{id}/volumes/{volume}/files", s.listFiles)
			p.Get("/apps/{id}/volumes/{volume}/download", s.downloadFiles)
			p.Put("/apps/{id}/volumes/{volume}/files", s.uploadFile)
			p.Post("/apps/{id}/volumes/{volume}/folders", s.makeFolder)
			p.Delete("/apps/{id}/volumes/{volume}/files", s.deleteFiles)
			p.Post("/apps/{id}/upgrade", s.upgradeApp)
			p.Post("/apps/{id}/delete", s.deleteApp)
			p.Put("/apps/{id}/grants", s.shareApp)
			p.Post("/apps/{id}/disable", s.disableApp)
			p.Post("/apps/{id}/approve", s.approveApp)
			p.Post("/apps/{id}/transfer", s.transferApp)
			p.Post("/apps/{id}/reject", s.rejectApp)
			p.Get("/approvals", s.approvals)
			p.Post("/apps/{id}/enable", s.enableApp)
			p.Post("/apps/{id}/extend", s.extendApp)
			p.Post("/apps/{id}/pin", s.pinApp)

			p.Get("/templates", s.listTemplates)
			p.Post("/templates", s.createTemplate)
			p.Post("/templates/check", s.checkTemplate)
			p.Get("/templates/{id}", s.getTemplate)
			p.Put("/templates/{id}", s.saveTemplate)
			p.Post("/templates/{id}/publish", s.publishTemplate)
			p.Post("/templates/{id}/clone", s.cloneTemplate)
			p.Delete("/templates/{id}", s.deleteTemplate)
			p.Put("/templates/{id}/grants", s.setTemplateGrants)
			p.Get("/directory", s.directory)
			p.Get("/helm-charts", s.listHelmCharts)
			p.Post("/helm-charts", s.uploadHelmChart)
			p.Delete("/helm-charts/{id}", s.deleteHelmChart)

			p.Get("/catalog-items", s.listSKUs)
			p.Post("/catalog-items", s.createSKU)
			p.Get("/catalog-items/{id}", s.getSKU)
			p.Put("/catalog-items/{id}", s.saveSKU)
			p.Post("/catalog-items/{id}/publish", s.publishSKU)
			p.Post("/catalog-items/{id}/unpublish", s.unpublishSKU)
			p.Post("/catalog-items/{id}/clone", s.cloneSKU)
			p.Delete("/catalog-items/{id}", s.deleteSKU)
			p.Post("/catalog-items/{id}/preview", s.previewSKU)
			p.Put("/catalog-items/{id}/grants", s.setSKUGrants)

			p.Get("/admin/examples", s.listExamples)
			p.Post("/admin/examples/{name}/clone", s.cloneExample)
			p.Get("/admin/overview", s.adminOverview)
			p.Get("/admin/clusters", s.listClusters)
			p.Post("/admin/clusters", s.saveCluster)
			p.Post("/admin/clusters/test", s.testCluster)
			p.Delete("/admin/clusters/{name}", s.deleteCluster)
			p.Get("/admin/users", s.listUsers)
			p.Post("/admin/users", s.createUser)
			p.Post("/admin/users/{id}/disable", s.setUserDisabled)
			p.Post("/admin/users/{id}/password", s.resetPassword)
			p.Post("/admin/users/{id}/merge", s.mergeUser)
			p.Delete("/admin/users/{id}", s.deleteUser)
			p.Get("/admin/login", s.getLoginSettings)
			p.Put("/admin/login", s.saveLoginSettings)
			p.Post("/admin/login/test", s.testLogin)
			p.Get("/admin/roles", s.listRoles)
			p.Post("/admin/roles", s.addRole)
			p.Post("/admin/roles/remove", s.removeRole)
			p.Get("/admin/groups", s.listGroups)
			p.Post("/admin/groups", s.createGroup)
			p.Put("/admin/groups/{name}/members", s.setGroupMembers)
			p.Get("/admin/groups/{name}/usage", s.groupUsage)
			p.Delete("/admin/groups/{name}", s.deleteGroup)
			p.Get("/admin/quotas", s.listQuotas)
			p.Put("/admin/quotas", s.saveQuota)
			p.Post("/admin/quotas/remove", s.removeQuota)
			p.Get("/admin/lifecycle/policies", s.listPolicies)
			p.Put("/admin/lifecycle/policies", s.savePolicy)
			p.Delete("/admin/lifecycle/policies/{id}", s.deletePolicy)
			p.Post("/admin/lifecycle/preview", s.previewPolicy)
			p.Get("/admin/charsets", s.getCharsets)
			p.Get("/admin/charsets/builtin", s.builtinCharsets)
			p.Put("/admin/charsets", s.setCharsets)
			p.Get("/admin/audit", s.listAudit)
			p.Get("/admin/audit/facets", s.auditFacets)
			p.Get("/admin/settings", s.getSettings)
			p.Put("/admin/settings", s.saveSettings)
			p.Get("/admin/app-urls", s.getAppURLs)
			p.Get("/admin/gitops", s.getGitops)
			p.Put("/admin/gitops", s.saveGitops)
			p.Post("/admin/gitops/sync", s.syncGitopsNow)
			p.Put("/admin/app-urls", s.saveAppURLs)
			p.Post("/admin/settings/cleanup", s.runCleanup)
			p.Get("/admin/maintenance", s.getMaintenance)
			p.Post("/admin/maintenance/run", s.runMaintenance)
		})
	})

	r.NotFound(spaHandler(s.opts.WebFiles).ServeHTTP)
	return r
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.opts.Store.Ping(ctx); err != nil {
		http.Error(w, "database not reachable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// ---- middleware ----

// clientAddress puts the browser's address into the request context for every route: the source IP, or behind a
// load balancer (USE_FORWARDED_HEADERS=true) the address from X-Forwarded-For / X-Real-IP.
func (s *Server) clientAddress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ipKey{}, clientIP(r, s.opts.TrustedProxies))))
	})
}

func (s *Server) requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		// Only method, path and status: query strings may carry OIDC codes.
		ip, _ := r.Context().Value(ipKey{}).(string)
		s.log.Info("http", "method", r.Method, "path", r.URL.Path, "status", ww.Status(),
			"ms", time.Since(start).Milliseconds(), "ip", ip, "request_id", middleware.GetReqID(r.Context()))
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	https := strings.HasPrefix(s.opts.BaseURL, "https://")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// Inline styles are needed by the UI libraries (Mantine, CodeMirror); scripts are self-only.
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if https {
			// Browsers remember to use https only (1 year). Off for plain-http local testing.
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		safe := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
		// API-key requests carry their credential in a header a browser never adds by
		// itself, so cross-site forgery is not possible; the session cookie is ignored for them.
		if !safe && r.Header.Get(csrfHeader) != "1" && !hasBearer(r) {
			writeError(w, http.StatusForbidden, "missing "+csrfHeader+" header")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// loadSubject puts the logged-in user (if any) into the request context.
func (s *Server) loadSubject(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if _, ok := ctx.Value(ipKey{}).(string); !ok { // routes() sets it for every request; kept for direct use
			ctx = context.WithValue(ctx, ipKey{}, clientIP(r, s.opts.TrustedProxies))
		}
		if hasBearer(r) {
			s.loadAPIKeySubject(w, r.WithContext(ctx), next)
			return
		}
		userID, err := s.opts.Sessions.UserID(r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if userID != "" {
			user, err := s.opts.Store.UserByID(ctx, userID)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				s.fail(w, r, err)
				return
			}
			if err == nil {
				subject, err := s.subjectFor(ctx, user)
				if err != nil {
					s.fail(w, r, err)
					return
				}
				ctx = catalog.WithSubject(ctx, subject)
				ctx = context.WithValue(ctx, userKey{}, user)
			}
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// subjectFor builds the permission subject: roles come from the user's own
// role bindings, their groups' bindings (local, LDAP or OIDC groups),
// ADMIN_GROUPS and the bootstrap admin flag.
func (s *Server) subjectFor(ctx context.Context, u store.User) (authz.Subject, error) {
	roles, err := s.opts.Store.RolesFor(ctx, u.ID, u.Groups)
	if err != nil {
		return authz.Subject{}, err
	}
	return s.subjectFrom(u, roles), nil
}

// subjectsFor builds the subjects of many users with one role query (Users page, quota overview), with the
// same rules as subjectFor.
func (s *Server) subjectsFor(ctx context.Context, users []store.User) (map[string]authz.Subject, error) {
	bindings, err := s.opts.Store.ListRoleBindings(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]authz.Subject, len(users))
	for _, u := range users {
		roles := []string{}
		for _, b := range bindings {
			if (b.SubjectKind == "user" && b.SubjectID == u.ID) || (b.SubjectKind == "group" && slices.Contains(u.Groups, b.SubjectID)) {
				if !slices.Contains(roles, b.Role) {
					roles = append(roles, b.Role)
				}
			}
		}
		out[u.ID] = s.subjectFrom(u, roles)
	}
	return out, nil
}

// allSubjects: every user's subject (the app service's quota overview).
func (s *Server) allSubjects(ctx context.Context) (map[string]authz.Subject, error) {
	users, err := s.opts.Store.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	return s.subjectsFor(ctx, users)
}

// subjectFrom turns a user and their roles into a subject.
func (s *Server) subjectFrom(u store.User, roles []string) authz.Subject {
	subject := authz.Subject{UserID: u.ID, Name: u.Username, Groups: u.Groups, Admin: u.IsAdmin}
	for _, g := range u.Groups {
		if slices.Contains(s.opts.AdminGroups, g) {
			subject.Admin = true
		}
	}
	for _, role := range roles {
		switch role {
		case store.RoleAdmin:
			subject.Admin = true
		case store.RoleTemplateCreator:
			subject.TemplateCreator = true
		case store.RoleSKUCreator:
			subject.SKUCreator = true
		case store.RoleAPIUser:
			subject.APIUser = true
		}
	}
	return subject
}

func requireLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if catalog.SubjectFrom(r.Context()).UserID == "" {
			writeError(w, http.StatusUnauthorized, "please log in")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type ipKey struct{}
type userKey struct{}

// clientIP is the address of the browser. Normally the TCP peer; when the
// peer is a trusted proxy (ingress/gateway, TRUSTED_PROXIES), the
// right-most X-Forwarded-For entry that is not a trusted proxy (or X-Real-IP
// when there is no X-Forwarded-For). Untrusted
// peers cannot fake their address with the header.
func clientIP(r *http.Request, trusted []*net.IPNet) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if !inNetworks(host, trusted) {
		return host
	}
	forwarded := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
	if strings.TrimSpace(forwarded) == "" {
		// Some proxies (e.g. nginx setups) send only X-Real-IP.
		if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); net.ParseIP(realIP) != nil {
			return realIP
		}
		return host
	}
	hops := strings.Split(forwarded, ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop := strings.TrimSpace(hops[i])
		if net.ParseIP(hop) == nil {
			break // malformed: stop and use the last trusted hop
		}
		host = hop
		if !inNetworks(hop, trusted) {
			break
		}
	}
	return host
}

func inNetworks(ip string, networks []*net.IPNet) bool {
	parsed := net.ParseIP(ip)
	for _, n := range networks {
		if parsed != nil && n.Contains(parsed) {
			return true
		}
	}
	return false
}

// audit writes an audit event for the current request's user.
func (s *Server) audit(ctx context.Context, action, object, result, detail string) {
	actor := catalog.SubjectFrom(ctx).Name
	if actor == "" {
		actor = "anonymous"
	}
	if key, ok := ctx.Value(apiKeyKey{}).(store.APIKey); ok {
		actor += " (API key " + key.Prefix + "…)"
	}
	ip, _ := ctx.Value(ipKey{}).(string)
	// The entry must be written even when the client has already gone away.
	err := s.opts.Store.AddAudit(context.WithoutCancel(ctx), store.AuditEvent{Actor: actor, IP: ip, Action: action, Object: object, Result: result, Detail: detail})
	if err != nil {
		s.log.Error("audit write failed", "action", action, "error", err)
	}
}

// ---- helpers ----

func readJSON(r *http.Request, into any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		return &catalog.ValidationError{Message: "invalid JSON: " + err.Error()}
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"message": message})
}

// fail maps service errors to HTTP answers. Unknown errors are logged and
// hidden from the client.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	// An id that is not a UUID cannot exist: PostgreSQL rejects it ("invalid
	// input syntax", SQLSTATE 22P02). Answer 404 instead of an internal error.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
		err = store.ErrNotFound
	}
	var validation *catalog.ValidationError
	switch {
	case errors.As(err, &validation):
		writeJSON(w, http.StatusBadRequest, validation)
	case errors.Is(err, catalog.ErrForbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, cluster.ErrUnknownCluster):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrNoEmail):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, local.ErrInvalidLogin), errors.Is(err, ldap.ErrInvalidLogin), errors.Is(err, local.ErrLocked):
		// Same answer for wrong password, unknown user and locked account, so the
		// answer does not reveal which usernames exist (the audit log has the reason).
		writeError(w, http.StatusUnauthorized, "Invalid username or password. After 5 failed attempts an account is locked for 15 minutes.")
	case errors.Is(err, context.Canceled) && r.Context().Err() != nil:
		// The client left (closed the page) before the answer was ready: nothing failed on our side.
		s.log.Info("request cancelled by the client", "path", r.URL.Path, "request_id", middleware.GetReqID(r.Context()))
	default:
		ip, _ := r.Context().Value(ipKey{}).(string)
		s.log.Error("request failed", "path", r.URL.Path, "ip", ip, "error", err, "request_id", middleware.GetReqID(r.Context()))
		writeError(w, http.StatusInternalServerError, "internal error (see server log, request id "+middleware.GetReqID(r.Context())+")")
	}
}
