package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"reflect"
	"strings"
	"unicode/utf8"
)

const (
	maxToolSchemaBytes     = 64 * 1024
	maxToolArgumentsBytes  = 128 * 1024
	maxSchemaDepth         = 16
	maxSchemaProperties    = 128
	maxArgumentArrayItems  = 1024
	maxArgumentStringBytes = 64 * 1024
)

var supportedSchemaKeywords = map[string]struct{}{
	"type": {}, "properties": {}, "required": {}, "additionalProperties": {},
	"items": {}, "enum": {}, "minimum": {}, "maximum": {},
	"minLength": {}, "maxLength": {}, "description": {}, "title": {},
}

// validateToolArguments validates the serialized argument object against the
// supported, bounded JSON Schema subset. Unsupported keywords fail closed.
func validateToolArguments(rawSchema, rawArguments json.RawMessage) error {
	if !utf8.Valid(rawSchema) || !utf8.Valid(rawArguments) {
		return fmt.Errorf("schema and arguments must be valid UTF-8")
	}
	if len(rawSchema) == 0 || len(rawSchema) > maxToolSchemaBytes {
		return fmt.Errorf("input schema is empty or exceeds %d bytes", maxToolSchemaBytes)
	}
	if len(rawArguments) == 0 || len(rawArguments) > maxToolArgumentsBytes {
		return fmt.Errorf("arguments are empty or exceed %d bytes", maxToolArgumentsBytes)
	}
	schemaValue, err := decodeStrictJSON(rawSchema)
	if err != nil {
		return fmt.Errorf("invalid input schema: %w", err)
	}
	argumentValue, err := decodeStrictJSON(rawArguments)
	if err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	schema, ok := schemaValue.(map[string]any)
	if !ok {
		return fmt.Errorf("input schema must be an object")
	}
	if err := validateSchemaDefinition(schema, 0); err != nil {
		return err
	}
	if schema["type"] != "object" {
		return fmt.Errorf("input schema must declare object type")
	}
	arguments, ok := argumentValue.(map[string]any)
	if !ok {
		return fmt.Errorf("arguments must be a JSON object")
	}
	return validateSchemaValue(schema, arguments, "$", 0)
}

// decodeStrictJSON rejects duplicate object keys rather than silently accepting
// the last value, which could otherwise make reviewed bytes ambiguous.
func decodeStrictJSON(raw []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	value, err := decodeJSONValue(decoder, 0)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("multiple JSON values")
		}
		return nil, err
	}
	return value, nil
}

