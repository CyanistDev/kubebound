package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"kubebound/internal/catalog"
	"kubebound/internal/lifecycle"
	"kubebound/internal/store"
)

func (s *Server) disableApp(w http.ResponseWriter, r *http.Request) {
	a, err := s.apps.Disable(r.Context(), chi.URLParam(r, "id"))
	s.respond(w, r, a, err)
}

func (s *Server) enableApp(w http.ResponseWriter, r *http.Request) {
	a, err := s.apps.Enable(r.Context(), chi.URLParam(r, "id"))
	s.respond(w, r, a, err)
}

func (s *Server) extendApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Until time.Time `json:"until"` // RFC 3339
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: "until must be a date-time (RFC 3339)"})
		return
	}
	a, err := s.apps.Extend(r.Context(), chi.URLParam(r, "id"), in.Until)
	s.respond(w, r, a, err)
}

func (s *Server) pinApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Pinned bool `json:"pinned"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	a, err := s.apps.Pin(r.Context(), chi.URLParam(r, "id"), in.Pinned)
	s.respond(w, r, a, err)
}

// ---- Admin → Lifecycle ----

func (s *Server) listPolicies(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	list, err := s.opts.Store.ListPolicies(r.Context())
	s.respond(w, r, list, err)
}

func readPolicy(r *http.Request) (lifecycle.Policy, error) {
	var p lifecycle.Policy
	if err := readJSON(r, &p); err != nil {
		return p, err
	}
	p.Name = strings.TrimSpace(p.Name)
	if err := catalog.CheckLength("name", p.Name, catalog.MaxNameLength); err != nil {
		return p, err
	}
	if err := p.Validate(); err != nil {
		return p, &catalog.ValidationError{Message: err.Error()}
	}
	return p, nil
}

// savePolicy creates (no id) or updates a policy.
func (s *Server) savePolicy(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	p, err := readPolicy(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	id, err := s.opts.Store.SavePolicy(r.Context(), p)
	if err == nil {
		state := "off"
		if p.Enabled {
			state = "on"
		}
		s.audit(r.Context(), "policy.save", "policy/"+p.Name, "ok", p.Action+" after "+itoa(p.AgeDays)+" days since "+p.AgeBasis+", "+state)
	}
	s.respond(w, r, map[string]string{"id": id}, conflictAs(err, "a policy with this name already exists"))
}

func (s *Server) deletePolicy(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	id := chi.URLParam(r, "id")
	err := s.opts.Store.DeletePolicy(r.Context(), id)
	if err == nil {
		s.audit(r.Context(), "policy.delete", "policy/"+id, "ok", "")
	}
	s.respond(w, r, map[string]bool{"ok": true}, err)
}

// previewPolicy lists the apps a (possibly unsaved) policy would act on.
func (s *Server) previewPolicy(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	p, err := readPolicy(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows, err := s.cleanup.Preview(r.Context(), p)
	s.respond(w, r, rows, err)
}

func itoa(n int) string { return strconv.Itoa(n) }

// conflictAs turns a unique-name conflict into a readable validation error.
func conflictAs(err error, message string) error {
	if errors.Is(err, store.ErrConflict) {
		return &catalog.ValidationError{Message: message}
	}
	return err
}
