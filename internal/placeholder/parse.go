package placeholder

import (
	"fmt"
	"sort"
	"strings"
)

// Template is a parsed placeholder text, ready to render many times.
type Template struct {
	name  string
	nodes []node
}

type node interface{}

type textNode struct{ text string }

// valueNode is ${{ expr }}; optional (${{ expr? }}) drops the line when empty.
type valueNode struct {
	x        expr
	optional bool
	line     int
}

type ifNode struct {
	branches  []ifBranch
	otherwise []node
	line      int
}

type ifBranch struct {
	cond expr
	body []node
}

type forNode struct {
	item string
	list expr
	body []node
	line int
}

// Parse parses text. name is used in error messages (e.g. "manifests").
func Parse(name, text string) (*Template, error) {
	segments, err := split(text)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	p := &blockParser{segments: segments, randomCount: map[string]int{}}
	nodes, stop, err := p.parseBody(false)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if stop != nil {
		return nil, fmt.Errorf("%s: line %d: %q without a matching if/for", name, stop.line, stop.text)
	}
	return &Template{name: name, nodes: nodes}, nil
}

type blockParser struct {
	segments    []segment
	pos         int
	randomCount map[string]int
}

// parseBody reads nodes until an else/else if/end tag (returned as stop) or
// the end of the text. inBlock says whether an end tag is required.
func (p *blockParser) parseBody(inBlock bool) (nodes []node, stop *segment, err error) {
	for p.pos < len(p.segments) {
		seg := p.segments[p.pos]
		p.pos++

		if !seg.isTag {
			if seg.text != "" {
				nodes = append(nodes, textNode{seg.text})
			}
			continue
		}

		switch keyword(seg.text) {
		case "#":
			// comment: nothing to render
		case "end", "else", "else if":
			return nodes, &seg, nil
		case "if":
			n, err := p.parseIf(seg)
			if err != nil {
				return nil, nil, err
			}
			nodes = append(nodes, n)
		case "for":
			n, err := p.parseFor(seg)
			if err != nil {
				return nil, nil, err
			}
			nodes = append(nodes, n)
		default:
			n, err := p.parseValue(seg)
			if err != nil {
				return nil, nil, err
			}
			nodes = append(nodes, n)
		}
	}
	if inBlock {
		return nil, nil, fmt.Errorf("missing ${{ end }}")
	}
	return nodes, nil, nil
}

func (p *blockParser) parseValue(seg segment) (node, error) {
	src := seg.text
	optional := strings.HasSuffix(src, "?")
	if optional {
		src = strings.TrimSpace(strings.TrimSuffix(src, "?"))
	}
	if src == "" {
		return nil, fmt.Errorf("line %d: empty placeholder", seg.line)
	}
	x, err := parseExpr(src, p.randomCount)
	if err != nil {
		return nil, fmt.Errorf("line %d: %q: %w", seg.line, seg.text, err)
	}
	return valueNode{x: x, optional: optional, line: seg.line}, nil
}

func (p *blockParser) parseIf(start segment) (node, error) {
	n := ifNode{line: start.line}
	condSrc := strings.TrimPrefix(start.text, "if ")

	for {
		cond, err := parseExpr(condSrc, p.randomCount)
		if err != nil {
			return nil, fmt.Errorf("line %d: %q: %w", start.line, start.text, err)
		}
		body, stop, err := p.parseBody(true)
		if err != nil {
			return nil, fmt.Errorf("line %d: if: %w", start.line, err)
		}
		n.branches = append(n.branches, ifBranch{cond, body})

		switch keyword(stop.text) {
		case "end":
			return n, nil
		case "else if":
			condSrc = strings.TrimPrefix(stop.text, "else if ")
		case "else":
			body, last, err := p.parseBody(true)
			if err != nil {
				return nil, fmt.Errorf("line %d: else: %w", stop.line, err)
			}
			if keyword(last.text) != "end" {
				return nil, fmt.Errorf("line %d: %q after else; expected end", last.line, last.text)
			}
			n.otherwise = body
			return n, nil
		}
	}
}

func (p *blockParser) parseFor(start segment) (node, error) {
	item, listSrc, ok := strings.Cut(strings.TrimPrefix(start.text, "for "), " in ")
	item = strings.TrimSpace(item)
	if !ok || !isName(item) || reservedNames[item] {
		return nil, fmt.Errorf("line %d: write loops as: for item in var.list", start.line)
	}
	list, err := parseExpr(listSrc, p.randomCount)
	if err != nil {
		return nil, fmt.Errorf("line %d: %q: %w", start.line, start.text, err)
	}
	body, stop, err := p.parseBody(true)
	if err != nil {
		return nil, fmt.Errorf("line %d: for: %w", start.line, err)
	}
	if keyword(stop.text) != "end" {
		return nil, fmt.Errorf("line %d: %q inside for; expected end", stop.line, stop.text)
	}
	return forNode{item: item, list: list, body: body, line: start.line}, nil
}

func isName(s string) bool {
	if s == "" || !isLetter(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isLetter(s[i]) && !isDigit(s[i]) {
			return false
		}
	}
	return true
}

// Variables returns the names used as var.<name>, sorted. The form creator
// shows exactly these.
func (t *Template) Variables() []string {
	seen := map[string]bool{}
	walkNodes(t.nodes, func(x expr) {
		if path, ok := x.(pathExpr); ok && len(path.parts) >= 2 && path.parts[0] == "var" {
			seen[path.parts[1]] = true
		}
	})
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func walkNodes(nodes []node, visit func(expr)) {
	for _, n := range nodes {
		switch n := n.(type) {
		case valueNode:
			walkExpr(n.x, visit)
		case ifNode:
			for _, b := range n.branches {
				walkExpr(b.cond, visit)
				walkNodes(b.body, visit)
			}
			walkNodes(n.otherwise, visit)
		case forNode:
			walkExpr(n.list, visit)
			walkNodes(n.body, visit)
		}
	}
}

func walkExpr(x expr, visit func(expr)) {
	visit(x)
	switch x := x.(type) {
	case callExpr:
		for _, a := range x.args {
			walkExpr(a, visit)
		}
	case listExpr:
		for _, item := range x.items {
			walkExpr(item, visit)
		}
	case notExpr:
		walkExpr(x.x, visit)
	case binaryExpr:
		walkExpr(x.left, visit)
		walkExpr(x.right, visit)
	case filterExpr:
		walkExpr(x.input, visit)
		for _, a := range x.args {
			walkExpr(a, visit)
		}
	}
}
