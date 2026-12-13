package httpapi

import (
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"kubebound/internal/catalog"
	"kubebound/internal/helmengine"
	"kubebound/internal/store"
)

// listHelmCharts shows stored charts (anyone who writes templates or SKUs).
func (s *Server) listHelmCharts(w http.ResponseWriter, r *http.Request) {
	subject := catalog.SubjectFrom(r.Context())
	if !subject.Admin && !subject.TemplateCreator && !subject.SKUCreator {
		s.fail(w, r, catalog.ErrForbidden)
		return
	}
	list, err := s.opts.Store.ListHelmCharts(r.Context())
	s.respond(w, r, list, err)
}

// uploadHelmChart stores a hand-uploaded .tgz (admins and template creators).
// Templates use it with repo "uploaded" plus the chart's name and version.
func (s *Server) uploadHelmChart(w http.ResponseWriter, r *http.Request) {
	subject := catalog.SubjectFrom(r.Context())
	if !subject.Admin && !subject.TemplateCreator {
		s.fail(w, r, catalog.ErrForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 21<<20)
	file, _, err := r.FormFile("chart")
	if err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: "send the chart as form field \"chart\" (max 20 MB)"})
		return
	}
	defer file.Close()
	archive, err := io.ReadAll(file)
	if err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: "chart upload failed: " + err.Error()})
		return
	}
	name, version, digest, err := helmengine.ParseUpload(archive)
	if err != nil {
		s.fail(w, r, &catalog.ValidationError{Message: err.Error()})
		return
	}
	saved, err := s.opts.Store.SaveHelmChart(r.Context(), store.HelmChart{Repo: store.UploadedRepo, Name: name, Version: version,
		Digest: digest, Source: "uploaded", CreatedBy: subject.Name}, archive)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !saved {
		s.fail(w, r, &catalog.ValidationError{Message: "chart " + name + " " + version + " is already uploaded; an admin can delete it first"})
		return
	}
	s.audit(r.Context(), "helmchart.upload", "helmchart/"+name+"-"+version, "ok", "sha256 "+digest[:12])
	writeJSON(w, http.StatusCreated, map[string]string{"repo": store.UploadedRepo, "name": name, "version": version})
}

// deleteHelmChart removes a stored chart (admins). A fetched chart is
// downloaded again on next use; an uploaded one in use by a template is kept.
func (s *Server) deleteHelmChart(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	id := chi.URLParam(r, "id")
	list, err := s.opts.Store.ListHelmCharts(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var chart *store.HelmChart
	for i := range list {
		if list[i].ID == id {
			chart = &list[i]
		}
	}
	if chart == nil {
		s.fail(w, r, store.ErrNotFound)
		return
	}
	if chart.Source == "uploaded" && len(chart.UsedBy) > 0 {
		s.fail(w, r, &catalog.ValidationError{Message: "this uploaded chart is used by " + strings.Join(chart.UsedBy, ", ") + "; change or delete those templates first"})
		return
	}
	err = s.opts.Store.DeleteHelmChart(r.Context(), id)
	if err == nil {
		s.audit(r.Context(), "helmchart.delete", "helmchart/"+chart.Name+"-"+chart.Version, "ok", chart.Repo)
	}
	s.respond(w, r, map[string]bool{"ok": true}, err)
}
