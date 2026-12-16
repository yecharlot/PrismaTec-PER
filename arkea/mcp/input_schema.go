package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	maxSchemaBytes = 64 * 1024
	maxArgumentBytes = 256 * 1024
	maxSchemaDepth = 16
	maxObjectProperties = 128
	maxArrayItems = 1024
	maxStringBytes = 64 * 1024
)

var supportedSchemaKeywords = map[string]struct{}{
	"type": {}, "properties": {}, "required": {}, "additionalProperties": {},
	"items": {}, "enum": {}, "minimum": {}, "maximum": {},
	"minLength": {}, "maxLength": {},
}

// ValidateJSONSchema validates a JSON value against ARKEA's bounded JSON Schema
// subset. Unknown keywords and duplicate object keys fail closed.
func validateToolArguments(rawSchema, rawValue []byte) error { return ValidateJSONSchema(rawSchema, rawValue) }

func ValidateJSONSchema(rawSchema, rawValue []byte) error {
	if len(rawSchema) == 0 || len(rawSchema) > maxSchemaBytes {
		return fmt.Errorf("schema size is outside the supported limit")
	}
	if len(rawValue) == 0 || len(rawValue) > maxArgumentBytes {
		return fmt.Errorf("argument payload size is outside the supported limit")
	}
	if err := rejectDuplicateJSONKeys(rawSchema); err != nil {
		return fmt.Errorf("invalid schema JSON: %w", err)
	}
	if err := rejectDuplicateJSONKeys(rawValue); err != nil {
		return fmt.Errorf("invalid argument JSON: %w", err)
	}
	var schema any
	if err := decodeSingleJSON(rawSchema, &schema); err != nil {
		return fmt.Errorf("invalid schema JSON: %w", err)
	}
	if err := validateSchemaDefinition(schema, 0); err != nil {
		return err
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(rawValue))
	decoder.UseNumber()
	if err := decodeSingleJSONDecoder(decoder, &value); err != nil {
		return fmt.Errorf("invalid argument JSON: %w", err)
	}
	return validateSchemaValue(schema.(map[string]any), value, "$", 0)
}

func decodeSingleJSON(raw []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return decodeSingleJSONDecoder(decoder, target)
}

func decodeSingleJSONDecoder(decoder *json.Decoder, target any) error {
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("multiple JSON values")
		}
		return err
	}
	return nil
}

// rejectDuplicateJSONKeys performs a bounded token walk before decoding into maps,
// because encoding/json otherwise silently accepts duplicate object member names.
func rejectDuplicateJSONKeys(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := walkJSONValue(decoder, 0); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return fmt.Errorf("multiple JSON values")
		}
		return err
	}
	return nil
}

func walkJSONValue(decoder *json.Decoder, depth int) error {
	if depth > maxSchemaDepth+2 {
		return fmt.Errorf("JSON nesting exceeds limit")
	}
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, compound := token.(json.Delim)
	if !compound {
		if text, ok := token.(string); ok && len(text) > maxStringBytes {
			return fmt.Errorf("JSON string exceeds limit")
		}
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		count := 0
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return fmt.Errorf("object member name is not a string")
			}
			if len(key) > maxStringBytes { return fmt.Errorf("JSON object member name exceeds limit") }
			if _, duplicate := seen[key]; duplicate {
				return fmt.Errorf("duplicate object member %q", key)
			}
			seen[key] = struct{}{}
			count++
			if count > maxObjectProperties {
				return fmt.Errorf("object property count exceeds limit")
			}
			if err := walkJSONValue(decoder, depth+1); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim('}') {
			return fmt.Errorf("malformed JSON object")
		}
	case '[':
		count := 0
		for decoder.More() {
			count++
			if count > maxArrayItems {
				return fmt.Errorf("array item count exceeds limit")
			}
			if err := walkJSONValue(decoder, depth+1); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim(']') {
			return fmt.Errorf("malformed JSON array")
		}
	default:
		return fmt.Errorf("unexpected JSON delimiter")
	}
	return nil
}

