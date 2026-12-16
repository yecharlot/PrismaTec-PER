package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateJSONSchemaAcceptsSupportedNestedContract(t *testing.T) {
	schema := []byte(`{"type":"object","properties":{"name":{"type":"string","minLength":2,"maxLength":8},"count":{"type":"integer","minimum":1,"maximum":4},"tags":{"type":"array","items":{"type":"string","enum":["a","b"]}}},"required":["name","count"],"additionalProperties":false}`)
	value := []byte(`{"name":"unit","count":3,"tags":["a","b"]}`)
	if err := ValidateJSONSchema(schema, value); err != nil { t.Fatalf("valid value rejected: %v", err) }
}

func TestValidateJSONSchemaRejectsUnsupportedAndInvalidSchemas(t *testing.T) {
	tests := []struct{name, schema, value string}{
		{"unknown keyword", `{"type":"object","patternProperties":{}}`, `{}`},
		{"schema-valued additional properties", `{"type":"object","additionalProperties":{"type":"string"}}`, `{}`},
		{"missing nested type", `{"type":"object","properties":{"x":{}}}`, `{"x":1}`},
		{"minimum above maximum", `{"type":"number","minimum":5,"maximum":2}`, `3`},
		{"required missing", `{"type":"object","required":["id"],"properties":{}}`, `{}`},
		{"additional property", `{"type":"object","properties":{"id":{"type":"string"}},"additionalProperties":false}`, `{"extra":1}`},
		{"enum mismatch", `{"type":"string","enum":["yes","no"]}`, `"maybe"`},
		{"numeric bound", `{"type":"integer","minimum":2}`, `1`},
		{"fractional integer", `{"type":"integer"}`, `1.5`},
		{"string length", `{"type":"string","minLength":3}`, `"ab"`},
		{"array item type", `{"type":"array","items":{"type":"boolean"}}`, `[true,1]`},
	}
	for _, test := range tests { t.Run(test.name, func(t *testing.T) {
		if err := ValidateJSONSchema([]byte(test.schema), []byte(test.value)); err == nil { t.Fatal("expected rejection") }
	}) }
}

func TestValidateJSONSchemaRejectsDuplicateKeysAndTrailingValues(t *testing.T) {
	tests := []struct{name, schema, value string}{
		{"duplicate schema key", `{"type":"object","type":"string"}`, `{}`},
		{"duplicate argument key", `{"type":"object" }`, `{"x":1,"x":2}`},
		{"nested duplicate", `{"type":"object","properties":{"x":{"type":"object"}}}`, `{"x":{"a":1,"a":2}}`},
		{"trailing argument", `{"type":"integer"}`, `1 2`},
		{"trailing schema", `{"type":"integer"} {}`, `1`},
	}
	for _, test := range tests { t.Run(test.name, func(t *testing.T) {
		if err := ValidateJSONSchema([]byte(test.schema), []byte(test.value)); err == nil { t.Fatal("expected rejection") }
	}) }
}

func TestValidateJSONSchemaEnforcesResourceLimits(t *testing.T) {
	if err := ValidateJSONSchema([]byte(`{"type":"string"}`), []byte(`"`+strings.Repeat("x", maxStringBytes+1)+`"`)); err == nil { t.Fatal("oversized string accepted") }
	if err := ValidateJSONSchema([]byte(`{"type":"object","properties":{}}`), []byte(`{}`)); err != nil { t.Fatal(err) }
	if err := ValidateJSONSchema(bytesOfSize(maxSchemaBytes+1), []byte(`{}`)); err == nil { t.Fatal("oversized schema accepted") }
	if err := ValidateJSONSchema([]byte(`{"type":"object"}`), bytesOfSize(maxArgumentBytes+1)); err == nil { t.Fatal("oversized arguments accepted") }
}

func bytesOfSize(size int) []byte { return []byte(strings.Repeat(" ", size)) }

func TestValidateJSONSchemaDistinguishesZeroNullAndEmptyString(t *testing.T) {
	for _, tc := range []struct{schema, value string; valid bool}{
		{`{"type":"integer"}`, `0`, true},
		{`{"type":"null"}`, `null`, true},
		{`{"type":"string","minLength":1}`, `""`, false},
		{`{"type":"string"}`, `null`, false},
	} {
		err := ValidateJSONSchema(json.RawMessage(tc.schema), json.RawMessage(tc.value))
		if (err == nil) != tc.valid { t.Fatalf("schema=%s value=%s err=%v", tc.schema, tc.value, err) }
	}
}
