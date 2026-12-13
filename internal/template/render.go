package template

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"kubebound/internal/placeholder"
)

// Builtins are the values available as app.*, user.*, cluster.* and catalogItem.*.
type Builtins struct {
	AppID       string
	AppName     string
	UserName    string
	UserEmail   string
	ClusterName string
	SKUName     string
	// AppDomain (cluster's app URL domain, "" = none) and AppScheme (http/https)
	// give ${{ app.host }} = <namespace>.<AppDomain> and ${{ app.url }}.
	AppDomain string
	AppScheme string
	// OpenShift gives ${{ cluster.openshift }}: true on OpenShift, which assigns user and group IDs itself.
	OpenShift bool
}

func (b Builtins) toMap() map[string]map[string]any {
	return map[string]map[string]any{
		"app":         {"id": b.AppID, "name": b.AppName, "namespace": "", "host": "", "url": ""},
		"user":        {"name": b.UserName, "email": b.UserEmail},
		"cluster":     {"name": b.ClusterName, "openshift": b.OpenShift},
		"catalogItem": {"name": b.SKUName},
	}
}

// Input is everything needed to render one App.
type Input struct {
	Template  Template
	Form      Form
	Answers   map[string]any         // what the user entered (option values, not labels)
	Stored    map[string]StoredValue // random values from earlier renders of this App; nil for a new App
	Builtins  Builtins
	Charsets  map[string]string // admin-defined charsets
	NameTaken NameTaken         // needed when a random field uses unique
}

// Result is a rendered App.
type Result struct {
	Namespace  string
	Manifests  string // EngineManifests
	HelmValues string // EngineHelm: extra values file for the chart
	Vars       map[string]any
	Outputs    []RenderedOutput
	Randoms    map[string]StoredValue // every random value used; save these with the App
	Changed    []string               // random keys whose settings changed (old value kept)
}

// RenderedOutput is one line on the app page.
type RenderedOutput struct {
	Label     string `json:"label"`
	Value     string `json:"value"`
	Sensitive bool   `json:"sensitive"`
}

// Render fills in the template for one App. It does not touch a cluster;
// run Guard on the result before applying it.
func Render(ctx context.Context, in Input) (Result, error) {
	parsed, err := parse(in.Template, in.Form)
	if err != nil {
		return Result{}, err
	}
	if missing := missingFields(parsed.variables(), in.Form); len(missing) > 0 {
		return Result{}, fmt.Errorf("variables not configured in the form: %s", strings.Join(missing, ", "))
	}

	randoms := newRandomStore(ctx, in.Stored, in.Charsets, in.NameTaken)
	vars, err := resolveVars(in.Form, in.Answers, randoms)
	if err != nil {
		return Result{}, err
	}

	builtins := in.Builtins.toMap()
	env := placeholder.Env{Vars: vars, Builtins: builtins, Random: randoms.inline}

	// The namespace comes first so the rest can use app.namespace.
	namespace, err := parsed.namespace.Render(env)
	if err != nil {
		return Result{}, err
	}
	namespace = strings.TrimSpace(namespace)
	if namespace == "" {
		return Result{}, fmt.Errorf("namespace rendered empty")
	}
	if err := checkNamespace(namespace); err != nil {
		return Result{}, err
	}
	builtins["app"]["namespace"] = namespace
	if in.Builtins.AppDomain != "" {
		host := namespace + "." + in.Builtins.AppDomain
		builtins["app"]["host"] = host
		builtins["app"]["url"] = in.Builtins.AppScheme + "://" + host
	}

	body, err := parsed.renderBody(in.Template.Engine, env)
	if err != nil {
		return Result{}, err
	}

	outputs, err := renderOutputs(in.Form, parsed.outputs, vars, env)
	if err != nil {
		return Result{}, err
	}
	for i := range outputs {
		outputs[i].Sensitive = outputs[i].Sensitive || containsSensitive(outputs[i].Value, randoms.used)
	}

	result := Result{
		Namespace: namespace,
		Vars:      vars,
		Outputs:   outputs,
		Randoms:   randoms.used,
		Changed:   randoms.changed,
	}
	if in.Template.Engine == EngineHelm {
		result.HelmValues = body
	} else {
		result.Manifests = body
	}
	return result, nil
}

