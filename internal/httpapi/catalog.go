package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"kubebound/internal/app"
	"kubebound/internal/authz"
	"kubebound/internal/catalog"
	"kubebound/internal/template"
)

// ---- user catalog ----

func (s *Server) listCatalog(w http.ResponseWriter, r *http.Request) {
	items, err := s.catalog.Catalog(r.Context())
	s.respond(w, r, items, err)
}

func (s *Server) getCatalogItem(w http.ResponseWriter, r *http.Request) {
	item, err := s.catalog.CatalogForm(r.Context(), chi.URLParam(r, "id"))
	s.respond(w, r, item, err)
}

func (s *Server) checkCatalogItem(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Answers map[string]any `json:"answers"`
		Cluster string         `json:"cluster"` // optional; default: the first allowed cluster
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	result, err := s.apps.Preview(r.Context(), chi.URLParam(r, "id"), in.Cluster, in.Answers)
	s.respond(w, r, result, err)
}

func (s *Server) deployCatalogItem(w http.ResponseWriter, r *http.Request) {
	var in app.CreateInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	in.Wait = waitRequested(w, r)
	a, err := s.apps.Create(r.Context(), chi.URLParam(r, "id"), in)
	s.respondStatus(w, r, http.StatusCreated, a, err)
}

func (s *Server) catalogClusters(w http.ResponseWriter, r *http.Request) {
	names, err := s.apps.Clusters(r.Context(), chi.URLParam(r, "id"))
	s.respond(w, r, names, err)
}

// ---- templates ----

func (s *Server) listTemplates(w http.ResponseWriter, r *http.Request) {
	list, err := s.catalog.ListTemplates(r.Context())
	s.respond(w, r, list, err)
}

func (s *Server) createTemplate(w http.ResponseWriter, r *http.Request) {
	var in catalog.TemplateInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	t, err := s.catalog.CreateTemplate(r.Context(), in)
	s.respondStatus(w, r, http.StatusCreated, t, err)
}

func (s *Server) getTemplate(w http.ResponseWriter, r *http.Request) {
	t, err := s.catalog.GetTemplate(r.Context(), chi.URLParam(r, "id"))
	s.respond(w, r, t, err)
}

func (s *Server) saveTemplate(w http.ResponseWriter, r *http.Request) {
	var in catalog.TemplateInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	t, err := s.catalog.SaveTemplate(r.Context(), chi.URLParam(r, "id"), in)
	s.respond(w, r, t, err)
}

func (s *Server) publishTemplate(w http.ResponseWriter, r *http.Request) {
	t, err := s.catalog.PublishTemplate(r.Context(), chi.URLParam(r, "id"))
	s.respond(w, r, t, err)
}

func (s *Server) cloneTemplate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version int    `json:"version"`
		Name    string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	t, err := s.catalog.CloneTemplate(r.Context(), chi.URLParam(r, "id"), in.Version, in.Name)
	s.respondStatus(w, r, http.StatusCreated, t, err)
}

