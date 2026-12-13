package assistant

// General API tools: the assistant may read any documented route and prepare any documented change the user could
// make themselves, except the routes the server leaves out (login, secrets, backups; see httpapi/assistant.go).
// Changes are cards: KubeBound writes their text from the call itself, the browser sends them after Confirm.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// Route is one documented API route the assistant may use. Path is a pattern like /templates/{id}.
type Route struct {
	Method      string
	Path        string
	Description string
	Body        string // request body example
	// Blocked says why the user may not use this route through the assistant (a role they lack, or a page they
	// use themselves); empty = usable. Blocked routes are listed so the model can explain, never called.
	Blocked string
}

// readOnlyPosts change nothing: they check or preview, so api_read may call them.
var readOnlyPosts = map[string]bool{
	"POST /templates/check":            true,
	"POST /catalog/{id}/check":         true,
	"POST /catalog-items/{id}/preview": true,
	"POST /admin/lifecycle/preview":    true,
}

// dangerWords: a change whose last path part or description is one of these removes or stops something.
var dangerWords = map[string]bool{"delete": true, "remove": true, "reject": true, "unpublish": true, "disable": true,
	"cleanup": true, "merge": true, "transfer": true, "run": true}

func patternRegexp(p string) *regexp.Regexp {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, "{") {
			parts[i] = `[^/?#]+`
		} else {
			parts[i] = regexp.QuoteMeta(part)
		}
	}
	return regexp.MustCompile("^" + strings.Join(parts, "/") + "$")
}

// findRoute matches a concrete path (query allowed for GET) against the routes the assistant may use.
func (t *toolbox) findRoute(method, path string) (Route, string, bool) {
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = "GET"
	}
	clean := path
	if i := strings.IndexAny(clean, "?#"); i >= 0 {
		clean = clean[:i]
	}
	if !strings.HasPrefix(clean, "/") || strings.Contains(clean, "..") || strings.Contains(clean, "//") {
		return Route{}, method, false
	}
	if unescaped, err := url.PathUnescape(clean); err != nil || strings.Contains(unescaped, "..") {
		return Route{}, method, false
	}
	for _, r := range t.routes {
		if r.Method == method && patternRegexp(r.Path).MatchString(clean) {
			return r, method, r.Blocked == ""
		}
	}
	return Route{}, method, false
}

// notUsable explains why a call cannot be made.
func notUsable(route Route, method, path string) outcome {
	if route.Blocked != "" {
		return fail("%s %s: %s. Tell the user plainly; prepare nothing.", method, path, route.Blocked)
	}
	return fail("%s %s is not a route. Next: check the route list in your instructions or api_reference.", method, path)
}

// searchWords turns a search into words to match: plurals made singular, common verbs as methods.
var verbMethods = map[string]string{"list": "get", "show": "get", "read": "get", "create": "post", "add": "post",
	"new": "post", "change": "put", "update": "put", "edit": "put", "set": "put", "remove": "delete"}

func searchWords(search string) []string {
	var out []string
	for _, w := range strings.Fields(strings.ToLower(search)) {
		w = strings.Trim(w, ".,;:!?\"'`")
		if len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
			w = strings.TrimSuffix(w, "s")
		}
		if m, ok := verbMethods[w]; ok {
			out = append(out, m)
		}
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

// apiReference lists the routes whose method, path or description contain every search word.
func (t *toolbox) apiReference(search string) outcome {
	words := searchWords(search)
	type entry struct {
		Route       string `json:"route"`
		Description string `json:"description"`
		Body        string `json:"bodyExample,omitempty"`
		NotUsable   string `json:"notUsable,omitempty"`
		score       int
	}
	var found []entry
	for _, r := range t.routes {
		text := strings.ToLower(r.Method + " " + r.Path + " " + r.Description)
		score := 0
		for _, w := range words {
			if strings.Contains(text, w) {
				score++
			}
		}
		if score == 0 {
			continue
		}
		e := entry{Route: r.Method + " " + r.Path, Description: r.Description, NotUsable: r.Blocked, score: score}
		if r.Blocked == "" {
			e.Body = capText(r.Body, 1500)
		}
		found = append(found, e)
	}
	if len(found) == 0 {
		return fail("no route matches %q. Next: search with one plain word such as template, catalog item, app, quota, user, policy, cluster or setting.", search)
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].score > found[j].score })
	if len(found) > 8 { // the best matches only
		found = found[:8]
	}
	return outcome{result: capText(jsonText(found), 12000)}
}

