package catalog

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"kubebound/internal/authz"
	"kubebound/internal/template"
)

// TemplateCheck is the live feedback of the template editor: problems (with
// line numbers from the parser), the variables found, and a sample render.
type TemplateCheck struct {
	Problems  string   `json:"problems,omitempty"`
	Variables []string `json:"variables"`
	Sample    string   `json:"sample,omitempty"` // YAML (or Helm values) rendered with sample values
	SampleErr string   `json:"sampleError,omitempty"`
	Objects   int      `json:"objects"`
	// Files has one result per YAML file (the editor's sample tabs); only the named file when one is asked for.
	Files []FileCheck `json:"files,omitempty"`
}

// FileCheck is one file rendered on its own with sample values: its YAML, its problem (empty = fine) and how many
// objects it makes.
type FileCheck struct {
	Name    string `json:"name"`
	Sample  string `json:"sample"`
	Problem string `json:"problem,omitempty"`
	Objects int    `json:"objects"`
}

// CheckTemplate validates an unsaved spec and renders it with sample values:
// every variable gets "example" (numbers 1, lists one item), random values and
// built-ins as in a preview. Nothing is stored; no cluster is contacted.
// With file set, only that file is rendered (the whole render is left out): the editor sends the file being edited.
func (s *Service) CheckTemplate(ctx context.Context, spec template.Template, file string) (TemplateCheck, error) {
	subject := SubjectFrom(ctx)
	if !authz.CanTemplate(subject, authz.Object{}, authz.TemplateView) {
		return TemplateCheck{}, ErrForbidden
	}
	charsets, err := s.charsets(ctx)
	if err != nil {
		return TemplateCheck{}, err
	}
	user, _ := s.store.UserByID(ctx, subject.UserID)
	return renderSample(ctx, spec, charsets, template.Builtins{AppID: "preview", AppName: "preview", UserName: user.Username, UserEmail: user.Email,
		SKUName: "preview", ClusterName: "preview", AppDomain: "apps.example.com", AppScheme: "https"}, file), nil
}

// renderSample validates a spec and renders it with sample values (no store, no cluster): each YAML file on its
// own, and the whole template. With only set, just that file is rendered.
func renderSample(ctx context.Context, spec template.Template, charsets map[string]string, builtins template.Builtins, only string) TemplateCheck {
	res := TemplateCheck{Variables: []string{}}
	text, _ := json.Marshal(spec) // all files and values, to see how each variable is used
	if spec.Engine != template.EngineHelm {
		for _, f := range spec.Files {
			if only == "" || f.Name == only {
				res.Files = append(res.Files, renderFile(ctx, spec, f, string(text), charsets, builtins))
			}
		}
	}
	if err := spec.Validate(); err != nil {
		res.Problems = err.Error()
		return res
	}
	vars, err := template.TemplateVariables(spec)
	if err != nil {
		res.Problems = err.Error()
		return res
	}
	res.Variables = vars
	if only != "" {
		return res
	}
	out, err := renderWithSamples(ctx, spec, string(text), charsets, builtins)
	if err != nil {
		res.SampleErr = "with sample values: " + err.Error()
		return res
	}
	if spec.Engine == template.EngineHelm {
		res.Sample = out.HelmValues
		return res
	}
	res.Sample = out.Manifests
	objects, err := guardSample(spec, out)
	if err != nil {
		res.SampleErr = err.Error()
	}
	res.Objects = len(objects)
	return res
}

// renderFile renders one file of a template on its own with sample values.
func renderFile(ctx context.Context, spec template.Template, f template.ManifestFile, text string, charsets map[string]string, builtins template.Builtins) FileCheck {
	res := FileCheck{Name: f.Name}
	one := spec
	one.Files = []template.ManifestFile{f}
	out, err := renderWithSamples(ctx, one, text, charsets, builtins)
	if err != nil {
		res.Problem = err.Error()
		return res
	}
	res.Sample = out.Manifests
	objects, err := guardSample(spec, out)
	if err != nil {
		res.Problem = err.Error()
	}
	res.Objects = len(objects)
	return res
}

// renderWithSamples renders a template with a sample value for each of its variables.
func renderWithSamples(ctx context.Context, spec template.Template, text string, charsets map[string]string, builtins template.Builtins) (template.Result, error) {
	vars, err := template.TemplateVariables(spec)
	if err != nil {
		return template.Result{}, err
	}
	form := template.Form{Fields: []template.Field{}}
	for _, v := range vars {
		form.Fields = append(form.Fields, template.Field{Variable: v, Kind: template.KindFixed, Value: sampleFor(v, text)})
	}
	return template.Render(ctx, template.Input{
		Template: spec, Form: form, Answers: map[string]any{}, Charsets: charsets, Builtins: builtins,
		NameTaken: func(context.Context, string, string) (bool, error) { return false, nil },
	})
}

// guardSample runs the safety checks on a sample render (offline: kinds are judged without a cluster).
func guardSample(spec template.Template, out template.Result) ([]template.Object, error) {
	return template.Guard(template.GuardInput{
		Manifests: out.Manifests, Namespace: out.Namespace, AllowedKinds: spec.AllowedKinds,
		AllowClusterScoped: spec.AllowClusterScoped, IsNamespaced: offlineScope,
	})
}

// sampleFor picks a sample value that fits how the template uses the variable
// (a list for loops and join, a YAML line for indent, nothing for optional
// lines, true for conditions); otherwise it guesses from the name.
func sampleFor(name, text string) any {
	v := `var\.` + regexp.QuoteMeta(name) + `\b`
	used := func(pattern string) bool { return regexp.MustCompile(pattern).MatchString(text) }
	switch {
	case used(`for\s+\w+\s+in\s+` + v), used(v + `\s*\|\s*join`):
		if strings.Contains(strings.ToLower(name), "port") {
			return []any{80}
		}
		return []any{"example"}
	case used(v + `\?`):
		return "" // optional line: left out
	case used(v + `\s*\|\s*n?indent`):
		return `EXAMPLE: "example"`
	case used(`if\s+` + v + `\s*\}\}`):
		return true
	}
	return sampleValue(name)
}

// sampleValue guesses a harmless value from the variable's name.
func sampleValue(name string) any {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "replica") || strings.Contains(lower, "count") || strings.Contains(lower, "port"):
		return 1
	case strings.HasSuffix(lower, "s") && (strings.Contains(lower, "list") || strings.Contains(lower, "items")):
		return []any{"example"}
	case strings.Contains(lower, "namespace"):
		return "example-ns"
	case strings.Contains(lower, "size") || strings.Contains(lower, "disk") || strings.Contains(lower, "storage"):
		return "1Gi"
	case strings.Contains(lower, "memory") || strings.Contains(lower, "ram"):
		return "512Mi"
	case strings.Contains(lower, "cpu"):
		return "500m"
	case strings.Contains(lower, "enable") || strings.HasPrefix(lower, "is") || strings.HasPrefix(lower, "use"):
		return true
	}
	return "example"
}
