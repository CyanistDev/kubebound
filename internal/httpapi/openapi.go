package httpapi

// API reference: an OpenAPI 3 description built from the real route table
// (so it lists every endpoint) and the texts and examples in apidocs.go.
// The UI (Guides → API) reads the x-kubebound-* fields for its examples.

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// apiRoutes lists "METHOD /path" for every /api/v1 route (path without /api/v1).
func apiRoutes(router chi.Router) ([]string, error) {
	var routes []string
	err := chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(route, "/api/v1/") {
			routes = append(routes, method+" "+strings.TrimPrefix(route, "/api/v1"))
		}
		return nil
	})
	return routes, err
}

// firstSentence is the summary shown in lists.
func firstSentence(s string) string {
	if i := strings.Index(s, ". "); i > 0 {
		return s[:i+1]
	}
	return s
}

// example turns an example text into JSON when it is valid JSON, otherwise keeps the text.
func example(text string) any {
	var v any
	if json.Unmarshal([]byte(text), &v) == nil {
		return v
	}
	return text
}

func (s *Server) openAPI(w http.ResponseWriter, r *http.Request) {
	routes, err := apiRoutes(s.router)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	paths := map[string]map[string]any{}
	for _, route := range routes {
		method, path, _ := strings.Cut(route, " ")
		doc := apiDocs[route]
		parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
		tag := parts[0]
		if (tag == "admin" || tag == "me") && len(parts) > 1 {
			tag += "/" + parts[1]
		}
		var params []map[string]any
		for _, p := range parts {
			if strings.HasPrefix(p, "{") {
				params = append(params, map[string]any{"name": strings.Trim(p, "{}"), "in": "path", "required": true, "schema": map[string]string{"type": "string"}})
			}
		}
		for _, q := range doc.Query {
			params = append(params, map[string]any{"name": q.Name, "in": "query", "description": q.Description, "schema": map[string]string{"type": "string"}})
		}
		status := doc.Status
		if status == 0 {
			status = http.StatusOK
		}
		response := map[string]any{"description": http.StatusText(status)}
		if doc.Response != "" {
			response["content"] = map[string]any{"application/json": map[string]any{"example": example(doc.Response)}}
		}
		op := map[string]any{
			"summary":     firstSentence(doc.Description),
			"description": doc.Description + "\n\nWho may call it: " + doc.Access + ".",
			"tags":        []string{tag},
			"responses":   map[string]any{itoa(status): response},
			"security":    []map[string][]string{{"apiKey": {}}, {"session": {}}},

			"x-kubebound-access":        doc.Access,
			"x-kubebound-status":        status,
			"x-kubebound-example-query": doc.ExampleQuery,
			"x-kubebound-curl-extra":    doc.CurlExtra,
			"x-kubebound-session-only":  doc.SessionOnly,
			"x-kubebound-browser-only":  doc.BrowserOnly,
		}
		if doc.Access == accessPublic || doc.BrowserOnly {
			op["security"] = []map[string][]string{}
		}
		if params != nil {
			op["parameters"] = params
		}
		if doc.Body != "" {
			op["requestBody"] = map[string]any{"content": map[string]any{"application/json": map[string]any{"example": example(doc.Body)}}}
			op["x-kubebound-body"] = doc.Body
		}
		if doc.Response != "" {
			op["x-kubebound-response"] = doc.Response
		}
		if paths[path] == nil {
			paths[path] = map[string]any{}
		}
		paths[path][strings.ToLower(method)] = op
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"openapi": "3.0.3",
		"info": map[string]string{"title": "KubeBound API", "version": s.opts.Version,
			"description": "Every endpoint the web UI uses. Authenticate with an API key: Authorization: Bearer kb_… . " +
				"A key has its user's rights; read-only keys may only use GET. Requests with a body send JSON (Content-Type: application/json)."},
		"servers": []map[string]string{{"url": strings.TrimSuffix(s.opts.BaseURL, "/") + "/api/v1"}},
		"components": map[string]any{"securitySchemes": map[string]any{
			"apiKey":  map[string]string{"type": "http", "scheme": "bearer"},
			"session": map[string]string{"type": "apiKey", "in": "cookie", "name": "kubebound_session"},
		}},
		"paths": paths,
	})
}