func validateSchemaDefinition(value any, depth int) error {
	if depth > maxSchemaDepth {
		return fmt.Errorf("schema nesting exceeds limit")
	}
	schema, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf("schema at depth %d must be an object", depth)
	}
	for key := range schema {
		if _, supported := supportedSchemaKeywords[key]; !supported {
			return fmt.Errorf("schema-unsupported: keyword %q is not supported", key)
		}
	}
	typeName, ok := schema["type"].(string)
	if !ok {
		return fmt.Errorf("schema at depth %d requires one supported type", depth)
	}
	switch typeName {
	case "object", "string", "number", "integer", "boolean", "array", "null":
	default:
		return fmt.Errorf("schema-unsupported: type %q is not supported", typeName)
	}
	if rawProperties, exists := schema["properties"]; exists {
		if typeName != "object" {
			return fmt.Errorf("properties is valid only for object schemas")
		}
		properties, ok := rawProperties.(map[string]any)
		if !ok || len(properties) > maxObjectProperties {
			return fmt.Errorf("properties must be a bounded object")
		}
		for name, child := range properties {
			if strings.TrimSpace(name) == "" {
				return fmt.Errorf("property names cannot be empty")
			}
			if err := validateSchemaDefinition(child, depth+1); err != nil {
				return fmt.Errorf("property %q: %w", name, err)
			}
		}
	}
	if rawRequired, exists := schema["required"]; exists {
		if typeName != "object" {
			return fmt.Errorf("required is valid only for object schemas")
		}
		required, ok := rawRequired.([]any)
		if !ok || len(required) > maxObjectProperties {
			return fmt.Errorf("required must be a bounded array of strings")
		}
		seen := make(map[string]struct{}, len(required))
		for _, item := range required {
			name, ok := item.(string)
			if !ok || strings.TrimSpace(name) == "" {
				return fmt.Errorf("required entries must be non-empty strings")
			}
			if _, duplicate := seen[name]; duplicate {
				return fmt.Errorf("required contains duplicate property %q", name)
			}
			seen[name] = struct{}{}
		}
	}
	if rawAdditional, exists := schema["additionalProperties"]; exists {
		if typeName != "object" {
			return fmt.Errorf("additionalProperties is valid only for object schemas")
		}
		if _, ok := rawAdditional.(bool); !ok {
			return fmt.Errorf("schema-unsupported: schema-valued additionalProperties is not supported")
		}
	}
	if rawItems, exists := schema["items"]; exists {
		if typeName != "array" {
			return fmt.Errorf("items is valid only for array schemas")
		}
		if err := validateSchemaDefinition(rawItems, depth+1); err != nil {
			return fmt.Errorf("array items: %w", err)
		}
	}
	if rawEnum, exists := schema["enum"]; exists {
		values, ok := rawEnum.([]any)
		if !ok || len(values) == 0 || len(values) > maxArrayItems {
			return fmt.Errorf("enum must be a non-empty bounded array")
		}
	}
	for _, key := range []string{"minimum", "maximum"} {
		if raw, exists := schema[key]; exists {
			if typeName != "number" && typeName != "integer" {
				return fmt.Errorf("%s is valid only for numeric schemas", key)
			}
			if _, ok := raw.(json.Number); !ok {
				return fmt.Errorf("%s must be a JSON number", key)
			}
		}
	}
	for _, key := range []string{"minLength", "maxLength"} {
		if raw, exists := schema[key]; exists {
			if typeName != "string" {
				return fmt.Errorf("%s is valid only for string schemas", key)
			}
			number, ok := raw.(json.Number)
			if !ok {
				return fmt.Errorf("%s must be a non-negative integer", key)
			}
			if _, ok := new(big.Int).SetString(string(number), 10); !ok || strings.HasPrefix(string(number), "-") {
				return fmt.Errorf("%s must be a non-negative integer", key)
			}
		}
	}
	if min, ok := schema["minimum"].(json.Number); ok {
		if max, exists := schema["maximum"].(json.Number); exists && compareJSONNumbers(min, max) > 0 {
			return fmt.Errorf("minimum exceeds maximum")
		}
	}
	if min, ok := schema["minLength"].(json.Number); ok {
		if max, exists := schema["maxLength"].(json.Number); exists && compareJSONNumbers(min, max) > 0 {
			return fmt.Errorf("minLength exceeds maxLength")
		}
	}
	return nil
}

