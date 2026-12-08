// ES: Representación simbólica mínima de LispAI. Los valores son datos; construir
// una forma no la evalúa ni concede acceso a capacidades del host.
// EN: Minimal LispAI symbolic representation. Values are data; constructing a form
// does not evaluate it or grant access to host capabilities.
package per

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// LispValue is a closed set of immutable-by-interface LispAI data forms.
type LispValue interface {
	isLispValue()
}

// LispSymbol is a validated symbolic identifier.
type LispSymbol struct{ name string }

func (LispSymbol) isLispValue() {}

// NewLispSymbol creates a symbol without reader delimiters or whitespace.
func NewLispSymbol(name string) (LispSymbol, error) {
	if name == "" {
		return LispSymbol{}, fmt.Errorf("per: LispAI symbol cannot be empty")
	}
	if name == "nil" || isLispIntegerToken(name) {
		return LispSymbol{}, fmt.Errorf("per: LispAI symbol %q is reserved by the reader", name)
	}
	for _, r := range name {
		if unicode.IsSpace(r) || strings.ContainsRune("()\"';", r) {
			return LispSymbol{}, fmt.Errorf("per: invalid character in LispAI symbol %q", name)
		}
	}
	return LispSymbol{name: name}, nil
}

// Name returns the symbol's identifier.
func (s LispSymbol) Name() string { return s.name }

// LispString is a string literal in a LispAI form.
type LispString struct{ value string }

func (LispString) isLispValue() {}

// NewLispString creates a string literal.
func NewLispString(value string) LispString { return LispString{value: value} }

// Value returns the literal string.
func (s LispString) Value() string { return s.value }

// LispInteger is a signed 64-bit integer literal.
type LispInteger struct{ value int64 }

func (LispInteger) isLispValue() {}

// NewLispInteger creates an integer literal.
func NewLispInteger(value int64) LispInteger { return LispInteger{value: value} }

// Value returns the integer literal.
func (n LispInteger) Value() int64 { return n.value }

// LispList is an ordered symbolic form. Its elements are never exposed by reference.
type LispList struct{ elements []LispValue }

func (LispList) isLispValue() {}

// NewLispList creates a list and copies its elements.
func NewLispList(elements ...LispValue) (LispList, error) {
	copied := append([]LispValue(nil), elements...)
	for i, element := range copied {
		if element == nil {
			return LispList{}, fmt.Errorf("per: LispAI list element %d is nil", i)
		}
	}
	return LispList{elements: copied}, nil
}

// Elements returns a defensive copy of the list elements.
func (l LispList) Elements() []LispValue {
	return append([]LispValue(nil), l.elements...)
}

// LispNil represents the empty list / nil value.
type LispNil struct{}

func (LispNil) isLispValue() {}

// FormatLispValue returns the canonical representation of a symbolic value.
// It serializes data only; it never evaluates the resulting form.
func FormatLispValue(value LispValue) (string, error) {
	switch value := value.(type) {
	case LispSymbol:
		if value.name == "" {
			return "", fmt.Errorf("per: invalid zero-value LispAI symbol")
		}
		return value.name, nil
	case LispString:
		return strconv.Quote(value.value), nil
	case LispInteger:
		return strconv.FormatInt(value.value, 10), nil
	case LispNil:
		return "nil", nil
	case LispList:
		parts := make([]string, len(value.elements))
		for i, element := range value.elements {
			formatted, err := FormatLispValue(element)
			if err != nil {
				return "", fmt.Errorf("per: format LispAI list element %d: %w", i, err)
			}
			parts[i] = formatted
		}
		return "(" + strings.Join(parts, " ") + ")", nil
	default:
		return "", fmt.Errorf("per: unsupported or nil LispAI value %T", value)
	}
}
