package per

import (
	"encoding/json"
	"testing"
)

func TestZyrionValueDomain(t *testing.T) {
	tests := []struct {
		value ZyrionValue
		name  string
	}{
		{ZyrionFalse, "False"},
		{ZyrionTrue, "True"},
		{ZyrionIndeterminate, "Indeterminate"},
	}
	for _, test := range tests {
		if !test.value.Valid() {
			t.Fatalf("%d should be valid", test.value)
		}
		if got := test.value.String(); got != test.name {
			t.Fatalf("String()=%q, want %q", got, test.name)
		}
		encoded, err := json.Marshal(test.value)
		if err != nil {
			t.Fatalf("Marshal(%d): %v", test.value, err)
		}
		var decoded ZyrionValue
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatalf("Unmarshal(%s): %v", encoded, err)
		}
		if decoded != test.value {
			t.Fatalf("round trip=%d, want %d", decoded, test.value)
		}
	}
}

func TestZyrionValueRejectsInvalidAndBooleanJSON(t *testing.T) {
	for _, raw := range []string{"-1", "3", "255", "true", "false", "null", `"1"`, "1.0"} {
		var value ZyrionValue
		if err := json.Unmarshal([]byte(raw), &value); err == nil {
			t.Errorf("Unmarshal(%s) unexpectedly succeeded", raw)
		}
	}
	if ZyrionValue(3).Valid() {
		t.Fatal("out-of-domain value must be invalid")
	}
	if _, err := json.Marshal(ZyrionValue(3)); err == nil {
		t.Fatal("Marshal accepted out-of-domain value")
	}
}

func TestParseZyrionValue(t *testing.T) {
	for raw, want := range map[string]ZyrionValue{
		"0": ZyrionFalse,
		"1": ZyrionTrue,
		"2": ZyrionIndeterminate,
	} {
		got, err := ParseZyrionValue(raw)
		if err != nil {
			t.Fatalf("ParseZyrionValue(%q): %v", raw, err)
		}
		if got != want {
			t.Fatalf("ParseZyrionValue(%q)=%d, want %d", raw, got, want)
		}
	}
}