// parsedTemplate holds the parsed placeholder texts of a template and form.
type parsedTemplate struct {
	namespace *placeholder.Template
	body      *placeholder.Template   // Helm values
	files     []*placeholder.Template // manifest files, in order
	outputs   []*placeholder.Template
}

func parse(t Template, form Form) (parsedTemplate, error) {
	var p parsedTemplate
	var err error

	if p.namespace, err = placeholder.Parse("namespace", t.Namespace.Name); err != nil {
		return p, err
	}

	if t.Engine == EngineHelm {
		if t.Helm == nil {
			return p, fmt.Errorf("helm template has no chart settings")
		}
		if p.body, err = placeholder.Parse("helm values", t.Helm.Values); err != nil {
			return p, err
		}
	} else {
		// Errors name the file and line, e.g. "service.yaml line 4: …".
		for _, f := range t.Files {
			parsed, err := placeholder.Parse(f.Name, f.Content)
			if err != nil {
				return p, err
			}
			p.files = append(p.files, parsed)
		}
	}

	for i, o := range form.Outputs {
		out, err := placeholder.Parse(fmt.Sprintf("output %d (%s)", i+1, o.Label), o.Value)
		if err != nil {
			return p, err
		}
		p.outputs = append(p.outputs, out)
	}
	return p, nil
}

// renderBody renders the Helm values file, or the manifest files in order
// (a file may hold several documents; files that render empty are skipped).
func (p parsedTemplate) renderBody(engine Engine, env placeholder.Env) (string, error) {
	if engine == EngineHelm {
		return p.body.Render(env)
	}
	var parts []string
	for _, f := range p.files {
		text, err := f.Render(env)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(text) != "" {
			parts = append(parts, strings.TrimRight(text, "\n")+"\n")
		}
	}
	return strings.Join(parts, "---\n"), nil
}

func (p parsedTemplate) variables() []string {
	seen := map[string]bool{}
	all := append([]*placeholder.Template{p.namespace}, p.files...)
	all = append(all, p.outputs...)
	if p.body != nil {
		all = append(all, p.body)
	}
	for _, t := range all {
		for _, name := range t.Variables() {
			seen[name] = true
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// TemplateVariables lists the var.<name> a template uses; the form creator
// shows one row per name.
func TemplateVariables(t Template) ([]string, error) {
	p, err := parse(t, Form{})
	if err != nil {
		return nil, err
	}
	return p.variables(), nil
}

func missingFields(variables []string, form Form) []string {
	configured := map[string]bool{}
	for _, f := range form.Fields {
		configured[f.Variable] = true
	}
	var missing []string
	for _, name := range variables {
		if !configured[name] {
			missing = append(missing, name)
		}
	}
	return missing
}

// renderOutputs builds the app page: fields marked "show after deploy" first,
// then the form's extra outputs.
func renderOutputs(form Form, extra []*placeholder.Template, vars map[string]any, env placeholder.Env) ([]RenderedOutput, error) {
	var outputs []RenderedOutput
	for _, f := range form.Fields {
		if !f.ShowAfterDeploy || vars[f.Variable] == nil {
			continue
		}
		label := f.Label
		if label == "" {
			label = f.Variable
		}
		outputs = append(outputs, RenderedOutput{Label: label, Value: displayValue(f, vars[f.Variable]), Sensitive: f.Sensitive})
	}

	for i, t := range extra {
		value, err := t.Render(env)
		if err != nil {
			return nil, err
		}
		o := form.Outputs[i]
		outputs = append(outputs, RenderedOutput{Label: o.Label, Value: value, Sensitive: o.Sensitive})
	}
	return outputs, nil
}

func containsSensitive(text string, values map[string]StoredValue) bool {
	for _, v := range values {
		if v.Sensitive && v.Value != "" && strings.Contains(text, v.Value) {
			return true
		}
	}
	return false
}