func validateSchemaValue(schema map[string]any, value any, path string, depth int) error {
	if depth > maxSchemaDepth {
		return fmt.Errorf("%s: value nesting exceeds limit", path)
	}
	typeName := schema["type"].(string)
	valid := false
	switch typeName {
	case "object":
		object, ok := value.(map[string]any)
		if !ok { return fmt.Errorf("%s: expected object", path) }
		properties := map[string]any{}
		if raw, ok := schema["properties"].(map[string]any); ok { properties = raw }
		if required, ok := schema["required"].([]any); ok {
			for _, rawName := range required {
				name := rawName.(string)
				if _, exists := object[name]; !exists { return fmt.Errorf("%s.%s: required property is missing", path, name) }
			}
		}
		additional, _ := schema["additionalProperties"].(bool)
		for name, item := range object {
			child, declared := properties[name]
			if !declared {
				if schema["additionalProperties"] == false || !additional && hasKey(schema, "additionalProperties") {
					return fmt.Errorf("%s.%s: additional property is not allowed", path, name)
				}
				continue
			}
			if err := validateSchemaValue(child.(map[string]any), item, path+"."+name, depth+1); err != nil { return err }
		}
		valid = true
	case "array":
		items, ok := value.([]any)
		if !ok { return fmt.Errorf("%s: expected array", path) }
		if child, exists := schema["items"]; exists {
			for i, item := range items {
				if err := validateSchemaValue(child.(map[string]any), item, fmt.Sprintf("%s[%d]", path, i), depth+1); err != nil { return err }
			}
		}
		valid = true
	case "string":
		text, ok := value.(string)
		if !ok { return fmt.Errorf("%s: expected string", path) }
		length := utf8.RuneCountInString(text)
		if min, ok := schema["minLength"].(json.Number); ok && length < numberToInt(min) { return fmt.Errorf("%s: string shorter than minLength", path) }
		if max, ok := schema["maxLength"].(json.Number); ok && length > numberToInt(max) { return fmt.Errorf("%s: string longer than maxLength", path) }
		valid = true
	case "boolean":
		_, valid = value.(bool)
	case "number", "integer":
		number, ok := value.(json.Number)
		if !ok { return fmt.Errorf("%s: expected %s", path, typeName) }
		rational, ok := new(big.Rat).SetString(string(number))
		if !ok { return fmt.Errorf("%s: invalid number", path) }
		if typeName == "integer" && !rational.IsInt() { return fmt.Errorf("%s: expected integer", path) }
		if min, ok := schema["minimum"].(json.Number); ok {
			bound, _ := new(big.Rat).SetString(string(min))
			if rational.Cmp(bound) < 0 { return fmt.Errorf("%s: number below minimum", path) }
		}
		if max, ok := schema["maximum"].(json.Number); ok {
			bound, _ := new(big.Rat).SetString(string(max))
			if rational.Cmp(bound) > 0 { return fmt.Errorf("%s: number above maximum", path) }
		}
		valid = true
	case "null":
		valid = value == nil
	}
	if !valid { return fmt.Errorf("%s: value does not match type %q", path, typeName) }
	if enum, exists := schema["enum"].([]any); exists {
		found := false
		for _, candidate := range enum {
			if jsonValuesEqual(candidate, value) { found = true; break }
		}
		if !found { return fmt.Errorf("%s: value is not in enum", path) }
	}
	return nil
}

func hasKey(object map[string]any, key string) bool { _, ok := object[key]; return ok }

func numberToInt(value json.Number) int {
	parsed, _ := new(big.Int).SetString(string(value), 10)
	if parsed == nil || !parsed.IsInt64() { return int(^uint(0) >> 1) }
	return int(parsed.Int64())
}

func compareJSONNumbers(left, right json.Number) int {
	a, okA := new(big.Rat).SetString(string(left))
	b, okB := new(big.Rat).SetString(string(right))
	if !okA || !okB { return 0 }
	return a.Cmp(b)
}

func jsonValuesEqual(left, right any) bool {
	a, errA := json.Marshal(left)
	b, errB := json.Marshal(right)
	return errA == nil && errB == nil && bytes.Equal(a, b)
}

// SupportedSchemaKeywords returns the stable sorted keyword set for diagnostics.
func SupportedSchemaKeywords() []string {
	result := make([]string, 0, len(supportedSchemaKeywords))
	for key := range supportedSchemaKeywords { result = append(result, key) }
	sort.Strings(result)
	return result
}
