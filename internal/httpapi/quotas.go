package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"kubebound/internal/authz"
	"kubebound/internal/catalog"
	"kubebound/internal/quota"
	"kubebound/internal/store"
)

// subjectOf builds any user's permission subject (used for quotas, which
// follow an app's owner).
func (s *Server) subjectOf(ctx context.Context, userID string) (authz.Subject, error) {
	user, err := s.opts.Store.UserByID(ctx, userID)
	if err != nil {
		return authz.Subject{}, err
	}
	return s.subjectFor(ctx, user)
}

// myQuota shows the logged-in user's usage against their limits.
func (s *Server) myQuota(w http.ResponseWriter, r *http.Request) {
	status, err := s.apps.QuotaFor(r.Context(), catalog.SubjectFrom(r.Context()).UserID)
	s.respond(w, r, status, err)
}

// listQuotas returns the rules and every app owner's usage (admin).
func (s *Server) listQuotas(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	rules, err := s.opts.Store.ListQuotaRules(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	usage, err := s.apps.QuotaOverview(r.Context())
	s.respond(w, r, map[string]any{"rules": rules, "usage": usage}, err)
}

type quotaInput struct {
	SubjectKind string            `json:"subjectKind"` // default | user | group
	SubjectID   string            `json:"subjectId"`   // user id, group name, "" for default
	Limits      map[string]string `json:"limits"`
	Note        string            `json:"note"`
}

func (in *quotaInput) check() error {
	in.SubjectID = strings.TrimSpace(in.SubjectID)
	switch in.SubjectKind {
	case store.QuotaDefault:
		in.SubjectID = ""
	case store.QuotaUser, store.QuotaGroup:
		if in.SubjectID == "" {
			return &catalog.ValidationError{Message: "choose a user or enter a group"}
		}
	default:
		return &catalog.ValidationError{Message: "kind must be default, user or group"}
	}
	// Empty fields mean "not limited by this rule".
	for name, value := range in.Limits {
		if strings.TrimSpace(value) == "" {
			delete(in.Limits, name)
		} else {
			in.Limits[name] = strings.TrimSpace(value)
		}
	}
	if err := quota.ValidateLimits(in.Limits); err != nil {
		return &catalog.ValidationError{Message: err.Error()}
	}
	return catalog.CheckLength("note", in.Note, catalog.MaxDescriptionLength)
}

// saveQuota creates or replaces one subject's rule (admin).
func (s *Server) saveQuota(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var in quotaInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := in.check(); err != nil {
		s.fail(w, r, err)
		return
	}
	if in.SubjectKind == store.QuotaUser {
		if _, err := s.opts.Store.UserByID(r.Context(), in.SubjectID); err != nil {
			s.fail(w, r, &catalog.ValidationError{Message: "unknown user"})
			return
		}
	}
	err := s.opts.Store.SaveQuotaRule(r.Context(), store.QuotaRule{
		SubjectKind: in.SubjectKind, SubjectID: in.SubjectID, Limits: in.Limits, Note: in.Note,
	})
	if err == nil {
		s.audit(r.Context(), "quota.save", quotaObject(in), "ok", describeLimits(in.Limits))
	}
	s.respond(w, r, map[string]bool{"ok": true}, err)
}

// removeQuota deletes one subject's rule (admin).
func (s *Server) removeQuota(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var in quotaInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	in.Limits = nil
	if err := in.check(); err != nil {
		s.fail(w, r, err)
		return
	}
	err := s.opts.Store.DeleteQuotaRule(r.Context(), in.SubjectKind, in.SubjectID)
	if err == nil {
		s.audit(r.Context(), "quota.remove", quotaObject(in), "ok", "")
	}
	s.respond(w, r, map[string]bool{"ok": true}, err)
}

func quotaObject(in quotaInput) string {
	if in.SubjectKind == store.QuotaDefault {
		return "quota/default"
	}
	return "quota/" + in.SubjectKind + "/" + in.SubjectID
}

func describeLimits(limits map[string]string) string {
	parts := []string{}
	for name, value := range limits {
		parts = append(parts, fmt.Sprintf("%s=%s", name, value))
	}
	sort.Strings(parts)
	if len(parts) == 0 {
		return "no limits"
	}
	return strings.Join(parts, ", ")
}
