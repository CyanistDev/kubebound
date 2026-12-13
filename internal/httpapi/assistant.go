package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"kubebound/internal/assistant"
	"kubebound/internal/authz"
	"kubebound/internal/catalog"
	"kubebound/internal/store"
)

// The AI assistant. Admins set it up under System → Settings →
// AI assistant; every signed-in user may chat when it is on.

const assistantKey = "assistant"

// assistantBusy allows one question at a time per user (a second one gets 429).
var assistantBusy sync.Map

func (s *Server) loadAssistant(ctx context.Context) (assistant.Config, error) {
	c := assistant.Config{TimeoutSeconds: 120}
	err := s.opts.Store.GetSetting(ctx, assistantKey, &c)
	if errors.Is(err, store.ErrNotFound) {
		err = nil
	}
	return c, err
}

// assistantOn says whether the assistant is switched on (shown as the AI assistant button above the menu).
func (s *Server) assistantOn(ctx context.Context) bool {
	c, err := s.loadAssistant(ctx)
	return err == nil && c.Enabled
}

// assistantIn is what the settings form sends; Key nil = keep the stored key, "" = remove it.
type assistantIn struct {
	Enabled        bool    `json:"enabled"`
	Endpoint       string  `json:"endpoint"`
	Model          string  `json:"model"`
	TimeoutSeconds int     `json:"timeoutSeconds"`
	Key            *string `json:"key"`
}

func (s *Server) getAssistantSettings(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	c, err := s.loadAssistant(r.Context())
	s.respond(w, r, map[string]any{"enabled": c.Enabled, "endpoint": c.Endpoint, "model": c.Model, "timeoutSeconds": c.TimeoutSeconds, "hasKey": c.KeyEnc != ""}, err)
}

// mergeAssistant applies the form to the stored config (key encrypted).
func (s *Server) mergeAssistant(ctx context.Context, in assistantIn) (assistant.Config, error) {
	c, err := s.loadAssistant(ctx)
	if err != nil {
		return c, err
	}
	c.Enabled, c.Endpoint, c.Model, c.TimeoutSeconds = in.Enabled, strings.TrimRight(strings.TrimSpace(in.Endpoint), "/"), strings.TrimSpace(in.Model), in.TimeoutSeconds
	if err := c.Validate(); err != nil {
		return c, &catalog.ValidationError{Message: err.Error()}
	}
	if in.Key != nil {
		c.KeyEnc = ""
		if *in.Key != "" {
			if c.KeyEnc, err = s.opts.Keys.Encrypt([]byte(*in.Key), "assistant/key"); err != nil {
				return c, err
			}
		}
	}
	return c, nil
}

