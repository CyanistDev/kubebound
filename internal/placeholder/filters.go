package placeholder

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"sigs.k8s.io/yaml"
)

// filters lists every filter with its number of arguments.
// Usage: ${{ var.name | quote }}, ${{ var.config | indent(4) }}.
var filters = map[string]int{
	"quote":   0, // "text" (valid YAML and JSON)
	"squote":  0, // 'text'
	"base64":  0, // for Secret .data
	"lower":   0,
	"upper":   0,
	"trim":    0,
	"sha256":  0,
	"toYaml":  0,
	"toJson":  0,
	"default": 1, // value used when the input is not set
	"indent":  1, // indent every line by n spaces
	"nindent": 1, // newline + indent
	"trunc":   1, // keep the first n characters
	"join":    1, // join a list with a separator
	"replace": 2, // replace(old, new)
}

func applyFilter(name string, input any, args []any) (any, error) {
	switch name {
	case "default":
		if isEmpty(input) {
			return args[0], nil
		}
		return input, nil
	case "toYaml":
		b, err := yaml.Marshal(input)
		return strings.TrimSuffix(string(b), "\n"), err
	case "toJson":
		b, err := json.Marshal(input)
		return string(b), err
	case "join":
		return join(input, args[0])
	}

	// All other filters work on text and need a set value.
	if input == nil {
		return nil, fmt.Errorf("%s: value is not set", name)
	}
	text, err := format(input)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	switch name {
	case "quote":
		b, err := json.Marshal(text)
		return string(b), err
	case "squote":
		return "'" + strings.ReplaceAll(text, "'", "''") + "'", nil
	case "base64":
		return base64.StdEncoding.EncodeToString([]byte(text)), nil
	case "lower":
		return strings.ToLower(text), nil
	case "upper":
		return strings.ToUpper(text), nil
	case "trim":
		return strings.TrimSpace(text), nil
	case "sha256":
		sum := sha256.Sum256([]byte(text))
		return hex.EncodeToString(sum[:]), nil
	case "indent", "nindent":
		n, ok := asInt(args[0])
		if !ok || n < 0 {
			return nil, fmt.Errorf("%s needs a number of spaces", name)
		}
		pad := strings.Repeat(" ", n)
		indented := pad + strings.ReplaceAll(text, "\n", "\n"+pad)
		if name == "nindent" {
			indented = "\n" + indented
		}
		return indented, nil
	case "trunc":
		n, ok := asInt(args[0])
		if !ok || n < 0 {
			return nil, fmt.Errorf("trunc needs a number")
		}
		if len(text) > n {
			text = text[:n]
		}
		return text, nil
	case "replace":
		oldText, err1 := format(args[0])
		newText, err2 := format(args[1])
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("replace needs two texts")
		}
		return strings.ReplaceAll(text, oldText, newText), nil
	}
	return nil, fmt.Errorf("unknown filter %q", name)
}

func join(input, separator any) (any, error) {
	sep, ok := separator.(string)
	if !ok {
		return nil, fmt.Errorf("join needs a text separator")
	}
	if input == nil {
		return "", nil
	}
	list, ok := input.([]any)
	if !ok {
		return nil, fmt.Errorf("join needs a list")
	}
	parts := make([]string, len(list))
	for i, item := range list {
		text, err := format(item)
		if err != nil {
			return nil, fmt.Errorf("join: %w", err)
		}
		parts[i] = text
	}
	return strings.Join(parts, sep), nil
}
