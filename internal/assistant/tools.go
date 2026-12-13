package assistant

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Caller calls KubeBound's own API (path below /api/v1) with the asking user's credentials.
type Caller func(ctx context.Context, method, path string, body any) (status int, data []byte, err error)

// Card is a prepared change. KubeBound writes its text from the call itself (not from the model's words); the
// browser sends the call only when the user presses Confirm.
type Card struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Lines  []string `json:"lines"`
	Method string   `json:"method"`
	Path   string   `json:"path"` // below /api/v1
	Body   any      `json:"body,omitempty"`
	Danger bool     `json:"danger"` // red Confirm and a warning line: deletes, removals, rejections
	// Details is the full body as indented JSON, shown on request in the card.
	Details string `json:"details,omitempty"`
}

// Question is a question with option buttons (ask_user).
type Question struct {
	Text    string   `json:"text"`
	Options []string `json:"options"`
}

// toolbox runs tools for one user.
type toolbox struct {
	call   Caller
	admin  bool
	now    func() time.Time
	routes []Route // API routes the assistant may use (general tools)
}

var (
	idPattern      = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	appNamePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,51}[a-z0-9])?$`)
)

// definitions lists the tools this user gets (admin tools only for admins).
func (t *toolbox) definitions() []ToolDef {
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	obj := func(props map[string]any, required ...string) map[string]any {
		return map[string]any{"type": "object", "properties": props, "required": orEmptyList(required)}
	}
	defs := []ToolDef{
		tool("list_catalog", "List the catalog items the user may deploy (id, name, what it is, whether it needs approval, lifetime).", obj(map[string]any{})),
		tool("get_catalog_item", "One catalog item with its form fields: variable names, allowed option values, defaults.", obj(map[string]any{"item_id": str("catalog item id from list_catalog")}, "item_id")),
		tool("check_deploy", "Check answers for a deploy without deploying: invalid fields, what it creates, quota use, whether approval is needed.",
			obj(map[string]any{"item_id": str("catalog item id"), "name": str("app name (optional)"), "answers": map[string]any{"type": "object", "description": "variable → option value (not label)"}}, "item_id")),
		tool("propose_deploy", "Prepare a deploy for the user to confirm. Fill every answer with option values from get_catalog_item.",
			obj(map[string]any{"item_id": str("catalog item id"), "name": str("app name: lowercase letters, digits, dashes; empty = generated"), "answers": map[string]any{"type": "object", "description": "variable → option value"}}, "item_id")),
		tool("list_my_apps", "List the apps the user can see: name, item, state, health, expiry, owner.", obj(map[string]any{})),
		tool("get_app", "One app: state, problem, health, URLs and outputs (secrets hidden), expiry, what the user may do.", obj(map[string]any{"app_id": str("app id from list_my_apps, or the exact app name")}, "app_id")),
		tool("get_app_events", "Recent Kubernetes events of an app (newest first). Use to explain why it is not starting.", obj(map[string]any{"app_id": str("app id or exact app name")}, "app_id")),
		tool("get_app_logs", "Last log lines of the app's first pod (or the given pod).", obj(map[string]any{"app_id": str("app id or exact app name"), "pod": str("pod name (optional)")}, "app_id")),
		tool("propose_app_action", "Prepare a change to an app for the user to confirm: delete, disable, enable, or extend by days.",
			obj(map[string]any{"app_id": str("app id or exact app name"), "action": map[string]any{"type": "string", "enum": []string{"delete", "disable", "enable", "extend"}},
				"delete_volumes": map[string]any{"type": "boolean", "description": "delete: also delete the volumes and their data. Only true when the user explicitly asks to delete the data; default false keeps them."},
				"days":           map[string]any{"type": "integer", "description": "extend: days from now"}}, "app_id", "action")),
		tool("list_approvals", "Requests waiting for the user's decision, and the user's own requests.", obj(map[string]any{})),
		tool("propose_decision", "Prepare approving or rejecting a waiting request for the user to confirm. Rejecting needs a comment.",
			obj(map[string]any{"app_id": str("request (app) id from list_approvals"), "decision": map[string]any{"type": "string", "enum": []string{"approve", "reject"}}, "comment": str("shown to the requester")}, "app_id", "decision")),
		tool("api_reference", "Search KubeBound's API reference: routes, what they do, who may call them, request body examples. Use it for anything the other tools do not cover: templates, catalog items, grants, quotas, lifecycle policies, users, roles, clusters, settings, Helm charts, docs pages.",
			obj(map[string]any{"search": str("plain words, e.g. 'template', 'catalog item publish', 'quota'")}, "search")),
		tool("api_read", "Call a reading route (GET, or a checking POST such as POST /templates/check or POST /catalog-items/{id}/preview) and get its answer. Docs pages: GET /docs/pages/<slug> (templates, placeholders, form-creator, helm, item-settings, limits, …).",
			obj(map[string]any{"method": map[string]any{"type": "string", "enum": []string{"GET", "POST"}}, "path": str("path below /api/v1 with real ids, e.g. /templates/<id>"), "body": map[string]any{"type": "object", "description": "body for a checking POST"}}, "path")),
		tool("propose_change", "Prepare any change for the user to confirm: create, change, publish, delete templates, catalog items, grants, quotas, policies, users, roles, settings… Use a route and body from api_reference; ids only from tool results. KubeBound shows a card; nothing changes until the user presses Confirm.",
			obj(map[string]any{"method": map[string]any{"type": "string", "enum": []string{"POST", "PUT", "DELETE"}}, "path": str("path below /api/v1 with real ids"), "body": map[string]any{"type": "object", "description": "request body as in the reference (omit for DELETE)"}}, "method", "path")),
		tool("ask_user", "Ask the user one question with 2-5 short answer buttons, when a choice is needed (e.g. which item or size).",
			obj(map[string]any{"question": str("the question"), "options": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}}, "question", "options")),
	}
	if t.admin {
		defs = append(defs, tool("get_overview", "Admins: what needs attention (unhealthy, stuck or expiring apps, waiting requests, unreachable clusters) and counts.", obj(map[string]any{})))
	}
	return defs
}

func tool(name, desc string, params map[string]any) ToolDef {
	var d ToolDef
	d.Type = "function"
	d.Function.Name, d.Function.Description, d.Function.Parameters = name, desc, params
	return d
}

func orEmptyList(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// outcome of one tool call.
type outcome struct {
	result   string // JSON or text given back to the model
	card     *Card
	question *Question
}

type toolArgs struct {
	ItemID        string         `json:"item_id"`
	AppID         string         `json:"app_id"`
	Name          string         `json:"name"`
	Answers       map[string]any `json:"answers"`
	Pod           string         `json:"pod"`
	Action        string         `json:"action"`
	Days          int            `json:"days"`
	DeleteVolumes bool           `json:"delete_volumes"`
	Decision      string         `json:"decision"`
	Comment       string         `json:"comment"`
	Question      string         `json:"question"`
	Options       []string       `json:"options"`
	Search        string         `json:"search"`
	Method        string         `json:"method"`
	Path          string         `json:"path"`
	Body          any            `json:"body"`
}

// run executes one tool. Mistakes come back to the model as text starting with "Error:" and a next step.
func (t *toolbox) run(ctx context.Context, name, rawArgs string) outcome {
	var a toolArgs
	if strings.TrimSpace(rawArgs) != "" {
		if err := json.Unmarshal([]byte(rawArgs), &a); err != nil {
			return fail("the arguments are not valid JSON (%v). Next: call %s again with a JSON object.", err, name)
		}
	}
	needID := func(id, what, from string) *outcome {
		if !idPattern.MatchString(id) {
			o := fail("%q is not a %s id. Next: get the id from %s; never make one up.", id, what, from)
			return &o
		}
		return nil
	}
	switch name {
	case "list_catalog":
		return t.get(ctx, "/catalog", func(v any) any {
			return pickEach(v, "id", "displayName", "description", "category", "needsApproval", "ttl")
		})
	case "get_catalog_item":
		if o := needID(a.ItemID, "catalog item", "list_catalog"); o != nil {
			return *o
		}
		return t.get(ctx, "/catalog/"+a.ItemID, func(v any) any {
			return pick(v, "id", "displayName", "description", "needsApproval", "ttl", "approvers", "fields")
		})
	case "check_deploy":
		if o := needID(a.ItemID, "catalog item", "list_catalog"); o != nil {
			return *o
		}
		status, data, err := t.call(ctx, "POST", "/catalog/"+a.ItemID+"/check", map[string]any{"name": a.Name, "answers": nonNil(a.Answers)})
		return t.result(status, data, err, func(v any) any {
			return pick(v, "ok", "fields", "message", "needsApproval", "approvers", "quota", "clusterError")
		})
	case "propose_deploy":
		if o := needID(a.ItemID, "catalog item", "list_catalog"); o != nil {
			return *o
		}
		return t.proposeDeploy(ctx, a)
	case "list_my_apps":
		return t.get(ctx, "/apps", func(v any) any {
			return pickEach(v, "id", "name", "catalogItemDisplayName", "state", "message", "health", "expiresAt", "ownerName", "cluster")
		})
	case "get_app":
		if o := t.resolveApp(ctx, &a); o != nil {
			return *o
		}
		return t.get(ctx, "/apps/"+a.AppID, func(v any) any {
			return pick(v, "id", "name", "catalogItemDisplayName", "state", "message", "health", "expiresAt", "ownerName", "cluster", "namespace", "answers", "outputs", "can", "lifecycle", "decisionComment")
		})
	case "get_app_events":
		if o := t.resolveApp(ctx, &a); o != nil {
			return *o
		}
		return t.get(ctx, "/apps/"+a.AppID+"/events", func(v any) any { return firstN(v, 20) })
	case "get_app_logs":
		if o := t.resolveApp(ctx, &a); o != nil {
			return *o
		}
		path := "/apps/" + a.AppID + "/logs"
		if a.Pod != "" {
			path += "?pod=" + url.QueryEscape(a.Pod)
		}
		return t.get(ctx, path, func(v any) any { return tailLogs(v, 60) })
	case "propose_app_action":
		if o := t.resolveApp(ctx, &a); o != nil {
			return *o
		}
		return t.proposeAppAction(ctx, a)
	case "list_approvals":
		return t.get(ctx, "/approvals", func(v any) any { return v })
	case "propose_decision":
		if o := needID(a.AppID, "request", "list_approvals"); o != nil {
			return *o
		}
		return t.proposeDecision(ctx, a)
	case "api_reference":
		return t.apiReference(a.Search)
	case "api_read":
		return t.apiRead(ctx, a.Method, a.Path, a.Body)
	case "propose_change":
		return t.proposeChange(ctx, a.Method, a.Path, a.Body)
	case "ask_user":
		if strings.TrimSpace(a.Question) == "" || len(a.Options) < 2 || len(a.Options) > 5 {
			return fail("ask_user needs a question and 2-5 options.")
		}
		return outcome{result: "The question is shown to the user; their answer comes as the next message.", question: &Question{Text: a.Question, Options: a.Options}}
	case "get_overview":
		if !t.admin {
			return fail("get_overview is for admins only.")
		}
		return t.get(ctx, "/admin/overview", func(v any) any { return dropKeys(v, "inventory", "footprint", "answers", "grants") })
	}
	return fail("there is no tool %q. Next: use one of the listed tools.", name)
}

// resolveApp accepts an app id or an exact app name (models often pass the name) and sets a.AppID to the id.
// A name is looked up in the user's own app list, so it finds only apps the user may see.
func (t *toolbox) resolveApp(ctx context.Context, a *toolArgs) *outcome {
	if idPattern.MatchString(a.AppID) {
		return nil
	}
	notFound := fail("no app named %q (and it is not an app id). Next: call list_my_apps and use an id from it; never make one up.", a.AppID)
	if !appNamePattern.MatchString(a.AppID) {
		return &notFound
	}
	status, data, err := t.call(ctx, "GET", "/apps", nil)
	if err != nil || status != 200 {
		o := t.result(status, data, err, nil)
		return &o
	}
	var apps []struct{ ID, Name string }
	json.Unmarshal(data, &apps) //nolint:errcheck
	for _, app := range apps {
		if app.Name == a.AppID {
			a.AppID = app.ID
			return nil
		}
	}
	return &notFound
}

func (t *toolbox) proposeDeploy(ctx context.Context, a toolArgs) outcome {
	if a.Name != "" && !appNamePattern.MatchString(a.Name) {
		return fail("app name %q is not allowed: lowercase letters, digits and dashes, starting and ending with a letter or digit. Next: pick another name or leave it empty.", a.Name)
	}
	status, data, err := t.call(ctx, "GET", "/catalog/"+a.ItemID, nil)
	if err != nil || status != 200 {
		return t.result(status, data, err, nil)
	}
	var item struct {
		DisplayName string `json:"displayName"`
		Fields      []struct {
			Variable, Label string
			Options         []struct {
				Label string `json:"label"`
				Value any    `json:"value"`
			}
		} `json:"fields"`
	}
	json.Unmarshal(data, &item) //nolint:errcheck // shape checked by the API
	body := map[string]any{"name": a.Name, "answers": nonNil(a.Answers)}
	status, data, err = t.call(ctx, "POST", "/catalog/"+a.ItemID+"/check", body)
	if err != nil || status != 200 {
		return t.result(status, data, err, nil)
	}
	var check struct {
		OK            bool              `json:"ok"`
		Fields        map[string]string `json:"fields"`
		NeedsApproval bool              `json:"needsApproval"`
		Approvers     []string          `json:"approvers"`
		Quota         struct {
			Lines []struct {
				Resource, Used, Limit string
				Over                  bool
			} `json:"lines"`
		} `json:"quota"`
		ClusterError string `json:"clusterError"`
	}
	json.Unmarshal(data, &check) //nolint:errcheck
	if !check.OK {
		return fail("the answers are not valid: %s. Next: fix them with values from get_catalog_item (or ask the user).", jsonText(check.Fields))
	}
	card := &Card{ID: cardID(), Method: "POST", Path: "/catalog/" + a.ItemID + "/deploy", Body: body}
	name := a.Name
	if name == "" {
		name = "a generated name"
	}
	card.Title = fmt.Sprintf("Deploy %s as %s", item.DisplayName, name)
	if check.NeedsApproval {
		card.Title = fmt.Sprintf("Request %s as %s", item.DisplayName, name)
		card.Lines = append(card.Lines, "Needs approval by "+strings.Join(check.Approvers, ", "))
	}
	for _, f := range item.Fields {
		value, ok := a.Answers[f.Variable]
		if !ok {
			continue
		}
		shown := fmt.Sprint(value)
		for _, o := range f.Options {
			if fmt.Sprint(o.Value) == shown {
				shown = o.Label
			}
		}
		card.Lines = append(card.Lines, fmt.Sprintf("%s: %s", f.Label, shown))
	}
	for _, q := range check.Quota.Lines {
		if q.Over {
			card.Lines = append(card.Lines, fmt.Sprintf("Over quota: %s %s of %s (the deploy will be refused)", q.Resource, q.Used, q.Limit))
		}
	}
	if check.ClusterError != "" {
		card.Lines = append(card.Lines, "Cluster problem: "+check.ClusterError)
	}
	return outcome{result: "A confirm card is shown to the user: " + card.Title + ". Nothing is deployed until they press Confirm. Tell them briefly.", card: card}
}

func (t *toolbox) proposeAppAction(ctx context.Context, a toolArgs) outcome {
	status, data, err := t.call(ctx, "GET", "/apps/"+a.AppID, nil)
	if err != nil || status != 200 {
		return t.result(status, data, err, nil)
	}
	var app struct {
		Name string          `json:"name"`
		Can  map[string]bool `json:"can"`
	}
	json.Unmarshal(data, &app) //nolint:errcheck
	card := &Card{ID: cardID(), Method: "POST"}
	switch a.Action {
	case "delete":
		withVolumes := a.DeleteVolumes
		card.Path, card.Body, card.Danger = "/apps/"+a.AppID+"/delete", map[string]bool{"deleteVolumes": withVolumes}, true
		card.Title = "Delete app " + app.Name
		if withVolumes {
			card.Lines = []string{"Its volumes and their data are deleted too. This cannot be undone."}
		} else {
			card.Lines = []string{"Volumes are kept (state Retained) until they are cleaned up."}
		}
	case "disable", "enable":
		card.Path, card.Title = "/apps/"+a.AppID+"/"+a.Action, strings.ToUpper(a.Action[:1])+a.Action[1:]+" app "+app.Name
		if a.Action == "disable" {
			card.Lines = []string{"Scales it to zero; data stays. Enable brings it back."}
		}
	case "extend":
		if a.Days < 1 || a.Days > 3650 {
			return fail("extend needs days between 1 and 3650. Next: ask the user how many days.")
		}
		until := t.now().UTC().Add(time.Duration(a.Days) * 24 * time.Hour).Truncate(time.Minute)
		card.Path, card.Body = "/apps/"+a.AppID+"/extend", map[string]string{"until": until.Format(time.RFC3339)}
		card.Title = fmt.Sprintf("Extend app %s by %d days", app.Name, a.Days)
		card.Lines = []string{"New expiry: " + until.Format("2 Jan 2006 15:04 UTC") + " (limited by the item's maximum lifetime)"}
	default:
		return fail("unknown action %q. Next: use delete (with delete_volumes true only if the user asked to delete the data), disable, enable or extend.", a.Action)
	}
	return outcome{result: "A confirm card is shown to the user: " + card.Title + ". Nothing changes until they press Confirm. Tell them briefly.", card: card}
}

func (t *toolbox) proposeDecision(ctx context.Context, a toolArgs) outcome {
	if a.Decision == "reject" && strings.TrimSpace(a.Comment) == "" {
		return fail("rejecting needs a comment for the requester. Next: ask the user for the reason.")
	}
	if a.Decision != "approve" && a.Decision != "reject" {
		return fail("decision must be approve or reject.")
	}
	status, data, err := t.call(ctx, "GET", "/apps/"+a.AppID, nil)
	if err != nil || status != 200 {
		return t.result(status, data, err, nil)
	}
	var app struct {
		Name           string `json:"name"`
		SKUDisplayName string `json:"catalogItemDisplayName"`
		OwnerName      string `json:"ownerName"`
	}
	json.Unmarshal(data, &app) //nolint:errcheck
	card := &Card{ID: cardID(), Method: "POST", Path: "/apps/" + a.AppID + "/" + a.Decision, Body: map[string]string{"comment": a.Comment}, Danger: a.Decision == "reject"}
	card.Title = fmt.Sprintf("%s %s's request for %s (%s)", map[string]string{"approve": "Approve", "reject": "Reject"}[a.Decision], app.OwnerName, app.SKUDisplayName, app.Name)
	if a.Comment != "" {
		card.Lines = []string{"Comment: " + a.Comment}
	}
	return outcome{result: "A confirm card is shown to the user: " + card.Title + ". Tell them briefly.", card: card}
}

// get calls a GET path and shapes the answer for the model.
func (t *toolbox) get(ctx context.Context, path string, shape func(any) any) outcome {
	status, data, err := t.call(ctx, "GET", path, nil)
	return t.result(status, data, err, shape)
}

// result turns an API answer into tool output: errors in plain words, data shaped, secrets hidden, length capped.
func (t *toolbox) result(status int, data []byte, err error, shape func(any) any) outcome {
	if err != nil {
		return fail("KubeBound could not be called: %v", err)
	}
	var v any
	if json.Unmarshal(data, &v) != nil {
		v = string(data)
	}
	switch {
	case status == 403:
		return fail("the user is not allowed to do this (403). Tell them; do not try another way.")
	case status == 404:
		return fail("not found (404): the id is wrong or the user may not see it. Next: list again and use an id from the list.")
	case status >= 400:
		msg := ""
		if m, ok := v.(map[string]any); ok { // KubeBound errors: {"message": …, "fields": {field: problem}}
			msg = fmt.Sprint(m["message"])
			if fields, ok := m["fields"].(map[string]any); ok && len(fields) > 0 {
				msg += " " + jsonText(fields)
			}
		}
		return fail("KubeBound answered %d: %s", status, msg)
	}
	if shape != nil {
		v = shape(v)
	}
	return outcome{result: capText(jsonText(hideSecrets(v)), 12000)}
}

func fail(format string, args ...any) outcome {
	return outcome{result: "Error: " + fmt.Sprintf(format, args...)}
}

// secretKey matches field names whose values are never given to the model.
var secretKey = regexp.MustCompile(`(?i)(password|passwd|secret|token|api[-_]?key|private|kubeconfig|credential|clientkey|cert)`)

// logSecret matches "password=…" style pairs in log lines.
var logSecret = regexp.MustCompile(`(?i)((?:password|passwd|secret|token|api[-_]?key)\s*[=:]\s*)\S+`)

// hideSecrets drops secret-looking fields and hides sensitive outputs ({"label", "value", "sensitive": true}).
func hideSecrets(v any) any {
	switch x := v.(type) {
	case map[string]any:
		if sensitive, _ := x["sensitive"].(bool); sensitive {
			if _, has := x["value"]; has {
				out := map[string]any{}
				for k, val := range x {
					out[k] = val
				}
				out["value"] = "(hidden: the user can show it on the app page with Reveal)"
				return out
			}
		}
		out := map[string]any{}
		for k, val := range x {
			if k == "files" || k == "values" { // template files and Helm values: placeholders, not secrets; kept exact so edits do not lose them
				out[k] = val
				continue
			}
			if secretKey.MatchString(k) {
				continue
			}
			out[k] = hideSecrets(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = hideSecrets(x[i])
		}
		return out
	case string:
		return logSecret.ReplaceAllString(x, "${1}(hidden)")
	}
	return v
}

func pick(v any, keys ...string) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{}
	for _, k := range keys {
		if val, ok := m[k]; ok && val != nil {
			out[k] = val
		}
	}
	return out
}

func pickEach(v any, keys ...string) any {
	list, ok := v.([]any)
	if !ok {
		return v
	}
	out := make([]any, len(list))
	for i := range list {
		out[i] = pick(list[i], keys...)
	}
	return out
}

func dropKeys(v any, keys ...string) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, val := range x {
			skip := false
			for _, d := range keys {
				skip = skip || k == d
			}
			if !skip {
				out[k] = dropKeys(val, keys...)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = dropKeys(x[i], keys...)
		}
		return out
	}
	return v
}

func firstN(v any, n int) any {
	if list, ok := v.([]any); ok && len(list) > n {
		return list[:n]
	}
	return v
}

// tailLogs keeps the last n lines of a {"lines": [...]} or {"log": "..."} answer.
func tailLogs(v any, n int) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	for _, key := range []string{"lines", "log", "logs"} {
		switch x := m[key].(type) {
		case []any:
			if len(x) > n {
				m[key] = x[len(x)-n:]
			}
		case string:
			lines := strings.Split(x, "\n")
			if len(lines) > n {
				m[key] = strings.Join(lines[len(lines)-n:], "\n")
			}
		}
	}
	return m
}

func nonNil(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func jsonText(v any) string {
	if m, ok := v.(map[string]string); ok { // stable order for messages
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = k + ": " + m[k]
		}
		return strings.Join(parts, "; ")
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func capText(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[:limit] + "… (cut: ask for one item for details)"
}

func cardID() string {
	b := make([]byte, 6)
	rand.Read(b) //nolint:errcheck // never fails
	return hex.EncodeToString(b)
}
