package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"kubebound/internal/catalog"
	"kubebound/internal/cluster"
)

// clusterInput is what the admin UI sends: either filled-in fields or a kubeconfig.
type clusterInput struct {
	Name        string              `json:"name"`
	DisplayName string              `json:"displayName"`
	Kubeconfig  string              `json:"kubeconfig"` // if set, used instead of the fields
	Context     string              `json:"context"`    // kubeconfig context; empty = current
	Credentials cluster.Credentials `json:"credentials"`
}

// credentials resolves the input (parsing the kubeconfig if one was sent).
func (in clusterInput) credentials() (cluster.Credentials, []string, error) {
	if in.Kubeconfig == "" {
		return in.Credentials, nil, in.Credentials.Validate()
	}
	return cluster.ParseKubeconfig([]byte(in.Kubeconfig), in.Context)
}

const clusterTestTimeout = 20 * time.Second

func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if !catalog.SubjectFrom(r.Context()).Admin {
		s.fail(w, r, catalog.ErrForbidden)
		return false
	}
	return true
}

// requireAuthor lets through admins, template creators and SKU creators (the people who build forms).
func (s *Server) requireAuthor(w http.ResponseWriter, r *http.Request) bool {
	subject := catalog.SubjectFrom(r.Context())
	if !subject.Admin && !subject.TemplateCreator && !subject.SKUCreator {
		s.fail(w, r, catalog.ErrForbidden)
		return false
	}
	return true
}

func (s *Server) listClusters(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	list, err := s.opts.Clusters.List(r.Context(), s.opts.Store.CountAppsOnCluster)
	s.respond(w, r, list, err)
}

// testCluster checks new (unsaved) credentials, or a saved cluster when only a name is sent.
func (s *Server) testCluster(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var in clusterInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), clusterTestTimeout)
	defer cancel()

	var info cluster.Info
	var contexts []string
	var err error
	if in.Kubeconfig == "" && in.Credentials.APIURL == "" {
		info, err = s.opts.Clusters.CheckSaved(ctx, in.Name)
	} else {
		var creds cluster.Credentials
		creds, contexts, err = in.credentials()
		if err == nil {
			info, err = cluster.Check(ctx, in.Name, creds)
		}
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error(), "contexts": contexts})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "info": info, "contexts": contexts})
}

// saveCluster tests the connection first and only stores working credentials.
func (s *Server) saveCluster(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var in clusterInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := cluster.ValidName(in.Name); err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: err.Error()})
		return
	}
	if err := catalog.CheckLength("display name", in.DisplayName, catalog.MaxNameLength); err != nil {
		s.fail(w, r, err)
		return
	}
	creds, _, err := in.credentials()
	if err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), clusterTestTimeout)
	defer cancel()
	info, err := cluster.Check(ctx, in.Name, creds)
	if err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: "connection test failed: " + err.Error()})
		return
	}
	if err := s.opts.Clusters.Save(r.Context(), in.Name, in.DisplayName, creds); err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(r.Context(), "cluster.save", "cluster/"+in.Name, "ok", creds.APIURL+" ("+info.Version+")")
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) deleteCluster(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	name := chi.URLParam(r, "name")
	n, err := s.opts.Store.CountAppsOnCluster(r.Context(), name)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if n > 0 {
		s.fail(w, r, &catalog.ValidationError{Message: "delete the apps on this cluster first"})
		return
	}
	if err := s.opts.Clusters.Delete(r.Context(), name); err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: err.Error()})
		return
	}
	s.audit(r.Context(), "cluster.delete", "cluster/"+name, "ok", "")
	w.WriteHeader(http.StatusNoContent)
}
