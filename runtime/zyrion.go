// Package per: Zyrion's primitive three-valued result domain.
//
// ES: El valor indeterminado es un resultado de primera clase; nunca se convierte
// implícitamente a bool. La resolución fractal y los operadores se implementan
// separadamente para mantener explícita su semántica.
// EN: Indeterminate is a first-class result and is never implicitly coerced to bool.
// Fractal resolution and logical operators are implemented separately so their
// semantics remain explicit.
package per

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

// ZyrionValue is one of Zyrion's three decision outcomes.
type ZyrionValue uint8

const (
	ZyrionFalse         ZyrionValue = 0
	ZyrionTrue          ZyrionValue = 1
	ZyrionIndeterminate ZyrionValue = 2
)

// Valid reports whether v belongs to Zyrion's closed three-value domain.
func (v ZyrionValue) Valid() bool {
	return v == ZyrionFalse || v == ZyrionTrue || v == ZyrionIndeterminate
}

// String returns the stable symbolic name of a valid value.
func (v ZyrionValue) String() string {
	switch v {
	case ZyrionFalse:
		return "False"
	case ZyrionTrue:
		return "True"
	case ZyrionIndeterminate:
		return "Indeterminate"
	default:
		return fmt.Sprintf("ZyrionValue(%d)", uint8(v))
	}
}

// MarshalJSON encodes a Zyrion value as its canonical numeric representation.
func (v ZyrionValue) MarshalJSON() ([]byte, error) {
	if !v.Valid() {
		return nil, fmt.Errorf("per: invalid Zyrion value %d", uint8(v))
	}
	return strconv.AppendUint(nil, uint64(v), 10), nil
}

// UnmarshalJSON accepts only the canonical integer values 0, 1, and 2.
func (v *ZyrionValue) UnmarshalJSON(data []byte) error {
	if v == nil {
		return fmt.Errorf("per: cannot unmarshal Zyrion value into nil receiver")
	}
	trimmed := bytes.TrimSpace(data)
	n, err := strconv.ParseUint(string(trimmed), 10, 8)
	if err != nil {
		return fmt.Errorf("per: invalid Zyrion value: %w", err)
	}
	candidate := ZyrionValue(n)
	if !candidate.Valid() {
		return fmt.Errorf("per: invalid Zyrion value %d", n)
	}
	*v = candidate
	return nil
}

// ParseZyrionValue parses the canonical numeric representation "0", "1", or "2".
func ParseZyrionValue(raw string) (ZyrionValue, error) {
	var value ZyrionValue
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return ZyrionIndeterminate, err
	}
	return value, nil
}
