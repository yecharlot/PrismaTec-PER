// ES: Parser LispAI acotado. Analiza datos simbólicos; nunca evalúa formas.
// EN: Bounded LispAI reader. It parses symbolic data and never evaluates forms.
package per

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// LispParseOptions bounds parser resource consumption.
type LispParseOptions struct {
	MaxInputBytes int
	MaxDepth      int
	MaxTokens     int
	MaxTokenBytes int
}

// DefaultLispParseOptions returns conservative defaults for untrusted input.
func DefaultLispParseOptions() LispParseOptions {
	return LispParseOptions{
		MaxInputBytes: 1 << 20,
		MaxDepth:      128,
		MaxTokens:     100_000,
		MaxTokenBytes: 64 << 10,
	}
}

// ParseLispValue parses exactly one LispAI form without evaluating it.
// Supported syntax: lists, symbols, nil, signed base-10 integers, quoted strings,
// and semicolon-to-end-of-line comments.
func ParseLispValue(source string, options LispParseOptions) (LispValue, error) {
	defaults := DefaultLispParseOptions()
	if options.MaxInputBytes <= 0 {
		options.MaxInputBytes = defaults.MaxInputBytes
	}
	if options.MaxDepth <= 0 {
		options.MaxDepth = defaults.MaxDepth
	}
	if options.MaxTokens <= 0 {
		options.MaxTokens = defaults.MaxTokens
	}
	if options.MaxTokenBytes <= 0 {
		options.MaxTokenBytes = defaults.MaxTokenBytes
	}
	if len(source) > options.MaxInputBytes {
		return nil, fmt.Errorf("per: LispAI input exceeds %d bytes", options.MaxInputBytes)
	}
	if !utf8.ValidString(source) {
		return nil, fmt.Errorf("per: LispAI input is not valid UTF-8")
	}
	parser := lispParser{source: source, options: options}
	parser.skipSpaceAndComments()
	value, err := parser.readValue(0)
	if err != nil {
		return nil, err
	}
	parser.skipSpaceAndComments()
	if parser.pos != len(parser.source) {
		return nil, fmt.Errorf("per: unexpected trailing LispAI input at byte %d", parser.pos)
	}
	return value, nil
}

type lispParser struct {
	source  string
	pos     int
	tokens  int
	options LispParseOptions
}

func (p *lispParser) skipSpaceAndComments() {
	for p.pos < len(p.source) {
		r, size := utf8.DecodeRuneInString(p.source[p.pos:])
		if unicode.IsSpace(r) {
			p.pos += size
			continue
		}
		if r == ';' {
			for p.pos < len(p.source) {
				if p.source[p.pos] == '\n' {
					break
				}
				_, n := utf8.DecodeRuneInString(p.source[p.pos:])
				p.pos += n
			}
			continue
		}
		break
	}
}

func (p *lispParser) nextToken() (string, error) {
	p.skipSpaceAndComments()
	if p.pos >= len(p.source) {
		return "", fmt.Errorf("per: unexpected end of LispAI input")
	}
	if p.source[p.pos] == '(' || p.source[p.pos] == ')' || p.source[p.pos] == '\'' {
		token := p.source[p.pos : p.pos+1]
		p.pos++
		return token, p.countToken(token)
	}
	if p.source[p.pos] == '"' {
		start := p.pos
		p.pos++
		escaped := false
		for p.pos < len(p.source) {
			ch := p.source[p.pos]
			p.pos++
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				token := p.source[start:p.pos]
				if len(token) > p.options.MaxTokenBytes {
					return "", fmt.Errorf("per: LispAI token exceeds %d bytes", p.options.MaxTokenBytes)
				}
				return token, p.countToken(token)
			}
		}
		return "", fmt.Errorf("per: unterminated LispAI string at byte %d", start)
	}
	start := p.pos
	for p.pos < len(p.source) {
		r, size := utf8.DecodeRuneInString(p.source[p.pos:])
		if unicode.IsSpace(r) || r == '(' || r == ')' || r == ';' {
			break
		}
		p.pos += size
		if p.pos-start > p.options.MaxTokenBytes {
			return "", fmt.Errorf("per: LispAI token exceeds %d bytes", p.options.MaxTokenBytes)
		}
	}
	if p.pos == start {
		return "", fmt.Errorf("per: invalid LispAI token at byte %d", p.pos)
	}
	token := p.source[start:p.pos]
	return token, p.countToken(token)
}

func (p *lispParser) countToken(token string) error {
	p.tokens++
	if p.tokens > p.options.MaxTokens {
		return fmt.Errorf("per: LispAI token budget exceeded (%d)", p.options.MaxTokens)
	}
	return nil
}

func (p *lispParser) readValue(depth int) (LispValue, error) {
	if depth > p.options.MaxDepth {
		return nil, fmt.Errorf("per: LispAI nesting exceeds depth limit %d", p.options.MaxDepth)
	}
	token, err := p.nextToken()
	if err != nil {
		return nil, err
	}
	switch token {
	case ")":
		return nil, fmt.Errorf("per: unexpected ')' in LispAI form")
	case "'":
		quoted, err := p.readValue(depth + 1)
		if err != nil {
			return nil, fmt.Errorf("per: quote requires one following form: %w", err)
		}
		quote, _ := NewLispSymbol("quote")
		return NewLispList(quote, quoted)
	case "(":
		elements := make([]LispValue, 0)
		for {
			p.skipSpaceAndComments()
			if p.pos >= len(p.source) {
				return nil, fmt.Errorf("per: unterminated LispAI list")
			}
			if p.source[p.pos] == ')' {
				p.pos++
				if err := p.countToken(")"); err != nil {
					return nil, err
				}
				return NewLispList(elements...)
			}
			value, err := p.readValue(depth + 1)
			if err != nil {
				return nil, err
			}
			elements = append(elements, value)
		}
	default:
		if strings.HasPrefix(token, "\"") {
			value, err := strconv.Unquote(token)
			if err != nil {
				return nil, fmt.Errorf("per: invalid LispAI string: %w", err)
			}
			return NewLispString(value), nil
		}
		if token == "nil" {
			return LispNil{}, nil
		}
		if isLispIntegerToken(token) {
			value, err := strconv.ParseInt(token, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("per: invalid LispAI integer %q: %w", token, err)
			}
			return NewLispInteger(value), nil
		}
		return NewLispSymbol(token)
	}
}

func isLispIntegerToken(token string) bool {
	if token == "" {
		return false
	}
	start := 0
	if token[0] == '-' {
		if len(token) == 1 {
			return false
		}
		start = 1
	}
	for i := start; i < len(token); i++ {
		if token[i] < '0' || token[i] > '9' {
			return false
		}
	}
	return true
}