func decodeJSONValue(decoder *json.Decoder, depth int) (any, error) {
	if depth > maxSchemaDepth+4 {
		return nil, fmt.Errorf("JSON nesting exceeds limit")
	}
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delimiter, isDelimiter := token.(json.Delim)
	if !isDelimiter {
		return token, nil
	}
	switch delimiter {
	case '{':
		object := make(map[string]any)
		for decoder.More() {
			if len(object) >= maxSchemaProperties {
				return nil, fmt.Errorf("object exceeds %d members", maxSchemaProperties)
			}
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, fmt.Errorf("object key is not a string")
			}
			if len(key) > maxArgumentStringBytes {
				return nil, fmt.Errorf("object key exceeds %d bytes", maxArgumentStringBytes)
			}
			if _, duplicate := object[key]; duplicate {
				return nil, fmt.Errorf("duplicate object key %q", key)
			}
			value, err := decodeJSONValue(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			object[key] = value
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim('}') {
			return nil, fmt.Errorf("malformed JSON object")
		}
		return object, nil
	case '[':
		array := make([]any, 0)
		for decoder.More() {
			value, err := decodeJSONValue(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
			if len(array) > maxArgumentArrayItems {
				return nil, fmt.Errorf("array exceeds %d items", maxArgumentArrayItems)
			}
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim(']') {
			return nil, fmt.Errorf("malformed JSON array")
		}
		return array, nil
	default:
		return nil, fmt.Errorf("unexpected JSON delimiter %q", delimiter)
	}
}

func validateSchemaDefinition(schema map[string]any, depth int) error {
	if depth > maxSchemaDepth {
		return fmt.Errorf("schema nesting exceeds %d", maxSchemaDepth)
	}
	for keyword := range schema {
		if _, supported := supportedSchemaKeywords[keyword]; !supported {
			return fmt.Errorf("unsupported schema keyword %q", keyword)
		}
	}
	typeName, ok := schema["type"].(string)
	if !ok {
		return fmt.Errorf("schema type must be a single string")
	}
	switch typeName {
	case "object", "string", "number", "integer", "boolean", "array", "null":
	default:
		return fmt.Errorf("unsupported schema type %q", typeName)
	}
	if title, ok := schema["title"]; ok {
		if _, valid := title.(string); !valid {
			return fmt.Errorf("schema title must be a string")
		}
	}
	if description, ok := schema["description"]; ok {
		if _, valid := description.(string); !valid {
			return fmt.Errorf("schema description must be a string")
		}
	}
	if propertiesValue, exists := schema["properties"]; exists {
		if typeName != "object" {
			return fmt.Errorf("properties are only valid for object schemas")
		}
		properties, valid := propertiesValue.(map[string]any)
		if !valid || len(properties) > maxSchemaProperties {
			return fmt.Errorf("properties must be an object with at most %d entries", maxSchemaProperties)
		}
		for name, childValue := range properties {
			child, valid := childValue.(map[string]any)
			if !valid {
				return fmt.Errorf("property %q schema must be an object", name)
			}
			if err := validateSchemaDefinition(child, depth+1); err != nil {
				return fmt.Errorf("property %q: %w", name, err)
			}
		}
	}
	if requiredValue, exists := schema["required"]; exists {
		if typeName != "object" {
			return fmt.Errorf("required is only valid for object schemas")
		}
		required, valid := requiredValue.([]any)
		if !valid || len(required) > maxSchemaProperties {
			return fmt.Errorf("required must be a bounded array of strings")
		}
		seen := make(map[string]struct{}, len(required))
		properties, _ := schema["properties"].(map[string]any)
		for _, item := range required {
			name, valid := item.(string)
			if !valid || strings.TrimSpace(name) == "" {
				return fmt.Errorf("required entries must be non-empty strings")
			}
			if _, duplicate := seen[name]; duplicate {
				return fmt.Errorf("required contains duplicate property %q", name)
			}
			seen[name] = struct{}{}
			if _, declared := properties[name]; !declared {
				return fmt.Errorf("required property %q has no declared schema", name)
			}
		}
	}
	if additional, exists := schema["additionalProperties"]; exists {
		if typeName != "object" {
			return fmt.Errorf("additionalProperties is only valid for object schemas")
		}
		if _, valid := additional.(bool); !valid {
			return fmt.Errorf("additionalProperties must be a boolean")
		}
	}
	if itemsValue, exists := schema["items"]; exists {
		if typeName != "array" {
			return fmt.Errorf("items is only valid for array schemas")
		}
		items, valid := itemsValue.(map[string]any)
		if !valid {
			return fmt.Errorf("items must be a schema object")
		}
		if err := validateSchemaDefinition(items, depth+1); err != nil {
			return fmt.Errorf("items: %w", err)
		}
	}
	if enumValue, exists := schema["enum"]; exists {
		enum, valid := enumValue.([]any)
		if !valid || len(enum) == 0 || len(enum) > 256 {
			return fmt.Errorf("enum must be a non-empty array with at most 256 values")
		}
		for _, candidate := range enum {
			if !valueMatchesType(typeName, candidate) {
				return fmt.Errorf("enum value does not match schema type %q", typeName)
			}
		}
	}
	for _, keyword := range []string{"minimum", "maximum"} {
		if raw, exists := schema[keyword]; exists {
			if typeName != "number" && typeName != "integer" {
				return fmt.Errorf("%s is only valid for numeric schemas", keyword)
			}
			if _, valid := raw.(json.Number); !valid {
				return fmt.Errorf("%s must be numeric", keyword)
			}
		}
	}
	for _, keyword := range []string{"minLength", "maxLength"} {
		if raw, exists := schema[keyword]; exists {
			if typeName != "string" {
				return fmt.Errorf("%s is only valid for string schemas", keyword)
			}
			number, valid := raw.(json.Number)
			if !valid {
				return fmt.Errorf("%s must be a non-negative integer", keyword)
			}
			parsed, err := number.Int64()
			if err != nil || parsed < 0 || parsed > maxArgumentStringBytes {
				return fmt.Errorf("%s is outside supported bounds", keyword)
			}
		}
	}
	if min, ok := schema["minimum"].(json.Number); ok {
		if max, exists := schema["maximum"].(json.Number); exists {
			minimum, minOK := new(big.Rat).SetString(string(min))
			maximum, maxOK := new(big.Rat).SetString(string(max))
			if !minOK || !maxOK || minimum.Cmp(maximum) > 0 {
				return fmt.Errorf("minimum exceeds maximum or is outside the supported numeric range")
			}
		}
	}
	if min, ok := schema["minLength"].(json.Number); ok {
		if max, exists := schema["maxLength"].(json.Number); exists {
			minimum, _ := min.Int64()
			maximum, _ := max.Int64()
			if minimum > maximum {
				return fmt.Errorf("minLength exceeds maxLength")
			}
		}
	}
	return nil
}

func validateSchemaValue(schema map[string]any, value any, path string, depth int) error {
	if depth > maxSchemaDepth+1 {
		return fmt.Errorf("%s: value nesting exceeds limit", path)
	}
	typeName := schema["type"].(string)
	if !valueMatchesType(typeName, value) {
		return fmt.Errorf("%s: expected %s", path, typeName)
	}
	if enum, exists := schema["enum"].([]any); exists {
		found := false
		for _, candidate := range enum {
			if jsonSchemaValuesEqual(candidate, value) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%s: value is not in enum", path)
		}
	}
	switch typeName {
	case "object":
		object := value.(map[string]any)
		properties, _ := schema["properties"].(map[string]any)
		required, _ := schema["required"].([]any)
		for _, item := range required {
			name := item.(string)
			if _, exists := object[name]; !exists {
				return fmt.Errorf("%s.%s: required property is missing", path, name)
			}
		}
		additional, hasAdditional := schema["additionalProperties"].(bool)
		for name, childValue := range object {
			childRaw, declared := properties[name]
			if !declared {
				if hasAdditional && !additional {
					return fmt.Errorf("%s.%s: additional property is not allowed", path, name)
				}
				continue
			}
			childSchema := childRaw.(map[string]any)
			if err := validateSchemaValue(childSchema, childValue, path+"."+name, depth+1); err != nil {
				return err
			}
		}
	case "array":
		array := value.([]any)
		if len(array) > maxArgumentArrayItems {
			return fmt.Errorf("%s: array exceeds %d items", path, maxArgumentArrayItems)
		}
		if itemSchema, exists := schema["items"].(map[string]any); exists {
			for i, item := range array {
				if err := validateSchemaValue(itemSchema, item, fmt.Sprintf("%s[%d]", path, i), depth+1); err != nil {
					return err
				}
			}
		}
	case "string":
		text := value.(string)
		if !utf8.ValidString(text) || len(text) > maxArgumentStringBytes {
			return fmt.Errorf("%s: string is invalid UTF-8 or exceeds %d bytes", path, maxArgumentStringBytes)
		}
		length := len([]rune(text))
		if raw, ok := schema["minLength"].(json.Number); ok {
			minimum, _ := raw.Int64()
			if int64(length) < minimum {
				return fmt.Errorf("%s: string is shorter than minLength", path)
			}
		}
		if raw, ok := schema["maxLength"].(json.Number); ok {
			maximum, _ := raw.Int64()
			if int64(length) > maximum {
				return fmt.Errorf("%s: string exceeds maxLength", path)
			}
		}
	case "number", "integer":
		number := value.(json.Number)
		parsed, valid := new(big.Rat).SetString(string(number))
		if !valid {
			return fmt.Errorf("%s: number is outside supported range", path)
		}
		if typeName == "integer" && !parsed.IsInt() {
			return fmt.Errorf("%s: expected integer", path)
		}
		if raw, ok := schema["minimum"].(json.Number); ok {
			minimum, valid := new(big.Rat).SetString(string(raw))
			if !valid || parsed.Cmp(minimum) < 0 {
				return fmt.Errorf("%s: number is below minimum", path)
			}
		}
		if raw, ok := schema["maximum"].(json.Number); ok {
			maximum, valid := new(big.Rat).SetString(string(raw))
			if !valid || parsed.Cmp(maximum) > 0 {
				return fmt.Errorf("%s: number exceeds maximum", path)
			}
		}
	}
	return nil
}

func valueMatchesType(typeName string, value any) bool {
	switch typeName {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "number":
		_, ok := value.(json.Number)
		return ok
	case "integer":
		number, ok := value.(json.Number)
		if !ok {
			return false
		}
		parsed, valid := new(big.Rat).SetString(string(number))
		return valid && parsed.IsInt()
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "null":
		return value == nil
	default:
		return false
	}
}

func jsonSchemaValuesEqual(left, right any) bool {
	leftNumber, leftOK := left.(json.Number)
	rightNumber, rightOK := right.(json.Number)
	if leftOK && rightOK {
		a, aOK := new(big.Rat).SetString(string(leftNumber))
		b, bOK := new(big.Rat).SetString(string(rightNumber))
		return aOK && bOK && a.Cmp(b) == 0
	}
	return reflect.DeepEqual(left, right)
}