// apiRead runs a GET (or a checking POST) for the model.
func (t *toolbox) apiRead(ctx context.Context, method, path string, body any) outcome {
	route, method, ok := t.findRoute(method, path)
	if !ok {
		return notUsable(route, method, path)
	}
	if method != "GET" && !readOnlyPosts[method+" "+route.Path] {
		return fail("%s %s changes something. Next: use propose_change so the user can confirm it.", method, path)
	}
	if method == "GET" {
		body = nil
	}
	status, data, err := t.call(ctx, method, path, body)
	return t.result(status, data, err, nil)
}

// proposeChange prepares any documented change as a card.
func (t *toolbox) proposeChange(ctx context.Context, method, path string, body any) outcome {
	route, method, ok := t.findRoute(method, path)
	if !ok {
		return notUsable(route, method, path)
	}
	if method == "GET" || readOnlyPosts[method+" "+route.Path] {
		return fail("%s %s changes nothing. Next: call it with api_read.", method, path)
	}
	if strings.Contains(path, "?") && method != "POST" {
		return fail("put the values in body, not in the path.")
	}
	if key := secretField(body); key != "" {
		return fail("the body has a secret field (%s). Secrets are never sent through the assistant. Next: tell the user to set it on the page themselves.", key)
	}
	if !bodyLooksDocumented(route.Body, body) {
		return fail("this body has none of the fields %s %s takes (one object, not a list read from elsewhere). Next: send the body in this shape: %s", method, route.Path, capText(route.Body, 1500))
	}
	if o := t.checkTemplate(ctx, route, body); o != nil {
		return *o
	}
	versionLine, o := t.checkItemVersion(ctx, route, body)
	if o != nil {
		return *o
	}
	card := &Card{ID: cardID(), Method: method, Path: path, Body: body}
	card.Title = firstSentence(route.Description)
	if versionLine != "" {
		card.Lines = append(card.Lines, versionLine)
	}
	if name := t.targetName(ctx, route.Path, path); name != "" {
		card.Title += " — " + name
	}
	last := strings.ToLower(path[strings.LastIndex(path, "/")+1:])
	firstWord := strings.ToLower(strings.Fields(route.Description + " x")[0])
	switch {
	case method == "DELETE" || last == "delete" || strings.HasPrefix(firstWord, "delet") || strings.HasPrefix(firstWord, "remov"):
		card.Danger = true
		card.Lines = append(card.Lines, "Warning: this deletes something and cannot be undone.")
	case dangerWords[last] || strings.HasPrefix(firstWord, "reject") || strings.HasPrefix(firstWord, "takes"):
		card.Danger = true
		card.Lines = append(card.Lines, "Warning: this removes, stops or takes away something people may be using.")
	}
	card.Lines = append(card.Lines, "Call: "+method+" "+path)
	card.Lines = append(card.Lines, summarizeBody(body)...)
	if body != nil {
		pretty, _ := json.MarshalIndent(body, "", "  ")
		card.Details = capText(string(pretty), 20000)
	}
	return outcome{result: "A confirm card is shown to the user: " + card.Title + ". Nothing changes until they press Confirm. Tell them briefly what it does.", card: card}
}

// bodyLooksDocumented: when the route documents an object body, the proposal must share at least one of its
// top-level fields. Catches a list or another route's shape sent by mistake; anything else is the API's to judge.
func bodyLooksDocumented(example string, body any) bool {
	var want map[string]any
	if json.Unmarshal([]byte(example), &want) != nil || len(want) == 0 {
		return true // no object example: nothing to compare
	}
	got, ok := body.(map[string]any)
	if !ok {
		return false
	}
	for key := range got {
		if _, ok := want[key]; ok {
			return true
		}
	}
	return false
}

