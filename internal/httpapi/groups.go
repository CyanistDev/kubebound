package httpapi

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"

	"kubebound/internal/catalog"
	"kubebound/internal/store"
)

// groupNamePattern: a local group's own name (after "local:"): letters, digits, spaces, . _ -; 1-64 characters.
var groupNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,63}$`)

// localGroupName turns what an admin typed ("ops", "local:ops", " Platform Team ") into the stored name
// "local:<name>"; ok is false when the name is not allowed.
func localGroupName(typed string) (string, bool) {
	name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(typed), "local:"))
	if !groupNamePattern.MatchString(name) || strings.HasSuffix(name, " ") {
		return "", false
	}
	return "local:" + name, true
}

// groupFromPath reads {name} (the part after "local:", URL-encoded) from the path.
func groupFromPath(r *http.Request) (string, bool) {
	raw, err := url.PathUnescape(chi.URLParam(r, "name"))
	if err != nil {
		return "", false
	}
	return localGroupName(raw)
}

type groupView struct {
	Name        string   `json:"name"`
	Source      string   `json:"source"` // local, ldap, oidc
	Description string   `json:"description,omitempty"`
	Members     int      `json:"members"`
	MemberIDs   []string `json:"memberIds,omitempty"` // local groups only
}

// listGroups: local groups (editable) and the LDAP/OIDC groups users brought at login (read-only).
func (s *Server) listGroups(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	local, err := s.opts.Store.ListLocalGroups(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	counts, err := s.opts.Store.GroupMemberCounts(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := []groupView{}
	for _, g := range local {
		out = append(out, groupView{Name: g.Name, Source: "local", Description: g.Description, Members: len(g.MemberIDs), MemberIDs: g.MemberIDs})
	}
	var external []groupView
	for name, n := range counts {
		source, _, _ := strings.Cut(name, ":")
		if source != "local" {
			external = append(external, groupView{Name: name, Source: source, Members: n})
		}
	}
	sort.Slice(external, func(i, j int) bool { return external[i].Name < external[j].Name })
	s.respond(w, r, map[string]any{"groups": append(out, external...)}, nil)
}

func (s *Server) createGroup(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	name, ok := localGroupName(in.Name)
	if !ok {
		s.fail(w, r, &catalog.ValidationError{Message: "group name: 1-64 letters, digits, spaces, . _ - (starting with a letter or digit)"})
		return
	}
	if err := catalog.CheckLength("description", in.Description, catalog.MaxDescriptionLength); err != nil {
		s.fail(w, r, err)
		return
	}
	err := s.opts.Store.CreateLocalGroup(r.Context(), name, strings.TrimSpace(in.Description))
	if errors.Is(err, store.ErrConflict) {
		s.fail(w, r, &catalog.ValidationError{Message: "a local group with this name already exists"})
		return
	}
	if err == nil {
		s.audit(r.Context(), "group.create", "group/"+name, "ok", "")
	}
	s.respondStatus(w, r, http.StatusCreated, map[string]string{"name": name}, err)
}

func (s *Server) setGroupMembers(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	name, ok := groupFromPath(r)
	if !ok {
		s.fail(w, r, store.ErrNotFound)
		return
	}
	var in struct {
		UserIDs []string `json:"userIds"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	for _, id := range in.UserIDs {
		if _, err := s.opts.Store.UserByID(r.Context(), id); err != nil {
			s.fail(w, r, &catalog.ValidationError{Message: "unknown user " + id})
			return
		}
	}
	err := s.opts.Store.SetGroupMembers(r.Context(), name, in.UserIDs)
	if err == nil {
		s.audit(r.Context(), "group.members", "group/"+name, "ok", itoa(len(in.UserIDs))+" members")
	}
	s.respond(w, r, map[string]any{"name": name, "members": len(in.UserIDs)}, err)
}

// groupUsage: what a delete would remove (shown as the warning before it).
func (s *Server) groupUsage(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	name, ok := groupFromPath(r)
	if !ok {
		s.fail(w, r, store.ErrNotFound)
		return
	}
	usage, err := s.opts.Store.GroupUsage(r.Context(), name)
	if usage == nil {
		usage = []string{}
	}
	s.respond(w, r, map[string]any{"name": name, "usage": usage}, err)
}

func (s *Server) deleteGroup(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	name, ok := groupFromPath(r)
	if !ok {
		s.fail(w, r, store.ErrNotFound)
		return
	}
	usage, err := s.opts.Store.GroupUsage(r.Context(), name)
	if err == nil {
		err = s.opts.Store.DeleteLocalGroup(r.Context(), name)
	}
	if err == nil {
		s.audit(r.Context(), "group.delete", "group/"+name, "ok", strings.Join(usage, "; "))
	}
	s.respond(w, r, map[string]any{"deleted": name, "removed": usage}, err)
}
