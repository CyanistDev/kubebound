package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"kubebound/internal/authz"
	"kubebound/internal/catalog"
	"kubebound/internal/settings"
	"kubebound/internal/store"
)

// systemAudit writes audit events for background work as user "system".
func (s *Server) systemAudit(ctx context.Context, action, object, result, detail string) {
	s.audit(catalog.WithSubject(ctx, authz.Subject{Name: "system"}), action, object, result, detail)
}

// getSettings returns the general settings and read-only facts about this installation.
func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	general, err := settings.Load(r.Context(), s.opts.Store)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	clusters, err := s.opts.Clusters.Names(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	schema, err := s.opts.Store.SchemaInfo(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": general,
		"defaults": settings.Defaults,
		"about": map[string]any{
			"version":     s.opts.Version,
			"baseUrl":     s.opts.BaseURL,
			"database":    s.opts.Store.Kind(),
			"schema":      schema,
			"oidc":        s.loginMethods().OIDC != nil,
			"ldap":        s.loginMethods().LDAP != nil,
			"adminGroups": orEmpty(s.opts.AdminGroups),
			"extraLabels": s.opts.ExtraLabels,
			"clusters":    clusters,
		},
	})
}

// orEmpty returns [] instead of nil so the JSON answer is a list, never null.
func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	// Start from the current values: fields a client does not send keep them
	// (e.g. a script written before a setting existed does not reset it to 0).
	in, err := settings.Load(r.Context(), s.opts.Store)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := settings.Save(r.Context(), s.opts.Store, in); err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: err.Error()})
		return
	}
	s.audit(r.Context(), "settings.update", "settings/general", "ok",
		"audit "+strconv.Itoa(in.AuditRetentionDays)+"d, volumes "+strconv.Itoa(in.RetainedVolumeDays)+"d, max apps "+strconv.Itoa(in.MaxAppsPerUser)+", optimize every "+strconv.Itoa(in.DBMaintenanceHours)+"h")
	writeJSON(w, http.StatusOK, in)
}

// runCleanup runs the cleanup job now and returns what it removed.
func (s *Server) runCleanup(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	s.audit(r.Context(), "cleanup.run", "", "ok", "started by hand")
	res, err := s.cleanup.Run(r.Context())
	s.respond(w, r, res, err)
}

// listAudit returns audit events matching the query filters (admins only).
// Query: actor, action (exact or prefix ending in "."), object, result, q, from, to (YYYY-MM-DD), before (id), limit.
func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	q := r.URL.Query()
	f := store.AuditFilter{Actor: q.Get("actor"), Action: q.Get("action"), Object: q.Get("object"), Result: q.Get("result"), Text: q.Get("q")}
	var err error
	if f.Limit, err = strconv.Atoi(q.Get("limit")); err != nil || f.Limit < 1 || f.Limit > 1000 {
		f.Limit = 200
	}
	if v := q.Get("before"); v != "" {
		f.BeforeID, _ = strconv.ParseInt(v, 10, 64)
	}
	if v := q.Get("from"); v != "" {
		if f.From, err = time.Parse("2006-01-02", v); err != nil {
			s.fail(w, r, &catalog.ValidationError{Message: "from: use YYYY-MM-DD"})
			return
		}
	}
	if v := q.Get("to"); v != "" {
		if f.To, err = time.Parse("2006-01-02", v); err != nil {
			s.fail(w, r, &catalog.ValidationError{Message: "to: use YYYY-MM-DD"})
			return
		}
		f.To = f.To.AddDate(0, 0, 1) // inclusive: up to the end of that day
	}
	events, err := s.opts.Store.ListAudit(r.Context(), f)
	s.respond(w, r, events, err)
}

func (s *Server) auditFacets(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	actors, actions, err := s.opts.Store.AuditFacets(r.Context())
	s.respond(w, r, map[string]any{"actors": actors, "actions": actions}, err)
}

// getAppURLs returns the app URL settings per cluster (admin).
func (s *Server) getAppURLs(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	m, err := settings.LoadAppURLs(r.Context(), s.opts.Store)
	s.respond(w, r, m, err)
}

func (s *Server) saveAppURLs(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var in map[string]settings.AppURL
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := settings.SaveAppURLs(r.Context(), s.opts.Store, in); err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: err.Error()})
		return
	}
	s.audit(r.Context(), "settings.appurls", "settings/app-urls", "ok", "")
	s.respond(w, r, map[string]bool{"ok": true}, nil)
}

// getMaintenance: database type, size and the last optimize result (Settings).
func (s *Server) getMaintenance(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	size, err := s.opts.Store.DatabaseSize(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	status, err := s.opts.Store.LoadMaintenanceStatus(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var last any
	if !status.LastRun.IsZero() {
		last = status
	}
	writeJSON(w, http.StatusOK, map[string]any{"database": s.opts.Store.Kind(), "sizeBytes": size, "last": last})
}

// runMaintenance removes leftover rows and optimizes the database now.
func (s *Server) runMaintenance(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	status, ran, err := s.cleanup.OptimizeNow(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !ran {
		writeError(w, http.StatusConflict, "the cleanup job is running right now; try again in a minute")
		return
	}
	writeJSON(w, http.StatusOK, status)
}