func (s *Server) saveAssistantSettings(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var in assistantIn
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	c, err := s.mergeAssistant(r.Context(), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.opts.Store.PutSetting(r.Context(), assistantKey, c); err != nil {
		s.fail(w, r, err)
		return
	}
	state := "off"
	if c.Enabled {
		state = "on"
	}
	s.audit(r.Context(), "assistant.save", "settings/assistant", "ok", state+" "+c.Endpoint+" "+c.Model)
	s.respond(w, r, map[string]bool{"ok": true}, nil)
}

// testAssistant checks the form's values (not saved) with one short request without tools.
func (s *Server) testAssistant(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var in assistantIn
	if err := readJSON(r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	in.Enabled = true
	c, err := s.mergeAssistant(r.Context(), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	model, err := s.assistantModel(c)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	started := time.Now()
	reply, err := model.Complete(r.Context(), []assistant.Message{{Role: "user", Content: "Reply with the single word OK."}}, nil)
	out := map[string]any{"ok": err == nil, "seconds": time.Since(started).Round(100 * time.Millisecond).Seconds()}
	if err != nil {
		out["error"] = err.Error()
	} else {
		out["reply"] = firstRunes(reply.Content, 200)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) assistantModel(c assistant.Config) (*assistant.Model, error) {
	key := ""
	if c.KeyEnc != "" {
		raw, err := s.opts.Keys.Decrypt(c.KeyEnc, "assistant/key")
		if err != nil {
			return nil, err
		}
		key = string(raw)
	}
	return assistant.NewModel(c.Endpoint, c.Model, key, time.Duration(c.TimeoutSeconds)*time.Second), nil
}

// assistantChat answers one question for the signed-in user.
func (s *Server) assistantChat(w http.ResponseWriter, r *http.Request) {
	subject := catalog.SubjectFrom(r.Context())
	if subject.UserID == "" {
		s.fail(w, r, catalog.ErrForbidden)
		return
	}
	c, err := s.loadAssistant(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !c.Enabled {
		writeError(w, http.StatusNotFound, "the AI assistant is not switched on (System → Settings → AI assistant)")
		return
	}
	var turn assistant.Turn
	if err := readJSON(r, &turn); err != nil {
		s.fail(w, r, err)
		return
	}
	if strings.TrimSpace(turn.Question) == "" {
		s.fail(w, r, &catalog.ValidationError{Message: "the question is empty"})
		return
	}
	if _, busy := assistantBusy.LoadOrStore(subject.UserID, true); busy {
		writeError(w, http.StatusTooManyRequests, "the assistant is still answering your previous question")
		return
	}
	defer assistantBusy.Delete(subject.UserID)

	model, err := s.assistantModel(c)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	user, _ := r.Context().Value(userKey{}).(store.User)
	who := assistant.User{Name: subject.Name, DisplayName: user.DisplayName, Admin: subject.Admin, Product: s.opts.ProductName,
		TemplateCreator: subject.TemplateCreator, CatalogCreator: subject.SKUCreator}
	if who.DisplayName == "" {
		who.DisplayName = subject.Name
	}
	// The whole question has a time budget; the server's normal 60 s write timeout is extended to cover it.
	budget := assistant.QuestionBudget(time.Duration(c.TimeoutSeconds) * time.Second)
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(budget + 15*time.Second))
	ctx, cancel := context.WithTimeout(r.Context(), budget)
	defer cancel()
	answer, err := assistant.Ask(ctx, model, who, s.selfCaller(r), assistantRoutesFor(subject), turn, time.Now())
	if err != nil {
		s.log.Warn("assistant", "user", subject.Name, "error", err)
		writeError(w, http.StatusBadGateway, "the AI model did not answer: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, answer)
}

// selfCaller calls this server's own API with the caller's credentials (session cookie or API key), so every
// tool goes through the same sign-in and permission checks as the user's own requests.
func (s *Server) selfCaller(r *http.Request) assistant.Caller {
	cookie, authorization, remote := r.Header.Get("Cookie"), r.Header.Get("Authorization"), r.RemoteAddr
	forwarded := r.Header.Get("X-Forwarded-For")
	return func(ctx context.Context, method, path string, body any) (int, []byte, error) {
		var reader io.Reader
		if body != nil {
			raw, err := json.Marshal(body)
			if err != nil {
				return 0, nil, err
			}
			reader = bytes.NewReader(raw)
		}
		// A fresh routing context: the outer request's chi state in ctx would make the router skip routing.
		inner := context.WithValue(ctx, chi.RouteCtxKey, nil)
		req, err := http.NewRequestWithContext(inner, method, "/api/v1"+path, reader)
		if err != nil {
			return 0, nil, err
		}
		req.RemoteAddr = remote
		for name, value := range map[string]string{"Cookie": cookie, "Authorization": authorization, "X-Forwarded-For": forwarded} {
			if value != "" {
				req.Header.Set(name, value)
			}
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(csrfHeader, "1")
		rec := httptest.NewRecorder()
		s.router.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes(), nil
	}
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return string(r)
}

// assistantHidden are routes the assistant never uses: sign-in, its own settings, anything that would put a secret
// into the chat (passwords, revealed outputs, new API keys, cluster and Git credentials, login provider secrets),
// and backups. The user does these on the pages themselves. Everything else it may use with the user's rights.
var assistantHidden = map[string]bool{
	"GET /config": true, "POST /auth/login": true, "GET /auth/oidc/start": true, "GET /auth/oidc/callback": true,
	"POST /auth/logout":    true,
	"POST /assistant/chat": true, "GET /admin/assistant": true, "PUT /admin/assistant": true, "POST /admin/assistant/test": true,
	"GET /admin/login": true, "PUT /admin/login": true, "POST /admin/login/test": true,
	"POST /me/api-keys": true, "POST /apps/{id}/reveal": true, "POST /admin/users/{id}/password": true,
	"POST /admin/clusters": true, "POST /admin/clusters/test": true, "PUT /admin/gitops": true,
	"GET /admin/backup": true, "POST /admin/backup/restore": true,
	"GET /docs/images/{name}": true, "GET /api-docs/openapi.json": true,
}

// assistantRoute is a route with who may call it.
type assistantRoute struct {
	assistant.Route
	access string
	onPage bool // in assistantHidden: listed, never callable
}

// assistantRoutesFor marks the routes this user may not use through the assistant: a role they lack, or a page they
// use themselves. The model sees them with the reason, so it can explain instead of searching or failing at Confirm.
func assistantRoutesFor(subject authz.Subject) []assistant.Route {
	out := make([]assistant.Route, 0, len(assistantRoutes()))
	for _, r := range assistantRoutes() {
		route := r.Route
		switch {
		case r.onPage:
			route.Blocked = "the user does this on its page in KubeBound; it involves a secret, sign-in or a backup"
		case r.access == accessAdmin && !subject.Admin:
			route.Blocked = "needs an admin"
		case r.access == accessTemplate && !subject.Admin && !subject.TemplateCreator:
			route.Blocked = "needs the template creator role (an admin can grant it)"
		case r.access == accessSKU && !subject.Admin && !subject.SKUCreator:
			route.Blocked = "needs the catalog item creator role (an admin can grant it)"
		case r.access == accessAuthor && !subject.Admin && !subject.TemplateCreator && !subject.SKUCreator:
			route.Blocked = "needs the template creator or catalog item creator role (an admin can grant it)"
		}
		out = append(out, route)
	}
	return out
}

// assistantRoutes is the API reference without the hidden routes, sorted (the same for every question).
var assistantRoutes = sync.OnceValue(func() []assistantRoute {
	var out []assistantRoute
	for key, doc := range apiDocs {
		if doc.CurlExtra != "" || doc.BrowserOnly || strings.HasPrefix(key, "POST /assistant") || strings.Contains(key, "/docs/images/") || strings.HasSuffix(key, "openapi.json") {
			continue // uploads, redirects, the chat itself and binary files are no use to the model
		}
		method, path, _ := strings.Cut(key, " ")
		out = append(out, assistantRoute{assistant.Route{Method: method, Path: path, Description: doc.Description + " Who may: " + doc.Access + ".", Body: doc.Body}, doc.Access, assistantHidden[key]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path+out[i].Method < out[j].Path+out[j].Method })
	return out
})
