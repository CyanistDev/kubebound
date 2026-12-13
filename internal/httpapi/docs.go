package httpapi

import (
	"io/fs"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"

	"kubebound/docs"
	"kubebound/internal/catalog"
	"kubebound/internal/store"
)

// The in-app documentation. Every signed-in user reads the pages
// their role allows; a page above it answers 404, as if it did not exist.

func guideReader(r *http.Request) docs.Reader {
	subject := catalog.SubjectFrom(r.Context())
	return docs.Reader{Admin: subject.Admin, Author: subject.Admin || subject.TemplateCreator || subject.SKUCreator}
}

// guideIndex lists the groups and pages; ?full=true adds each page's text (for search in the browser).
func (s *Server) guideIndex(w http.ResponseWriter, r *http.Request) {
	reader := guideReader(r)
	groups := docs.GuideFor(reader)
	type page struct {
		Slug  string `json:"slug"`
		Title string `json:"title"`
		File  string `json:"file"` // for links between pages (relative .md paths)
		Text  string `json:"text,omitempty"`
	}
	type group struct {
		Title string `json:"title"`
		Pages []page `json:"pages"`
	}
	out := []group{}
	full := r.URL.Query().Get("full") == "true"
	for _, g := range groups {
		og := group{Title: g.Title}
		for _, p := range g.Pages {
			op := page{Slug: p.Slug, Title: p.Title, File: p.File}
			if full {
				_, op.Text, _ = docs.GuidePage(reader, p.Slug)
			}
			og.Pages = append(og.Pages, op)
		}
		out = append(out, og)
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": out})
}

func (s *Server) guidePage(w http.ResponseWriter, r *http.Request) {
	_, text, ok := docs.GuidePage(guideReader(r), chi.URLParam(r, "slug"))
	if !ok {
		s.fail(w, r, store.ErrNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	_, _ = w.Write([]byte(text))
}

// guideImagePattern: plain file names only (no paths).
var guideImagePattern = regexp.MustCompile(`^[a-z0-9-]+\.(png|jpg)$`)

// guideImage serves a screenshot of the guide to every signed-in user.
func (s *Server) guideImage(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if !guideImagePattern.MatchString(name) {
		s.fail(w, r, store.ErrNotFound)
		return
	}
	data, err := fs.ReadFile(docs.Images, "images/"+name)
	if err != nil {
		s.fail(w, r, store.ErrNotFound)
		return
	}
	contentType := "image/png"
	if strings.HasSuffix(name, ".jpg") {
		contentType = "image/jpeg"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(data)
}