// checkItemVersion: a catalog item names a template version. One that does not exist goes back to the model with
// the versions there are (a model once guessed "version 2" of a template that had only a draft v1); a draft gets a
// card line saying to publish the template first (publishing keeps the draft's number).
func (t *toolbox) checkItemVersion(ctx context.Context, route Route, body any) (string, *outcome) {
	if route.Method == "DELETE" || route.Path != "/catalog-items" && route.Path != "/catalog-items/{id}" {
		return "", nil
	}
	m, _ := body.(map[string]any)
	id, _ := m["templateId"].(string)
	want, ok := m["templateVersion"].(float64)
	if id == "" || !ok {
		return "", nil // the API reports what is missing
	}
	status, data, err := t.call(ctx, "GET", "/templates/"+id, nil)
	if err != nil || status != 200 {
		o := t.result(status, data, err, nil)
		return "", &o
	}
	var tpl struct {
		Name     string `json:"name"`
		Versions []struct {
			Version     int     `json:"version"`
			PublishedAt *string `json:"publishedAt"`
		} `json:"versions"`
	}
	json.Unmarshal(data, &tpl) //nolint:errcheck // shape checked by the API
	var have []string
	for _, v := range tpl.Versions {
		state := "published"
		if v.PublishedAt == nil {
			state = "draft"
		}
		if float64(v.Version) == want {
			if v.PublishedAt == nil {
				return fmt.Sprintf("Version %d of template %s is a draft: publish the template first (confirm its publish card before this one).", v.Version, tpl.Name), nil
			}
			return "", nil
		}
		have = append(have, fmt.Sprintf("%d (%s)", v.Version, state))
	}
	o := fail("template %s has no version %d; its versions: %s. Publishing a draft keeps its number. Next: use one of these versions in templateVersion (propose publishing the draft first if it is one).",
		tpl.Name, int(want), strings.Join(have, ", "))
	return "", &o
}

// checkTemplate runs a template proposal through POST /templates/check (what the editor runs before saving), so the
// user never gets a card for a template KubeBound would refuse or save empty. Problems go back to the model with the
// documented body shape.
func (t *toolbox) checkTemplate(ctx context.Context, route Route, body any) *outcome {
	if route.Path != "/templates" && route.Path != "/templates/{id}" || route.Method == "DELETE" {
		return nil
	}
	shape := "Next: send the body in this shape: " + capText(route.Body, 1500)
	m, _ := body.(map[string]any)
	spec, ok := m["spec"].(map[string]any)
	if !ok {
		o := fail("the template body needs a \"spec\" object (engine, namespace, files as a list of {name, content}). %s", shape)
		return &o
	}
	status, data, err := t.call(ctx, "POST", "/templates/check", map[string]any{"spec": spec})
	if err != nil || status != 200 {
		o := t.result(status, data, err, nil)
		return &o
	}
	var check struct {
		Problems string `json:"problems"`
		Objects  int    `json:"objects"`
	}
	json.Unmarshal(data, &check) //nolint:errcheck // shape checked by the API
	if check.Problems != "" || check.Objects == 0 {
		problems := check.Problems
		if problems == "" {
			problems = "it renders no Kubernetes objects"
		}
		o := fail("KubeBound's template check found problems, so no card was made:\n%s\n%s", capText(problems, 3000), shape)
		return &o
	}
	return nil
}

// targetName looks up the name of the object a path points at (e.g. /templates/{id}/publish → the template).
func (t *toolbox) targetName(ctx context.Context, pattern, path string) string {
	pp, cp := strings.Split(pattern, "/"), strings.Split(path, "/")
	for i, part := range pp {
		if !strings.HasPrefix(part, "{") || i >= len(cp) {
			continue
		}
		base := strings.Join(cp[:i+1], "/")
		if _, _, ok := t.findRoute("GET", base); !ok {
			return ""
		}
		status, data, err := t.call(ctx, "GET", base, nil)
		if err != nil || status != 200 {
			return ""
		}
		var obj map[string]any
		if json.Unmarshal(data, &obj) != nil {
			return ""
		}
		for _, key := range []string{"displayName", "name", "username"} {
			if s, ok := obj[key].(string); ok && s != "" {
				return oneLine(s, 80)
			}
		}
		return ""
	}
	return ""
}

