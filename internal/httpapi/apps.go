package httpapi

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"kubebound/internal/authz"
)

func (s *Server) listApps(w http.ResponseWriter, r *http.Request) {
	list, err := s.apps.List(r.Context())
	s.respond(w, r, list, err)
}

func (s *Server) getApp(w http.ResponseWriter, r *http.Request) {
	d, err := s.apps.Get(r.Context(), chi.URLParam(r, "id"))
	s.respond(w, r, d, err)
}

func (s *Server) revealApp(w http.ResponseWriter, r *http.Request) {
	outputs, err := s.apps.RevealOutputs(r.Context(), chi.URLParam(r, "id"))
	s.respond(w, r, outputs, err)
}

func (s *Server) appEvents(w http.ResponseWriter, r *http.Request) {
	events, err := s.apps.Events(r.Context(), chi.URLParam(r, "id"))
	s.respond(w, r, events, err)
}

func (s *Server) appLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	text, err := s.apps.Logs(r.Context(), chi.URLParam(r, "id"), q.Get("pod"), q.Get("container"))
	s.respond(w, r, map[string]string{"log": text}, err)
}

func (s *Server) upgradeApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Answers map[string]any `json:"answers"` // omitted = keep the current answers
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	a, err := s.apps.Upgrade(r.Context(), chi.URLParam(r, "id"), in.Answers, waitRequested(w, r))
	s.respond(w, r, a, err)
}

func (s *Server) deleteApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeleteVolumes bool `json:"deleteVolumes"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	a, err := s.apps.Delete(r.Context(), chi.URLParam(r, "id"), in.DeleteVolumes)
	s.respond(w, r, a, err)
}

func (s *Server) shareApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Grants []authz.Grant `json:"grants"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	err := s.apps.Share(r.Context(), chi.URLParam(r, "id"), in.Grants)
	s.respond(w, r, map[string]bool{"ok": true}, err)
}

// waitRequested: ?wait=true makes deploy/upgrade finish in the request
// (for scripts); the write deadline is lifted for that request.
func waitRequested(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Query().Get("wait") != "true" {
		return false
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(11 * time.Minute))
	return true
}

// approvals lists requests waiting for the user's decision and the user's own requests.
func (s *Server) approvals(w http.ResponseWriter, r *http.Request) {
	list, err := s.apps.Approvals(r.Context())
	s.respond(w, r, list, err)
}

type decisionInput struct {
	Comment string `json:"comment"`
}

func (s *Server) approveApp(w http.ResponseWriter, r *http.Request) {
	var in decisionInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	a, err := s.apps.Approve(r.Context(), chi.URLParam(r, "id"), in.Comment, waitRequested(w, r))
	s.respond(w, r, a, err)
}

func (s *Server) rejectApp(w http.ResponseWriter, r *http.Request) {
	var in decisionInput
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	a, err := s.apps.Reject(r.Context(), chi.URLParam(r, "id"), in.Comment)
	s.respond(w, r, a, err)
}

func (s *Server) transferApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID string `json:"userId"`
	}
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	a, err := s.apps.Transfer(r.Context(), chi.URLParam(r, "id"), in.UserID)
	s.respond(w, r, a, err)
}
