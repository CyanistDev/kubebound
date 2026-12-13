package placeholder

import "sort"

// EvalCondition evaluates one expression (without ${{ }}) against variables,
// e.g. a form field's showIf: `var.gpu != ""`.
func EvalCondition(src string, vars map[string]any) (bool, error) {
	x, err := parseExpr(src, map[string]int{})
	if err != nil {
		return false, err
	}
	r := &renderer{env: Env{Vars: vars}}
	value, err := r.eval(x)
	return truthy(value), err
}

// ConditionVariables parses a condition and returns the var.<name> it uses.
func ConditionVariables(src string) ([]string, error) {
	x, err := parseExpr(src, map[string]int{})
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	walkExpr(x, func(e expr) {
		if path, ok := e.(pathExpr); ok && len(path.parts) >= 2 && path.parts[0] == "var" {
			seen[path.parts[1]] = true
		}
	})
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}
