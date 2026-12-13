package httpapi

import (
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/go-chi/chi/v5/middleware"
)

func init() {
	// Web app manifest (installable app, icons); not in Go's built-in type list.
	mime.AddExtensionType(".webmanifest", "application/manifest+json") //nolint:errcheck
}

// spaHandler serves the built web UI, gzip-compressed for browsers that accept it (only the UI files: API answers
// stay uncompressed). Unknown paths get index.html so the browser-side router can handle them; /api paths never do.
func spaHandler(files fs.FS) http.Handler {
	compress := middleware.Compress(5, "text/html", "text/css", "text/javascript", "application/javascript",
		"application/json", "application/manifest+json", "image/svg+xml")
	fileServer := http.FileServerFS(files)
	return compress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if _, err := fs.Stat(files, name); err != nil {
			// A built file that is gone (a tab still on the previous build after an update) is a 404, so the
			// UI sees the failure and reloads; everything else is a UI route and gets index.html.
			if strings.HasPrefix(name, "assets/") {
				http.NotFound(w, r)
				return
			}
			name = "index.html"
		}
		if name == "index.html" {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFileFS(w, r, files, "index.html")
			return
		}
		// Built assets have content hashes in their names, so they can be cached long;
		// fixed names (favicon, logo, manifest) only for a day.
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=86400")
		}
		fileServer.ServeHTTP(w, r)
	}))
}
