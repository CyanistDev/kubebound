package placeholder

import (
	"fmt"
	"strconv"
	"strings"
)

// dropLineMarker is written for an empty optional value; lines containing it
// are removed after rendering. User input cannot contain NUL bytes.
const dropLineMarker = "\x00kubebound-drop-line\x00"

// RandomCall is one random.*(…) call found while rendering.
type RandomCall struct {
	Key    string // stable per call site, e.g. `random.hex(16)#1`
	Kind   string // hex, string, lower, digits, password, base64url, uuid, charset
	Length int
	Set    string // charset name for random.charset
}

// Env is the data a template can read.
type Env struct {
	// Vars holds every variable configured in the SKU form. A nil value
	// means "configured but not set"; a missing key is an error.
	Vars map[string]any
	// Builtins holds app, user, cluster and catalogItem, e.g. Builtins["app"]["namespace"].
	Builtins map[string]map[string]any
	// Random returns the value for a random call (stored or newly generated).
	Random func(RandomCall) (string, error)
}

// Render fills in the template.
func (t *Template) Render(env Env) (string, error) {
	r := &renderer{env: env}
	var out strings.Builder
	if err := r.renderNodes(&out, t.nodes); err != nil {
		return "", fmt.Errorf("%s: %w", t.name, err)
	}
	return dropMarkedLines(out.String()), nil
}

type renderer struct {
	env   Env
	items []loopItem // loop variables, innermost last
}

type loopItem struct {
	name  string
	value any
}

func (r *renderer) renderNodes(out *strings.Builder, nodes []node) error {
	for _, n := range nodes {
		if err := r.renderNode(out, n); err != nil {
			return err
		}
	}
	return nil
}

func (r *renderer) renderNode(out *strings.Builder, n node) error {
	switch n := n.(type) {
	case textNode:
		out.WriteString(n.text)

	case valueNode:
		value, err := r.eval(n.x)
		if err != nil {
			return fmt.Errorf("line %d: %w", n.line, err)
		}
		if n.optional && isEmpty(value) {
			out.WriteString(dropLineMarker)
			return nil
		}
		if value == nil {
			return fmt.Errorf("line %d: value is not set; add ? to drop the line, or use | default(...)", n.line)
		}
		text, err := format(value)
		if err != nil {
			return fmt.Errorf("line %d: %w", n.line, err)
		}
		// Security: a value with line breaks inserted as-is could add YAML keys or
		// whole objects (e.g. from a textarea answer). It must go through a filter
		// that keeps it inside its place in the YAML.
		if strings.ContainsAny(text, "\r\n") && !safeMultiline(n.x) {
			return fmt.Errorf("line %d: this value has several lines; insert it with | nindent(n), | indent(n), | quote or | toJson", n.line)
		}
		out.WriteString(text)

	case ifNode:
		for _, b := range n.branches {
			cond, err := r.eval(b.cond)
			if err != nil {
				return fmt.Errorf("line %d: if: %w", n.line, err)
			}
			if truthy(cond) {
				return r.renderNodes(out, b.body)
			}
		}
		return r.renderNodes(out, n.otherwise)

	case forNode:
		listValue, err := r.eval(n.list)
		if err != nil {
			return fmt.Errorf("line %d: for: %w", n.line, err)
		}
		if listValue == nil {
			return nil // unset list: zero iterations
		}
		list, ok := listValue.([]any)
		if !ok {
			return fmt.Errorf("line %d: for: value is not a list", n.line)
		}
		for _, item := range list {
			r.items = append(r.items, loopItem{n.item, item})
			err := r.renderNodes(out, n.body)
			r.items = r.items[:len(r.items)-1]
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *renderer) eval(x expr) (any, error) {
	switch x := x.(type) {
	case literalExpr:
		return x.value, nil

	case pathExpr:
		return r.lookup(x.parts)

	case listExpr:
		items := make([]any, len(x.items))
		for i, item := range x.items {
			v, err := r.eval(item)
			if err != nil {
				return nil, err
			}
			items[i] = v
		}
		return items, nil

	case notExpr:
		v, err := r.eval(x.x)
		return !truthy(v), err

	case binaryExpr:
		return r.evalBinary(x)

	case filterExpr:
		input, err := r.eval(x.input)
		if err != nil {
			return nil, err
		}
		args, err := r.evalAll(x.args)
		if err != nil {
			return nil, err
		}
		return applyFilter(x.name, input, args)

	case callExpr:
		return r.evalCall(x)
	}
	return nil, fmt.Errorf("unknown expression %T", x)
}

func (r *renderer) evalAll(xs []expr) ([]any, error) {
	values := make([]any, len(xs))
	for i, x := range xs {
		v, err := r.eval(x)
		if err != nil {
			return nil, err
		}
		values[i] = v
	}
	return values, nil
}

func (r *renderer) lookup(parts []string) (any, error) {
	name := strings.Join(parts, ".")
	var value any

	switch root := parts[0]; {
	case r.findItem(root) != nil:
		value = r.findItem(root).value
	case root == "var":
		if len(parts) < 2 {
			return nil, fmt.Errorf("write var.<name>")
		}
		v, ok := r.env.Vars[parts[1]]
		if !ok {
			return nil, fmt.Errorf("%s is not configured in the form", name)
		}
		value = v
		parts = parts[1:] // var.x.y continues into x
	default:
		group, ok := r.env.Builtins[root]
		if !ok || len(parts) < 2 {
			return nil, fmt.Errorf("unknown name %q", name)
		}
		v, ok := group[parts[1]]
		if !ok {
			return nil, fmt.Errorf("unknown name %q", name)
		}
		value = v
		parts = parts[1:]
	}

	// Remaining parts walk into maps, e.g. a loop item that is an object.
	for _, key := range parts[1:] {
		m, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: %q is not an object", name, key)
		}
		value = m[key]
	}
	return value, nil
}

func (r *renderer) findItem(name string) *loopItem {
	for i := len(r.items) - 1; i >= 0; i-- {
		if r.items[i].name == name {
			return &r.items[i]
		}
	}
	return nil
}

func (r *renderer) evalCall(x callExpr) (any, error) {
	args, err := r.evalAll(x.args)
	if err != nil {
		return nil, err
	}
	if x.name == "isset" {
		return !isEmpty(args[0]), nil
	}

	call := RandomCall{Key: x.key, Kind: strings.TrimPrefix(x.name, "random.")}
	if len(args) > 0 {
		n, ok := asInt(args[0])
		if !ok {
			return nil, fmt.Errorf("%s: length must be a number", x.name)
		}
		call.Length = n
	}
	if len(args) > 1 {
		set, ok := args[1].(string)
		if !ok {
			return nil, fmt.Errorf("%s: charset name must be a string", x.name)
		}
		call.Set = set
	}
	if r.env.Random == nil {
		return nil, fmt.Errorf("random values are not available here")
	}
	return r.env.Random(call)
}

func (r *renderer) evalBinary(x binaryExpr) (any, error) {
	left, err := r.eval(x.left)
	if err != nil {
		return nil, err
	}
	// and/or short-circuit like in most languages.
	switch x.op {
	case "and":
		if !truthy(left) {
			return false, nil
		}
		right, err := r.eval(x.right)
		return truthy(right), err
	case "or":
		if truthy(left) {
			return true, nil
		}
		right, err := r.eval(x.right)
		return truthy(right), err
	}

	right, err := r.eval(x.right)
	if err != nil {
		return nil, err
	}
	switch x.op {
	case "==":
		return equal(left, right), nil
	case "!=":
		return !equal(left, right), nil
	case "in":
		return contains(right, left)
	default: // < <= > >=
		a, aok := asInt(left)
		b, bok := asInt(right)
		if !aok || !bok {
			return nil, fmt.Errorf("%s needs two numbers", x.op)
		}
		switch x.op {
		case "<":
			return a < b, nil
		case "<=":
			return a <= b, nil
		case ">":
			return a > b, nil
		default:
			return a >= b, nil
		}
	}
}

// isEmpty: nil, "", and empty lists count as "not set".
func isEmpty(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case []any:
		return len(v) == 0
	}
	return false
}

