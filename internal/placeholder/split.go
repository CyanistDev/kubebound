package placeholder

import (
	"errors"
	"fmt"
	"strings"
)

const (
	openDelim   = "${{"
	closeDelim  = "}}"
	escapedOpen = "$${{"
)

// segment is either literal text or the inside of one ${{ ... }} tag.
// split always returns text, tag, text, tag, …, text (texts may be empty).
type segment struct {
	isTag bool
	text  string
	line  int
}

// split cuts a template into literal text and tags.
func split(text string) ([]segment, error) {
	var segments []segment
	var literal strings.Builder
	line, literalLine := 1, 1

	for i := 0; i < len(text); {
		rest := text[i:]
		switch {
		case strings.HasPrefix(rest, escapedOpen):
			literal.WriteString(openDelim)
			i += len(escapedOpen)

		case strings.HasPrefix(rest, openDelim):
			start := i + len(openDelim)
			end, err := findClose(text, start)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			segments = append(segments,
				segment{text: literal.String(), line: literalLine},
				segment{isTag: true, text: strings.TrimSpace(text[start:end]), line: line})
			literal.Reset()
			literalLine = line
			i = end + len(closeDelim)

		default:
			if text[i] == '\n' {
				line++
			}
			literal.WriteByte(text[i])
			i++
		}
	}
	segments = append(segments, segment{text: literal.String(), line: literalLine})
	trimStandaloneTags(segments)
	return segments, nil
}

// findClose returns the index of the "}}" that ends a tag, skipping quoted strings.
// Tags must end on the line they start.
func findClose(text string, start int) (int, error) {
	var quote byte
	for i := start; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '\n':
			return 0, errors.New("placeholder must be closed with }} on the same line")
		case quote != 0:
			if c == '\\' && quote == '"' {
				i++ // skip escaped character
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case strings.HasPrefix(text[i:], closeDelim):
			return i, nil
		}
	}
	return 0, errors.New("placeholder is not closed with }}")
}

// trimStandaloneTags removes the whole line around block tags that stand on
// a line of their own (only spaces around them), like a Mustache "standalone tag".
func trimStandaloneTags(segments []segment) {
	// First decide on the original text, then trim; the trims of neighbouring
	// tags touch different ends of the text between them.
	standalone := make([]bool, len(segments))
	for k := 1; k < len(segments); k += 2 {
		if keyword(segments[k].text) == "" {
			continue // value tags are never standalone
		}
		before := segments[k-1].text
		lineStart := strings.LastIndexByte(before, '\n')
		beforeBlank := strings.TrimLeft(before[lineStart+1:], " \t") == ""
		atLineStart := beforeBlank && (lineStart >= 0 || k == 1)

		after := segments[k+1].text
		lineEnd := strings.IndexByte(after, '\n')
		restOfLine := after
		if lineEnd >= 0 {
			restOfLine = after[:lineEnd]
		}
		afterBlank := strings.TrimRight(restOfLine, " \t\r") == ""
		atLineEnd := afterBlank && (lineEnd >= 0 || k+1 == len(segments)-1)

		standalone[k] = atLineStart && atLineEnd
	}

	for k := 1; k < len(segments); k += 2 {
		if !standalone[k] {
			continue
		}
		before := segments[k-1].text
		segments[k-1].text = before[:strings.LastIndexByte(before, '\n')+1]

		after := segments[k+1].text
		if lineEnd := strings.IndexByte(after, '\n'); lineEnd >= 0 {
			segments[k+1].text = after[lineEnd+1:]
		} else {
			segments[k+1].text = ""
		}
	}
}

// keyword returns the block keyword of a tag, or "" for a value tag.
func keyword(tag string) string {
	switch {
	case tag == "end":
		return "end"
	case tag == "else":
		return "else"
	case strings.HasPrefix(tag, "else if "):
		return "else if"
	case strings.HasPrefix(tag, "if "):
		return "if"
	case strings.HasPrefix(tag, "for "):
		return "for"
	case strings.HasPrefix(tag, "#"):
		return "#"
	default:
		return ""
	}
}