func (s *Server) setTemplateGrants(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Grants []authz.Grant `json:"grants"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	err := s.catalog.SetTemplateGrants(r.Context(), chi.URLParam(r, "id"), in.Grants)
	s.respond(w, r, map[string]bool{"ok": true}, err)
}

// directory lists users and groups for the sharing pickers (names only, any logged-in user).
func (s *Server) directory(w http.ResponseWriter, r *http.Request) {
	users, err := s.opts.Store.UserLabels(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	type entry struct {
		ID    string `json:"id"`
		Label string `json:"label"`
	}
	list := make([]entry, 0, len(users))
	for _, u := range users {
		label := u.Source + ":" + u.Username
		if u.DisplayName != "" {
			label += " (" + u.DisplayName + ")"
		}
		list = append(list, entry{ID: u.ID, Label: label})
	}
	groups, err := s.opts.Store.KnownGroups(r.Context())
	s.respond(w, r, map[string]any{"users": list, "groups": groups}, err)
}

func (s *Server) deleteTemplate(w http.ResponseWriter, r *http.Request) {
	removed, err := s.catalog.DeleteTemplate(r.Context(), chi.URLParam(r, "id"))
	s.respond(w, r, map[string]any{"deletedCatalogItems": removed}, err)
}

// ---- SKUs ----

func (s *Server) deleteSKU(w http.ResponseWriter, r *http.Request) {
	err := s.catalog.DeleteSKU(r.Context(), chi.URLParam(r, "id"))
	s.respond(w, r, map[string]bool{"ok": true}, err)
}

func (s *Server) listSKUs(w http.ResponseWriter, r *http.Request) {
	list, err := s.catalog.ListSKUs(r.Context())
	s.respond(w, r, list, err)
}

func (s *Server) createSKU(w http.ResponseWriter, r *http.Request) {
	var in catalog.SKUInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	sku, err := s.catalog.CreateSKU(r.Context(), in)
	s.respondStatus(w, r, http.StatusCreated, sku, err)
}

func (s *Server) getSKU(w http.ResponseWriter, r *http.Request) {
	sku, err := s.catalog.GetSKU(r.Context(), chi.URLParam(r, "id"))
	s.respond(w, r, sku, err)
}

func (s *Server) saveSKU(w http.ResponseWriter, r *http.Request) {
	var in catalog.SKUInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	sku, err := s.catalog.SaveSKU(r.Context(), chi.URLParam(r, "id"), in)
	s.respond(w, r, sku, err)
}

func (s *Server) publishSKU(w http.ResponseWriter, r *http.Request) {
	sku, err := s.catalog.PublishSKU(r.Context(), chi.URLParam(r, "id"), true)
	s.respond(w, r, sku, err)
}

func (s *Server) unpublishSKU(w http.ResponseWriter, r *http.Request) {
	sku, err := s.catalog.PublishSKU(r.Context(), chi.URLParam(r, "id"), false)
	s.respond(w, r, sku, err)
}

func (s *Server) cloneSKU(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	sku, err := s.catalog.CloneSKU(r.Context(), chi.URLParam(r, "id"), in.Name)
	s.respondStatus(w, r, http.StatusCreated, sku, err)
}

func (s *Server) previewSKU(w http.ResponseWriter, r *http.Request) {
	var in catalog.PreviewInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	result, err := s.catalog.PreviewSKU(r.Context(), chi.URLParam(r, "id"), in)
	// Offline checks passed: also ask the item's cluster (dry run) whether it would accept the objects.
	if err == nil && result.Problems == "" && len(result.Fields) == 0 && result.Manifests != "" {
		err = s.apps.CheckPreview(r.Context(), chi.URLParam(r, "id"), in, &result)
	}
	s.respond(w, r, result, err)
}

func (s *Server) setSKUGrants(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Grants []authz.Grant `json:"grants"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	err := s.catalog.SetSKUGrants(r.Context(), chi.URLParam(r, "id"), in.Grants)
	s.respond(w, r, map[string]bool{"ok": true}, err)
}

// ---- admin ----

func (s *Server) listExamples(w http.ResponseWriter, r *http.Request) {
	list, err := s.catalog.ListExamples(r.Context())
	s.respond(w, r, list, err)
}

func (s *Server) cloneExample(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"` // name of the new template
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	id, err := s.catalog.CloneExample(r.Context(), chi.URLParam(r, "name"), in.Name)
	s.respondStatus(w, r, http.StatusCreated, map[string]string{"templateId": id}, err)
}

func (s *Server) getCharsets(w http.ResponseWriter, r *http.Request) {
	if !s.requireAuthor(w, r) {
		return
	}
	charsets, err := s.catalog.Charsets(r.Context())
	s.respond(w, r, charsets, err)
}

// builtinCharsets lists the fixed charsets so the UI can show them next to the admin-defined ones.
func (s *Server) builtinCharsets(w http.ResponseWriter, r *http.Request) {
	if !s.requireAuthor(w, r) {
		return
	}
	type charset struct {
		Name  string `json:"name"`
		Chars string `json:"chars"`
	}
	list := []charset{}
	for _, name := range template.BuiltinCharsetOrder {
		list = append(list, charset{Name: name, Chars: template.BuiltinCharsets[name]})
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) setCharsets(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	err := s.catalog.SetCharsets(r.Context(), in)
	s.respond(w, r, in, err)
}

func (s *Server) respond(w http.ResponseWriter, r *http.Request, v any, err error) {
	s.respondStatus(w, r, http.StatusOK, v, err)
}

func (s *Server) respondStatus(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, status, v)
}

// checkTemplate gives the template editor live feedback on an unsaved spec.
func (s *Server) checkTemplate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Spec template.Template `json:"spec"`
		File string            `json:"file"` // optional: render only this file
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	res, err := s.catalog.CheckTemplate(r.Context(), in.Spec, in.File)
	s.respond(w, r, res, err)
}