// truthy follows Helm: false, 0, "", nil and empty lists are false.
func truthy(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	if n, ok := asInt(v); ok {
		return n != 0
	}
	return !isEmpty(v)
}

func equal(a, b any) bool {
	if a == nil || b == nil {
		return isEmpty(a) && isEmpty(b)
	}
	sa, errA := format(a)
	sb, errB := format(b)
	return errA == nil && errB == nil && sa == sb
}

// contains implements "x in list" and "x in text".
func contains(container, item any) (bool, error) {
	switch c := container.(type) {
	case []any:
		for _, element := range c {
			if equal(element, item) {
				return true, nil
			}
		}
		return false, nil
	case string:
		s, err := format(item)
		return err == nil && strings.Contains(c, s), nil
	case nil:
		return false, nil
	}
	return false, fmt.Errorf("in needs a list or text on the right")
}

// asInt accepts the number types that reach templates: int from the form,
// float64 from JSON-decoded settings (whole numbers only).
func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		if n == float64(int(n)) {
			return int(n), true
		}
	}
	return 0, false
}

// format turns a scalar into template output.
func format(v any) (string, error) {
	if n, ok := asInt(v); ok {
		return strconv.Itoa(n), nil
	}
	switch v := v.(type) {
	case string:
		return v, nil
	case bool:
		return strconv.FormatBool(v), nil
	case []any:
		return "", fmt.Errorf("value is a list; use for, | join(\",\") or | toYaml")
	case map[string]any:
		return "", fmt.Errorf("value is an object; use | toYaml")
	}
	return "", fmt.Errorf("unsupported value type %T", v)
}

func dropMarkedLines(text string) string {
	if !strings.Contains(text, dropLineMarker) {
		return text
	}
	lines := strings.Split(text, "\n")
	kept := lines[:0]
	for _, line := range lines {
		if !strings.Contains(line, dropLineMarker) {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// safeMultiline reports whether an expression ends in a filter that keeps a
// multi-line value inside its YAML position (indented block or one quoted line).
func safeMultiline(x expr) bool {
	f, ok := x.(filterExpr)
	if !ok {
		return false
	}
	switch f.name {
	case "indent", "nindent", "quote", "squote", "toJson", "base64", "sha256":
		return true
	}
	return false
}
