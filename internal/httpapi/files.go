package httpapi

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"kubebound/internal/catalog"
	"kubebound/internal/files"
)

// Storage explorer (internal/files): volumes of apps, their folders and files.

func (s *Server) listAllVolumes(w http.ResponseWriter, r *http.Request) {
	list, err := s.files.AllVolumes(r.Context())
	s.respond(w, r, list, err)
}

func (s *Server) listAppVolumes(w http.ResponseWriter, r *http.Request) {
	list, err := s.files.Volumes(r.Context(), chi.URLParam(r, "id"))
	s.respond(w, r, list, err)
}

func (s *Server) listFiles(w http.ResponseWriter, r *http.Request) {
	listing, err := s.files.List(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "volume"), r.URL.Query().Get("path"))
	s.respond(w, r, listing, err)
}

// downloadFiles streams a file, or a folder as .zip, without the server's write timeout (large files).
func (s *Server) downloadFiles(w http.ResponseWriter, r *http.Request) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	body, name, err := s.files.Download(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "volume"), r.URL.Query().Get("path"))
	if err != nil {
		s.failFiles(w, r, err)
		return
	}
	defer body.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.Copy(w, body)
}

// uploadFile takes the raw file as the body (Content-Length required), without the server's read timeout; the
// size limit is the admin setting, checked before anything is sent to the cluster.
func (s *Server) uploadFile(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength < 0 {
		writeError(w, http.StatusLengthRequired, "send the file with a Content-Length")
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
	q := r.URL.Query()
	err := s.files.Upload(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "volume"), q.Get("path"),
		http.MaxBytesReader(w, r.Body, r.ContentLength), r.ContentLength, q.Get("overwrite") == "true")
	if err != nil {
		s.failFiles(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) makeFolder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.files.Mkdir(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "volume"), in.Path); err != nil {
		s.failFiles(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteFiles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	err := s.files.Delete(r.Context(), chi.URLParam(r, "id"), chi.URLParam(r, "volume"), q.Get("path"), q.Get("recursive") == "true")
	if err != nil {
		s.failFiles(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// failFiles answers 409 for "already exists" / "folder not empty" (the UI then asks to overwrite or delete all);
// everything else goes through fail.
func (s *Server) failFiles(w http.ResponseWriter, r *http.Request, err error) {
	var he *files.HelperError
	if errors.As(err, &he) && he.Status == http.StatusConflict {
		writeError(w, http.StatusConflict, he.Message)
		return
	}
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		s.fail(w, r, &catalog.ValidationError{Message: "the upload was longer than its Content-Length"})
		return
	}
	s.fail(w, r, err)
}
