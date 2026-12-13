package template

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"kubebound/internal/placeholder"
)

// defaultTextPattern applies to text fields without their own pattern. It
// keeps user text from breaking YAML structure.
var defaultTextPattern = regexp.MustCompile(`^[A-Za-z0-9 ._@:/-]{0,253}$`)

const maxTextareaLength = 64 * 1024

// FieldErrors maps a variable name to a user-facing message; the UI shows
// each message next to its field.
type FieldErrors map[string]string

func (e FieldErrors) Error() string {
	names := make([]string, 0, len(e))
	for name := range e {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = name + ": " + e[name]
	}
	return "invalid form: " + strings.Join(parts, "; ")
}

// resolveVars turns the user's answers into the values of every variable.
// Fields are handled in form order, so showIf can use earlier fields.
func resolveVars(form Form, answers map[string]any, randoms *randomStore) (map[string]any, error) {
	errs := FieldErrors{}
	fields := map[string]Field{}
	for _, f := range form.Fields {
		fields[f.Variable] = f
	}
	for name := range answers {
		if f, ok := fields[name]; !ok || !f.Kind.IsShown() {
			errs[name] = "this field cannot be set"
		}
	}

	vars := map[string]any{}
	for _, f := range form.Fields {
		vars[f.Variable] = nil // "not set" unless a value is found below

		if f.ShowIf != "" {
			visible, err := placeholder.EvalCondition(f.ShowIf, vars)
			if err != nil {
				errs[f.Variable] = "form setup error in showIf: " + err.Error()
				continue
			}
			if !visible {
				continue // hidden fields stay unset
			}
		}

		value, err := fieldValue(f, answers, randoms)
		if err != nil {
			errs[f.Variable] = err.Error()
			continue
		}
		vars[f.Variable] = value
	}

	if len(errs) > 0 {
		return nil, errs
	}
	return vars, nil
}

func fieldValue(f Field, answers map[string]any, randoms *randomStore) (any, error) {
	switch f.Kind {
	case KindFixed:
		return f.Value, nil
	case KindUnset:
		return nil, nil
	case KindRandom:
		if f.Random == nil {
			return nil, fmt.Errorf("form setup error: random settings missing")
		}
		return randoms.get("var:"+f.Variable, *f.Random, f.Sensitive)
	}

	answer, given := answers[f.Variable]
	if !given || isBlank(answer) {
		if f.Default != nil {
			return f.Default, nil
		}
		if f.Required {
			return nil, fmt.Errorf("required")
		}
		return nil, nil
	}
	return checkAnswer(f, answer)
}

func isBlank(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case []any:
		return len(v) == 0
	}
	return false
}

// checkAnswer validates one answer and returns it in the field's type.
// Choice answers are option values; the UI sends values, never labels.
func checkAnswer(f Field, answer any) (any, error) {
	switch f.Kind {
	case KindText, KindTextarea:
		text, ok := answer.(string)
		if !ok {
			return nil, fmt.Errorf("must be text")
		}
		return text, checkText(f, text)

	case KindNumber:
		n, ok := wholeNumber(answer)
		if !ok {
			return nil, fmt.Errorf("must be a whole number")
		}
		if f.Min != nil && n < *f.Min {
			return nil, fmt.Errorf("must be at least %d", *f.Min)
		}
		if f.Max != nil && n > *f.Max {
			return nil, fmt.Errorf("must be at most %d", *f.Max)
		}
		return n, nil

	case KindToggle:
		b, ok := answer.(bool)
		if !ok {
			return nil, fmt.Errorf("must be on or off")
		}
		return b, nil

	case KindDropdown, KindRadio:
		choice, ok := answer.(string)
		if !ok || !hasOption(f.Options, choice) {
			return nil, fmt.Errorf("choose one of the offered options")
		}
		return choice, nil

	case KindCheckboxes, KindMultiselect:
		list, ok := answer.([]any)
		if !ok {
			return nil, fmt.Errorf("must be a list of options")
		}
		var choices []any
		seen := map[string]bool{}
		for _, item := range list {
			choice, ok := item.(string)
			if !ok || !hasOption(f.Options, choice) {
				return nil, fmt.Errorf("choose only offered options")
			}
			if !seen[choice] {
				seen[choice] = true
				choices = append(choices, choice)
			}
		}
		return choices, nil
	}
	return nil, fmt.Errorf("unknown field kind %q", f.Kind)
}

func checkText(f Field, text string) error {
	if f.Kind == KindTextarea && len(text) > maxTextareaLength {
		return fmt.Errorf("too long (max %d characters)", maxTextareaLength)
	}
	if strings.ContainsRune(text, 0) {
		return fmt.Errorf("contains invalid characters")
	}
	if f.Pattern != "" {
		pattern, err := regexp.Compile(f.Pattern)
		if err != nil {
			return fmt.Errorf("form setup error: broken pattern")
		}
		if !pattern.MatchString(text) {
			if f.PatternHelp != "" {
				return fmt.Errorf("%s", f.PatternHelp)
			}
			return fmt.Errorf("does not match %s", f.Pattern)
		}
		return nil
	}
	if f.Kind == KindText && !defaultTextPattern.MatchString(text) {
		return fmt.Errorf("use letters, digits, spaces and . _ @ : / - only (max 253)")
	}
	return nil
}

func hasOption(options []Option, value string) bool {
	for _, o := range options {
		if o.Value == value {
			return true
		}
	}
	return false
}

// wholeNumber accepts int and whole float64 (JSON numbers).
func wholeNumber(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case float64:
		if n == float64(int(n)) {
			return int(n), true
		}
	}
	return 0, false
}

// displayValue is how a field's value appears on the app page: option labels
// for choices, the value itself otherwise.
func displayValue(f Field, value any) string {
	labelFor := func(v any) string {
		for _, o := range f.Options {
			if o.Value == v {
				return o.Label
			}
		}
		return fmt.Sprint(v)
	}
	switch v := value.(type) {
	case nil:
		return ""
	case []any:
		parts := make([]string, len(v))
		for i, item := range v {
			parts[i] = labelFor(item)
		}
		return strings.Join(parts, ", ")
	}
	if f.Kind.IsChoice() {
		return labelFor(value)
	}
	return fmt.Sprint(value)
}