// summarizeBody turns a body into a few short lines (the full JSON is in the card's details).
func summarizeBody(body any) []string {
	m, ok := body.(map[string]any)
	if !ok {
		if body == nil {
			return nil
		}
		return []string{"Body: " + capText(jsonText(body), 160)}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var lines []string
	for _, k := range keys {
		if spec, ok := m[k].(map[string]any); ok && k == "spec" { // templates and catalog items: one line per part
			for _, line := range summarizeBody(spec) {
				lines = append(lines, "spec."+line)
			}
			continue
		}
		lines = append(lines, k+": "+shortValue(k, m[k]))
		if len(lines) == 12 {
			lines = append(lines, fmt.Sprintf("… %d more fields (see details)", len(keys)-12))
			break
		}
	}
	return lines
}

func shortValue(key string, v any) string {
	switch x := v.(type) {
	case string:
		if n := strings.Count(x, "\n"); n > 0 {
			return fmt.Sprintf("%d lines", n+1)
		}
		return capText(x, 100)
	case map[string]any:
		if key == "files" { // template files: names and sizes
			names := make([]string, 0, len(x))
			for name, text := range x {
				s, _ := text.(string)
				names = append(names, fmt.Sprintf("%s (%d lines)", name, strings.Count(s, "\n")+1))
			}
			sort.Strings(names)
			return strings.Join(names, ", ")
		}
		return capText(jsonText(x), 120)
	case []any:
		if key == "files" { // template files: [{name, content}]
			names := make([]string, 0, len(x))
			for _, f := range x {
				file, _ := f.(map[string]any)
				name, _ := file["name"].(string)
				content, _ := file["content"].(string)
				names = append(names, fmt.Sprintf("%s (%d lines)", name, strings.Count(content, "\n")+1))
			}
			return strings.Join(names, ", ")
		}
		text := jsonText(x)
		if len(text) <= 120 {
			return text
		}
		return fmt.Sprintf("%d entries", len(x))
	case nil:
		return "(empty)"
	}
	return fmt.Sprint(v)
}

// secretField finds a field that carries a secret (outside template files, whose names and text are not secrets).
func secretField(v any) string {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if k == "files" || k == "values" {
				continue
			}
			if secretKey.MatchString(k) && val != nil && val != "" && val != false {
				return k
			}
			if found := secretField(val); found != "" {
				return found
			}
		}
	case []any:
		for _, val := range x {
			if found := secretField(val); found != "" {
				return found
			}
		}
	}
	return ""
}

// routeIndex is the compact list of routes for the system prompt: usable ones, then the others with the reason.
func routeIndex(routes []Route) string {
	var usable []string
	blocked := map[string][]string{}
	var reasons []string
	for _, r := range routes {
		if r.Blocked == "" {
			usable = append(usable, r.Method+" "+r.Path+" — "+capText(firstSentence(r.Description), 70))
			continue
		}
		if _, seen := blocked[r.Blocked]; !seen {
			reasons = append(reasons, r.Blocked)
		}
		blocked[r.Blocked] = append(blocked[r.Blocked], r.Method+" "+r.Path)
	}
	var b strings.Builder
	b.WriteString("Routes you can use (api_read for GET and checks, propose_change for the rest):\n" + strings.Join(usable, "\n") + "\n")
	for _, reason := range reasons {
		b.WriteString("Not for you (" + reason + "): " + strings.Join(blocked[reason], ", ") + ".\n")
	}
	return b.String()
}

func firstSentence(s string) string {
	for _, sep := range []string{". ", "; ", " (", ": "} {
		if i := strings.Index(s, sep); i > 0 {
			s = s[:i]
		}
	}
	return strings.TrimSuffix(oneLine(s, 120), ".")
}
