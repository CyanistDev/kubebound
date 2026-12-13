package placeholder

import (
	"fmt"
	"strconv"
	"strings"
)

// Expression syntax, lowest to highest precedence:
//
//	or        a or b
//	and       a and b
//	not       not a
//	compare   a == b, !=, <, <=, >, >=, a in [..]
//	pipe      a | filter | filter(arg)
//	primary   "text" 'text' 42 true false [a, b] (expr) var.x item isset(var.x) random.hex(8)

// expr is a parsed expression.
type expr interface{}

type literalExpr struct{ value any }

// pathExpr is a dotted name: var.ram, app.namespace, or a loop item.
type pathExpr struct{ parts []string }

type callExpr struct {
	name string // "isset", "random.hex", …
	args []expr
	key  string // random calls only: stable id of this call in the template
}

type listExpr struct{ items []expr }
type notExpr struct{ x expr }

type binaryExpr struct {
	op          string
	left, right expr
}

type filterExpr struct {
	input expr
	name  string
	args  []expr
}

// functions lists every callable name with its argument count.
var functions = map[string]int{
	"isset":            1,
	"random.hex":       1,
	"random.string":    1,
	"random.lower":     1,
	"random.digits":    1,
	"random.password":  1,
	"random.base64url": 1,
	"random.uuid":      0,
	"random.charset":   2, // random.charset(8, "no-confusing")
}

// reservedNames cannot be used as loop item names.
var reservedNames = map[string]bool{
	"var": true, "app": true, "user": true, "cluster": true, "catalogItem": true,
	"random": true, "isset": true, "and": true, "or": true, "not": true,
	"in": true, "true": true, "false": true,
}

// ---- tokens ----

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokIdent
	tokNumber
	tokString
	tokSymbol
)

type token struct {
	kind tokenKind
	text string // for strings: the unquoted value
}

func tokenize(src string) ([]token, error) {
	var tokens []token
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t':
			i++

		case isLetter(c):
			start := i
			for i < len(src) && (isLetter(src[i]) || isDigit(src[i])) {
				i++
			}
			tokens = append(tokens, token{tokIdent, src[start:i]})

		case isDigit(c):
			start := i
			for i < len(src) && isDigit(src[i]) {
				i++
			}
			tokens = append(tokens, token{tokNumber, src[start:i]})

		case c == '"' || c == '\'':
			value, next, err := readString(src, i)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, token{tokString, value})
			i = next

		default:
			symbol := ""
			for _, s := range []string{"==", "!=", "<=", ">=", "<", ">", ".", "(", ")", "[", "]", ",", "|"} {
				if strings.HasPrefix(src[i:], s) {
					symbol = s
					break
				}
			}
			if symbol == "" {
				return nil, fmt.Errorf("unexpected character %q", c)
			}
			tokens = append(tokens, token{tokSymbol, symbol})
			i += len(symbol)
		}
	}
	return append(tokens, token{kind: tokEOF}), nil
}

// readString reads a quoted string starting at src[start]. Double-quoted
// strings support \" \\ \n \t; single-quoted strings are taken as written.
func readString(src string, start int) (value string, next int, err error) {
	quote := src[start]
	var out strings.Builder
	for i := start + 1; i < len(src); i++ {
		c := src[i]
		if c == quote {
			return out.String(), i + 1, nil
		}
		if c == '\\' && quote == '"' && i+1 < len(src) {
			i++
			switch src[i] {
			case 'n':
				out.WriteByte('\n')
			case 't':
				out.WriteByte('\t')
			default:
				out.WriteByte(src[i])
			}
			continue
		}
		out.WriteByte(c)
	}
	return "", 0, fmt.Errorf("string is not closed")
}

func isLetter(c byte) bool { return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }
func isDigit(c byte) bool  { return c >= '0' && c <= '9' }

// ---- parser ----

type exprParser struct {
	tokens []token
	pos    int
	// randomCount numbers identical random calls so each gets its own key.
	randomCount map[string]int
}

// parseExpr parses one complete expression.
func parseExpr(src string, randomCount map[string]int) (expr, error) {
	tokens, err := tokenize(src)
	if err != nil {
		return nil, err
	}
	p := &exprParser{tokens: tokens, randomCount: randomCount}
	e, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tokEOF {
		return nil, fmt.Errorf("unexpected %q", p.peek().text)
	}
	return e, nil
}

func (p *exprParser) peek() token { return p.tokens[p.pos] }

func (p *exprParser) next() token {
	t := p.tokens[p.pos]
	if t.kind != tokEOF {
		p.pos++
	}
	return t
}

// accept consumes the next token if it is the given symbol or keyword.
func (p *exprParser) accept(text string) bool {
	t := p.peek()
	if (t.kind == tokSymbol || t.kind == tokIdent) && t.text == text {
		p.pos++
		return true
	}
	return false
}

