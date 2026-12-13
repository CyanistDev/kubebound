package httpapi

import (
	"errors"
	"github.com/go-chi/chi/v5"
	"net/http"
	"regexp"

	"kubebound/internal/auth/local"
	"kubebound/internal/catalog"
	"kubebound/internal/store"
)

var usernamePattern = regexp.MustCompile(`^[a-z][a-z0-9._-]{1,62}$`)

var validRoles = map[string]bool{store.RoleAdmin: true, store.RoleTemplateCreator: true, store.RoleSKUCreator: true, store.RoleAPIUser: true}

// listUsers returns all users with their effective roles (admins only).
func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	users, err := s.opts.Store.ListUsers(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	subjects, err := s.subjectsFor(r.Context(), users)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for i, u := range users {
		subject := subjects[u.ID]
		users[i].Roles = []string{}
		if subject.Admin {
			users[i].Roles = append(users[i].Roles, store.RoleAdmin)
		}
		if subject.TemplateCreator {
			users[i].Roles = append(users[i].Roles, store.RoleTemplateCreator)
		}
		if subject.SKUCreator {
			users[i].Roles = append(users[i].Roles, store.RoleSKUCreator)
		}
		if subject.APIUser {
			users[i].Roles = append(users[i].Roles, store.RoleAPIUser)
		}
	}
	groups, err := s.opts.Store.KnownGroups(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	info, err := s.opts.Store.UserAdminInfos(r.Context())
	s.respond(w, r, map[string]any{"users": users, "groups": groups, "info": info}, err)
}

// createUser adds a local user (admins only).
func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var in struct {
		Username    string `json:"username"`
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
		Password    string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if !usernamePattern.MatchString(in.Username) {
		s.fail(w, r, &catalog.ValidationError{Message: "username: 2-63 lowercase letters, digits, . _ -"})
		return
	}
	if err := catalog.CheckLength("display name", in.DisplayName, catalog.MaxNameLength); err != nil {
		s.fail(w, r, err)
		return
	}
	if len(in.Password) < 12 {
		s.fail(w, r, &catalog.ValidationError{Message: "password: at least 12 characters"})
		return
	}
	hash, err := local.HashPassword(in.Password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	user, err := s.opts.Store.CreateLocalUser(r.Context(), store.NewLocalUser{
		Username: in.Username, DisplayName: in.DisplayName, Email: in.Email, PasswordHash: hash,
	})
	if errors.Is(err, store.ErrConflict) {
		s.fail(w, r, &catalog.ValidationError{Message: "a local user with this name already exists"})
		return
	}
	if err == nil {
		s.audit(r.Context(), "user.create", "user/local:"+in.Username, "ok", "")
	}
	s.respondStatus(w, r, http.StatusCreated, user, err)
}

func (s *Server) listRoles(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	list, err := s.opts.Store.ListRoleBindings(r.Context())
	s.respond(w, r, list, err)
}

type roleInput struct {
	Role        string `json:"role"`
	SubjectKind string `json:"subjectKind"` // user | group
	SubjectID   string `json:"subjectId"`   // user id, or group name like "oidc:platform"
}

func (in *roleInput) check() error {
	if !validRoles[in.Role] || (in.SubjectKind != "user" && in.SubjectKind != "group") || in.SubjectID == "" {
		return &catalog.ValidationError{Message: "role must be admin/template-creator/catalog-creator/api-user, kind user/group, and a subject"}
	}
	return nil
}

func (s *Server) addRole(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var in roleInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := in.check(); err != nil {
		s.fail(w, r, err)
		return
	}
	if in.SubjectKind == "user" {
		if _, err := s.opts.Store.UserByID(r.Context(), in.SubjectID); err != nil {
			s.fail(w, r, &catalog.ValidationError{Message: "unknown user"})
			return
		}
	}
	err := s.opts.Store.AddRoleBinding(r.Context(), in.Role, in.SubjectKind, in.SubjectID)
	if err == nil {
		s.audit(r.Context(), "role.add", in.SubjectKind+"/"+in.SubjectID, "ok", in.Role)
	}
	s.respond(w, r, map[string]bool{"ok": true}, err)
}

func (s *Server) removeRole(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var in roleInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := in.check(); err != nil {
		s.fail(w, r, err)
		return
	}
	err := s.opts.Store.RemoveRoleBinding(r.Context(), in.Role, in.SubjectKind, in.SubjectID)
	if err == nil {
		s.audit(r.Context(), "role.remove", in.SubjectKind+"/"+in.SubjectID, "ok", in.Role)
	}
	s.respond(w, r, map[string]bool{"ok": true}, err)
}

// ---- user management (admins) ----

// notSelf refuses actions that would lock the acting admin out.
func (s *Server) notSelf(w http.ResponseWriter, r *http.Request, id string) bool {
	if id == catalog.SubjectFrom(r.Context()).UserID {
		s.fail(w, r, &catalog.ValidationError{Message: "you cannot do this to your own account"})
		return false
	}
	return true
}

func (s *Server) setUserDisabled(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	id := chi.URLParam(r, "id")
	var in struct {
		Disabled bool `json:"disabled"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if in.Disabled && !s.notSelf(w, r, id) {
		return
	}
	err := s.opts.Store.SetUserDisabled(r.Context(), id, in.Disabled)
	if err == nil {
		s.audit(r.Context(), map[bool]string{true: "user.disable", false: "user.enable"}[in.Disabled], "user/"+id, "ok", "")
	}
	s.respond(w, r, map[string]bool{"ok": true}, err)
}

func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	id := chi.URLParam(r, "id")
	var in struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if len(in.Password) < 12 {
		s.fail(w, r, &catalog.ValidationError{Message: "the password needs at least 12 characters"})
		return
	}
	hash, err := local.HashPassword(in.Password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.opts.Store.SetLocalPassword(r.Context(), id, hash); err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: err.Error()})
		return
	}
	s.audit(r.Context(), "user.password", "user/"+id, "ok", "reset by admin; sessions ended, login block lifted")
	s.respond(w, r, map[string]bool{"ok": true}, nil)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	id := chi.URLParam(r, "id")
	if !s.notSelf(w, r, id) {
		return
	}
	user, err := s.opts.Store.UserByID(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.opts.Store.DeleteUser(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.fail(w, r, err)
		} else {
			s.fail(w, r, &catalog.ValidationError{Message: err.Error()})
		}
		return
	}
	s.audit(r.Context(), "user.delete", "user/"+user.Source+":"+user.Username, "ok", "")
	s.respond(w, r, map[string]bool{"ok": true}, nil)
}

func (s *Server) mergeUser(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	from := chi.URLParam(r, "id")
	var in struct {
		Into string `json:"into"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if !s.notSelf(w, r, from) {
		return
	}
	fromUser, err := s.opts.Store.UserByID(r.Context(), from)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	intoUser, err := s.opts.Store.UserByID(r.Context(), in.Into)
	if err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: "choose the account to keep"})
		return
	}
	if err := s.opts.Store.MergeUsers(r.Context(), from, in.Into); err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: err.Error()})
		return
	}
	s.audit(r.Context(), "user.merge", "user/"+fromUser.Source+":"+fromUser.Username, "ok", "merged into "+intoUser.Source+":"+intoUser.Username)
	s.respond(w, r, map[string]bool{"ok": true}, nil)
}
