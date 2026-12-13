package template

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"kubebound/internal/placeholder"
)

var variableNamePattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

var chartNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// fileNamePattern: lower-case file names ending in .yaml/.yml, no folders.
var fileNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,58}\.ya?ml$`)

// MaxFiles is the most YAML files one template may have.
const MaxFiles = 50

// Validate checks a template before it is saved: engine settings and that
// every placeholder parses. It does not need a form.
func (t Template) Validate() error {
	var errs []error
	switch t.Engine {
	case EngineManifests:
		errs = append(errs, validateFiles(t)...)
	case EngineHelm:
		if t.Helm == nil || t.Helm.Repo == "" || t.Helm.Chart == "" || t.Helm.Version == "" {
			errs = append(errs, errors.New("helm templates need repo, chart and version"))
		} else {
			// Security: charts only over TLS (https repo or oci registry), and a plain chart name (no paths).
			if !strings.HasPrefix(t.Helm.Repo, "https://") && !strings.HasPrefix(t.Helm.Repo, "oci://") && t.Helm.Repo != "uploaded" {
				errs = append(errs, errors.New("helm repo must start with https:// or oci://, or be \"uploaded\" for an uploaded chart"))
			}
			if !chartNamePattern.MatchString(t.Helm.Chart) {
				errs = append(errs, errors.New("helm chart must be a plain name (letters, digits, . _ -)"))
			}
		}
	default:
		errs = append(errs, fmt.Errorf("engine must be %q or %q", EngineManifests, EngineHelm))
	}
	if t.Namespace.Name == "" {
		errs = append(errs, errors.New("namespace name is required"))
	}
	switch t.Namespace.PodSecurity {
	case "", PodSecurityRestricted, PodSecurityBaseline, PodSecurityPrivileged:
	default:
		errs = append(errs, errors.New("pod security must be restricted, baseline or privileged"))
	}
	if len(errs) == 0 {
		if _, err := parse(t, Form{}); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func validateFiles(t Template) []error {
	var errs []error
	files := t.Files
	if len(files) > MaxFiles {
		errs = append(errs, fmt.Errorf("at most %d files", MaxFiles))
	}
	seen, empty := map[string]bool{}, true
	for _, f := range files {
		if !fileNamePattern.MatchString(f.Name) {
			errs = append(errs, fmt.Errorf("file name %q: lower-case letters, digits, . _ - and ending .yaml or .yml", f.Name))
		}
		if seen[f.Name] {
			errs = append(errs, fmt.Errorf("file %s exists twice", f.Name))
		}
		seen[f.Name] = true
		if strings.TrimSpace(f.Content) != "" {
			empty = false
		}
	}
	if empty {
		errs = append(errs, errors.New("the template has no YAML yet"))
	}
	return errs
}

// Validate checks a SKU form against its template version. A SKU can only
// be published when this returns nil: every variable is configured and
// every field makes sense.
func (f Form) Validate(t Template, charsets map[string]string) error {
	var errs []error

	parsed, err := parse(t, f)
	if err != nil {
		return err
	}
	if missing := missingFields(parsed.variables(), f); len(missing) > 0 {
		errs = append(errs, fmt.Errorf("configure these variables: %v", missing))
	}

	earlier := map[string]bool{}
	for _, field := range f.Fields {
		for _, err := range validateField(field, earlier, charsets) {
			errs = append(errs, fmt.Errorf("var.%s: %w", field.Variable, err))
		}
		if earlier[field.Variable] {
			errs = append(errs, fmt.Errorf("var.%s is configured twice", field.Variable))
		}
		earlier[field.Variable] = true
	}

	for i, o := range f.Outputs {
		if o.Label == "" || o.Value == "" {
			errs = append(errs, fmt.Errorf("output %d needs a label and a value", i+1))
		}
	}
	return errors.Join(errs...)
}

func validateField(f Field, earlier map[string]bool, charsets map[string]string) []error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if !variableNamePattern.MatchString(f.Variable) {
		add("invalid variable name")
	}

	switch f.Kind {
	case KindText, KindTextarea, KindNumber, KindToggle, KindDropdown, KindRadio, KindCheckboxes, KindMultiselect:
		if f.Label == "" {
			add("fields shown to users need a display name")
		}
	case KindFixed:
		if f.Value == nil {
			add("fixed fields need a value")
		}
	case KindRandom:
		if f.Random == nil {
			add("random fields need random settings")
		} else if err := checkSettings(*f.Random, charsets); err != nil {
			add("random settings: %v", err)
		}
	case KindUnset:
	default:
		add("unknown kind %q", f.Kind)
	}

	if f.Kind.IsChoice() {
		if len(f.Options) == 0 {
			add("%s needs at least one option", f.Kind)
		}
		labels, values := map[string]bool{}, map[string]bool{}
		for _, o := range f.Options {
			if o.Label == "" {
				add("every option needs a display name")
			}
			if labels[o.Label] || values[o.Value] {
				add("option %q / %q is listed twice", o.Label, o.Value)
			}
			labels[o.Label], values[o.Value] = true, true
		}
	}

	if f.Pattern != "" {
		if _, err := regexp.Compile(f.Pattern); err != nil {
			add("pattern: %v", err)
		}
	}

	if f.ShowIf != "" {
		used, err := placeholder.ConditionVariables(f.ShowIf)
		if err != nil {
			add("showIf: %v", err)
		}
		for _, name := range used {
			if !earlier[name] {
				add("showIf may only use fields above this one (var.%s)", name)
			}
		}
	}
	return errs
}