func (p *exprParser) expect(symbol string) error {
	if !p.accept(symbol) {
		return fmt.Errorf("expected %q", symbol)
	}
	return nil
}

func (p *exprParser) parseOr() (expr, error) {
	left, err := p.parseAnd()
	for err == nil && p.accept("or") {
		var right expr
		right, err = p.parseAnd()
		left = binaryExpr{"or", left, right}
	}
	return left, err
}

func (p *exprParser) parseAnd() (expr, error) {
	left, err := p.parseNot()
	for err == nil && p.accept("and") {
		var right expr
		right, err = p.parseNot()
		left = binaryExpr{"and", left, right}
	}
	return left, err
}

func (p *exprParser) parseNot() (expr, error) {
	if p.accept("not") {
		x, err := p.parseNot()
		return notExpr{x}, err
	}
	return p.parseCompare()
}

func (p *exprParser) parseCompare() (expr, error) {
	left, err := p.parsePipe()
	if err != nil {
		return nil, err
	}
	for _, op := range []string{"==", "!=", "<=", ">=", "<", ">", "in"} {
		if p.accept(op) {
			right, err := p.parsePipe()
			return binaryExpr{op, left, right}, err
		}
	}
	return left, nil
}

func (p *exprParser) parsePipe() (expr, error) {
	x, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	for p.accept("|") {
		name := p.next()
		if name.kind != tokIdent {
			return nil, fmt.Errorf("expected a filter name after |")
		}
		want, known := filters[name.text]
		if !known {
			return nil, fmt.Errorf("unknown filter %q", name.text)
		}
		var args []expr
		if p.accept("(") {
			if args, err = p.parseArgs(); err != nil {
				return nil, err
			}
		}
		if len(args) != want {
			return nil, fmt.Errorf("filter %s needs %d argument(s)", name.text, want)
		}
		x = filterExpr{x, name.text, args}
	}
	return x, nil
}

func (p *exprParser) parsePrimary() (expr, error) {
	t := p.next()
	switch t.kind {
	case tokString:
		return literalExpr{t.text}, nil
	case tokNumber:
		n, err := strconv.Atoi(t.text)
		return literalExpr{n}, err
	case tokIdent:
		switch t.text {
		case "true":
			return literalExpr{true}, nil
		case "false":
			return literalExpr{false}, nil
		}
		return p.parseNameOrCall(t.text)
	case tokSymbol:
		switch t.text {
		case "(":
			x, err := p.parseOr()
			if err != nil {
				return nil, err
			}
			return x, p.expect(")")
		case "[":
			items, err := p.parseList()
			return listExpr{items}, err
		}
	}
	if t.kind == tokEOF {
		return nil, fmt.Errorf("expression ends too early")
	}
	return nil, fmt.Errorf("unexpected %q", t.text)
}

func (p *exprParser) parseNameOrCall(first string) (expr, error) {
	parts := []string{first}
	for p.accept(".") {
		t := p.next()
		if t.kind != tokIdent {
			return nil, fmt.Errorf("expected a name after %q", strings.Join(parts, ".")+".")
		}
		parts = append(parts, t.text)
	}
	name := strings.Join(parts, ".")

	if !p.accept("(") {
		if parts[0] == "random" {
			return nil, fmt.Errorf("%s needs parentheses, e.g. random.hex(16)", name)
		}
		return pathExpr{parts}, nil
	}

	want, known := functions[name]
	if !known {
		return nil, fmt.Errorf("unknown function %q", name)
	}
	args, err := p.parseArgs()
	if err != nil {
		return nil, err
	}
	if len(args) != want {
		return nil, fmt.Errorf("%s needs %d argument(s)", name, want)
	}

	call := callExpr{name: name, args: args}
	if strings.HasPrefix(name, "random.") {
		// Random arguments must be literals so the call has a stable key.
		var shown []string
		for _, a := range args {
			lit, ok := a.(literalExpr)
			if !ok {
				return nil, fmt.Errorf("%s: arguments must be plain numbers or strings", name)
			}
			shown = append(shown, fmt.Sprintf("%#v", lit.value))
		}
		signature := name + "(" + strings.Join(shown, ",") + ")"
		p.randomCount[signature]++
		call.key = fmt.Sprintf("%s#%d", signature, p.randomCount[signature])
	}
	return call, nil
}

// parseArgs reads "a, b)" after an opening parenthesis.
func (p *exprParser) parseArgs() ([]expr, error) { return p.parseItems(")") }

// parseList reads "a, b]" after an opening bracket.
func (p *exprParser) parseList() ([]expr, error) { return p.parseItems("]") }

// parseItems reads comma-separated expressions up to and including the closing token.
func (p *exprParser) parseItems(closing string) ([]expr, error) {
	var items []expr
	if p.accept(closing) {
		return items, nil
	}
	for {
		item, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		if p.accept(closing) {
			return items, nil
		}
		if err := p.expect(","); err != nil {
			return nil, err
		}
	}
}
