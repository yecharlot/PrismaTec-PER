package mcp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestValidateToolArgumentsSupportsNestedSchemaConstraints(t *testing.T) {
	schema := json.RawMessage(`{
		"type":"object",
		"properties":{
			"device":{"type":"object","properties":{
				"id":{"type":"string","minLength":3,"maxLength":12},
				"active":{"type":"boolean"}
			},"required":["id","active"],"additionalProperties":false},
			"priority":{"type":"integer","minimum":1,"maximum":5},
			"mode":{"type":"string","enum":["read","inspect"]},
			"tags":{"type":"array","items":{"type":"string","maxLength":8}}
		},
		"required":["device","priority","mode"],
		"additionalProperties":false
	}`)
	valid := json.RawMessage(`{"device":{"id":"DVC-42","active":true},"priority":3,"mode":"read","tags":["cold","fragile"]}`)
	if err := validateToolArguments(schema, valid); err != nil {
		t.Fatalf("valid nested arguments rejected: %v", err)
	}
}

func TestValidateToolArgumentsRejectsNestedAndConstraintViolations(t *testing.T) {
	schema := json.RawMessage(`{
		"type":"object",
		"properties":{
			"device":{"type":"object","properties":{"id":{"type":"string","minLength":3}},"required":["id"],"additionalProperties":false},
			"priority":{"type":"integer","minimum":1,"maximum":5},
			"mode":{"type":"string","enum":["read","inspect"]}
		},
		"required":["device","priority","mode"],
		"additionalProperties":false
	}`)
	cases := []struct{ name, arguments string }{
		{"missing nested required", `{"device":{},"priority":3,"mode":"read"}`},
		{"nested additional property", `{"device":{"id":"abc","secret":true},"priority":3,"mode":"read"}`},
		{"minimum", `{"device":{"id":"abc"},"priority":0,"mode":"read"}`},
		{"maximum", `{"device":{"id":"abc"},"priority":6,"mode":"read"}`},
		{"fractional integer", `{"device":{"id":"abc"},"priority":2.5,"mode":"read"}`},
		{"enum", `{"device":{"id":"abc"},"priority":3,"mode":"delete"}`},
		{"short string", `{"device":{"id":"x"},"priority":3,"mode":"read"}`},
		{"top-level additional property", `{"device":{"id":"abc"},"priority":3,"mode":"read","admin":true}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if err := validateToolArguments(schema, json.RawMessage(testCase.arguments)); err == nil {
				t.Fatal("expected invalid arguments to be rejected")
			}
		})
	}
}

func TestValidateToolArgumentsFailsClosedOnUnsupportedSchema(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","pattern":"^safe$"}}}`)
	err := validateToolArguments(schema, json.RawMessage(`{"query":"safe"}`))
	if err == nil || !strings.Contains(err.Error(), "unsupported schema keyword") {
		t.Fatalf("expected unsupported keyword rejection, got %v", err)
	}
}

func TestValidateToolArgumentsRejectsDuplicateKeysAndOversizedInputs(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}}}`)
	if err := validateToolArguments(schema, json.RawMessage(`{"query":"first","query":"second"}`)); err == nil {
		t.Fatal("expected duplicate argument key rejection")
	}
	if err := validateToolArguments(json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","minLength":1,"maxLength":5}}}`), json.RawMessage(`{"query":"too-long"}`)); err == nil {
		t.Fatal("expected string length rejection")
	}
	if err := validateToolArguments(schema, json.RawMessage(strings.Repeat(" ", maxToolArgumentsBytes+1))); err == nil {
		t.Fatal("expected oversized argument rejection")
	}
}

func TestValidateToolArgumentsAllowsUnspecifiedAdditionalProperties(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}`)
	arguments := json.RawMessage(`{"query":"inventory","locale":"es"}`)
	if err := validateToolArguments(schema, arguments); err != nil {
		t.Fatalf("JSON Schema default additionalProperties behavior was not preserved: %v", err)
	}
}

func TestValidateToolArgumentsRejectsMalformedSchemaDefinitions(t *testing.T) {
	cases := []string{
		`{"type":"object","required":["missing"]}`,
		`{"type":"object","properties":{"x":{"type":"string","minLength":9,"maxLength":2}}}`,
		`{"type":"object","properties":{"x":{"type":"array","items":{"type":"string","pattern":"x"}}}}`,
		`{"type":["object","null"]}`,
	}
	for _, raw := range cases {
		if err := validateToolArguments(json.RawMessage(raw), json.RawMessage(`{}`)); err == nil {
			t.Fatalf("expected malformed/unsupported schema rejection: %s", raw)
		}
	}
}

func TestValidateToolArgumentsBoundsObjectMembersAndKeys(t *testing.T) {
	schema := json.RawMessage(`{"type":"object"}`)
	var arguments strings.Builder
	arguments.WriteString("{")
	for i := 0; i <= maxSchemaProperties; i++ {
		if i > 0 {
			arguments.WriteString(",")
		}
		arguments.WriteString(fmt.Sprintf(`"k%d":null`, i))
	}
	arguments.WriteString("}")
	if err := validateToolArguments(schema, json.RawMessage(arguments.String())); err == nil {
		t.Fatal("expected object member limit to be enforced")
	}

	longKey := strings.Repeat("k", maxArgumentStringBytes+1)
	largeKeyArguments := json.RawMessage(fmt.Sprintf(`{%q:null}`, longKey))
	if err := validateToolArguments(schema, largeKeyArguments); err == nil {
		t.Fatal("expected object key length limit to be enforced")
	}
}

func TestValidateToolArgumentsDoesNotRoundLargeFractionalIntegers(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"value":{"type":"integer"}},"required":["value"]}`)
	arguments := json.RawMessage(`{"value":9007199254740993.1}`)
	if err := validateToolArguments(schema, arguments); err == nil {
		t.Fatal("fractional value rounded by floating-point conversion was accepted as an integer")
	}
}
