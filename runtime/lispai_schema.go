package per

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"mime"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const lispSchemaContentPrefix = "__per/schemas/"
const lispSchemaMediaType = "application/vnd.prismatec.per-schema+json"
const lispMigrationContentPrefix = "__per/migrations/"

// LispFieldSchema describes one field in an immutable, explicitly versioned LISPAI record type.
type LispFieldSchema struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Required bool `json:"required"`
	Min *int64 `json:"min,omitempty"`
	Max *int64 `json:"max,omitempty"`
	MinLength *int64 `json:"min_length,omitempty"`
	MaxLength *int64 `json:"max_length,omitempty"`
	OneOf []any `json:"one_of,omitempty"`
}

// LispSchema is a declarative contract. ID must end in @<positive integer version>.
type LispSchema struct {
	ID string `json:"id"`
	Version uint64 `json:"version"`
	Fields []LispFieldSchema `json:"fields"`
	AllowAdditional bool `json:"allow_additional"`
	Fingerprint string `json:"fingerprint"`
}

func schemaVersion(id string) (uint64, bool) {
	if len(id) == 0 || len(id) > 512 || !utf8.ValidString(id) { return 0, false }
	for _, r := range id { if r < 0x21 || r == 0x7f { return 0, false } }
	index := strings.LastIndex(id, "@")
	if index <= 0 || index == len(id)-1 { return 0, false }
	version, err := strconv.ParseUint(id[index+1:], 10, 64)
	return version, err == nil && version > 0 && strconv.FormatUint(version, 10) == id[index+1:]
}

func schemaContentPath(id string) string {
	return lispSchemaContentPrefix + base64.RawURLEncoding.EncodeToString([]byte(id)) + ".json"
}

func isReservedLispContentPath(path string) bool {
	return strings.HasPrefix(path, lispSchemaContentPrefix) || strings.HasPrefix(path, lispMigrationContentPrefix)
}

func loadLispSchemasFromManifest(ctx context.Context, store ContentBlockStore, manifest *ContentManifest, maxSchemas int) (map[string]LispSchema, error) {
	loaded := make(map[string]LispSchema)
	if manifest == nil { return loaded, nil }
	for _, entry := range manifest.Entries {
		if !strings.HasPrefix(entry.Path, lispSchemaContentPrefix) { continue }
		if len(loaded) >= maxSchemas || entry.Size == 0 || entry.Size > defaultLispMaxSourceBytes || !strings.HasSuffix(entry.Path, ".json") || entry.MediaType != lispSchemaMediaType { return nil, ErrLispSchemaIntegrity }
		encodedID := strings.TrimSuffix(strings.TrimPrefix(entry.Path, lispSchemaContentPrefix), ".json")
		idBytes, err := base64.RawURLEncoding.DecodeString(encodedID)
		if err != nil || base64.RawURLEncoding.EncodeToString(idBytes) != encodedID { return nil, ErrLispSchemaIntegrity }
		block, err := store.Get(ctx, entry.CID)
		if err != nil || uint64(len(block)) != entry.Size || rawSHA256CID(block) != string(entry.CID) || !utf8.Valid(block) { return nil, ErrLispSchemaIntegrity }
		decoder := json.NewDecoder(bytes.NewReader(block))
		decoder.DisallowUnknownFields()
		decoder.UseNumber()
		var value LispSchema
		if err := decoder.Decode(&value); err != nil { return nil, ErrLispSchemaIntegrity }
		var trailing any
		if err := decoder.Decode(&trailing); err != io.EOF { return nil, ErrLispSchemaIntegrity }
		for i, field := range value.Fields {
			for j, candidate := range field.OneOf {
				number, ok := candidate.(json.Number); if !ok { continue }
				if integer, err := number.Int64(); err == nil { value.Fields[i].OneOf[j] = integer; continue }
				decimal, err := number.Float64(); if err != nil || math.IsNaN(decimal) || math.IsInf(decimal, 0) { return nil, ErrLispSchemaIntegrity }
				value.Fields[i].OneOf[j] = decimal
			}
		}
		if string(idBytes) != value.ID || schemaContentPath(value.ID) != entry.Path || validateLispSchemaDefinition(value, maxSchemas) != nil { return nil, ErrLispSchemaIntegrity }
		canonical, err := json.Marshal(value)
		if err != nil || !bytes.Equal(canonical, block) { return nil, ErrLispSchemaIntegrity }
		if _, duplicate := loaded[value.ID]; duplicate { return nil, ErrLispSchemaIntegrity }
		loaded[value.ID] = cloneLispSchema(value)
	}
	return loaded, nil
}

func validateLispSchemaDefinition(schema LispSchema, maxFields int) error {
	version, ok := schemaVersion(schema.ID)
	if !ok || version != schema.Version || len(schema.Fields) == 0 || len(schema.Fields) > maxFields || schema.AllowAdditional { return ErrLispSchema }
	seen := make(map[string]bool, len(schema.Fields))
	for _, field := range schema.Fields {
		if field.Name == "" || !utf8.ValidString(field.Name) || seen[field.Name] { return ErrLispSchema }
		seen[field.Name] = true
		switch field.Type { case "string","integer","number","boolean","map","list","record","any": default: return ErrLispSchema }
		if field.Min != nil && field.Max != nil && *field.Min > *field.Max { return ErrLispSchema }
		if field.MinLength != nil && field.MaxLength != nil && *field.MinLength > *field.MaxLength { return ErrLispSchema }
		if (field.Min != nil || field.Max != nil) && field.Type != "integer" && field.Type != "number" { return ErrLispSchema }
		if (field.MinLength != nil || field.MaxLength != nil) && field.Type != "string" && field.Type != "list" && field.Type != "map" { return ErrLispSchema }
		for i, candidate := range field.OneOf {
			valid := false
			switch field.Type { case "string": _,valid=candidate.(string); case "integer": _,valid=candidate.(int64); case "number": switch candidate.(type) { case int64,float64: valid=true }; case "boolean": _,valid=candidate.(bool) }
			if !valid { return ErrLispSchema }
			for _, previous := range field.OneOf[:i] { if reflect.DeepEqual(previous,candidate) { return ErrLispSchema } }
		}
	}
	fingerprint, err := schemaFingerprint(schema)
	if err != nil || fingerprint != schema.Fingerprint { return ErrLispSchemaIntegrity }
	return nil
}

func (s *lispEvaluation) persistSchema(schema LispSchema) error {
	if s.contentStore == nil || s.contentManifest == nil { return nil }
	if _, exists := s.findContentEntry(schemaContentPath(schema.ID)); exists { return ErrLispSchema }
	encoded, err := json.Marshal(schema)
	if err != nil { return ErrLispSchema }
	entry, err := StoreContentEntry(s.ctx, s.contentStore, schemaContentPath(schema.ID), lispSchemaMediaType, encoded)
	if err != nil { return err }
	entries := append([]ContentEntry(nil), s.contentManifest.Entries...)
	entries = append(entries, entry)
	manifest, err := NewContentManifest(s.contentRoot, s.contentManifest.EntityVersion, entries)
	if err != nil { return err }
	s.contentManifest = &manifest
	s.contentChanged = true
	return nil
}

func (s *lispEvaluation) schemaSnapshot() []LispSchema {
	ids := make([]string, 0, len(s.schemas))
	for id := range s.schemas { ids = append(ids, id) }
	sort.Strings(ids)
	result := make([]LispSchema, 0, len(ids))
	for _, id := range ids { result = append(result, cloneLispSchema(s.schemas[id])) }
	return result
}

func cloneLispSchema(schema LispSchema) LispSchema {
	copySchema := schema
	copySchema.Fields = make([]LispFieldSchema, len(schema.Fields))
	for i, field := range schema.Fields {
		copyField := field
		if field.Min != nil { value := *field.Min; copyField.Min = &value }
		if field.Max != nil { value := *field.Max; copyField.Max = &value }
		if field.MinLength != nil { value := *field.MinLength; copyField.MinLength = &value }
		if field.MaxLength != nil { value := *field.MaxLength; copyField.MaxLength = &value }
		copyField.OneOf = append([]any(nil), field.OneOf...)
		copySchema.Fields[i] = copyField
	}
	return copySchema
}

func schemaFingerprint(schema LispSchema) (string, error) {
	canonical := cloneLispSchema(schema)
	canonical.Fingerprint = ""
	encoded, err := json.Marshal(canonical)
	if err != nil { return "", err }
	digest := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(digest[:]), nil
}

func (s *lispEvaluation) defineSchema(arguments []LispExpr, depth int) (any, error) {
	if len(arguments) < 2 { return nil, ErrLispSchema }
	idValue, err := s.evaluate(arguments[0], depth)
	if err != nil { return nil, err }
	id, ok := idValue.(string)
	version, versionOK := schemaVersion(id)
	if !ok || !versionOK { return nil, ErrLispSchema }
	if _, exists := s.schemas[id]; exists { return nil, ErrLispSchema }
	schema := LispSchema{ID:id, Version:version, Fields:[]LispFieldSchema{}}
	seen := make(map[string]bool)
	for _, expression := range arguments[1:] {
		if !expression.IsList || len(expression.Children) < 3 { return nil, ErrLispSchema }
		head, ok := expression.Children[0].Atom.(LispSymbol)
		if !ok || string(head) != "field" || expression.Children[0].IsList { return nil, ErrLispSchema }
		name, ok := expression.Children[1].Atom.(string)
		fieldType, typeOK := expression.Children[2].Atom.(LispSymbol)
		if !ok || name == "" || !typeOK || expression.Children[1].IsList || expression.Children[2].IsList || seen[name] { return nil, ErrLispSchema }
		seen[name] = true
		field := LispFieldSchema{Name:name, Type:string(fieldType)}
		presenceSpecified := false
		constraintsSeen := make(map[string]bool)
		switch field.Type { case "string","integer","number","boolean","map","list","record","any": default: return nil, ErrLispSchema }
		for _, option := range expression.Children[3:] {
			if !option.IsList {
				switch option.Atom.(type) {
				case LispSymbol:
					switch string(option.Atom.(LispSymbol)) { case "required": if presenceSpecified { return nil, ErrLispSchema }; field.Required = true; presenceSpecified = true; case "optional": if presenceSpecified { return nil, ErrLispSchema }; field.Required = false; presenceSpecified = true; default: return nil, ErrLispSchema }
				default: return nil, ErrLispSchema
				}
				continue
			}
			if !option.IsList || len(option.Children) < 2 { return nil, ErrLispSchema }
			constraint, ok := option.Children[0].Atom.(LispSymbol)
			if !ok || option.Children[0].IsList { return nil, ErrLispSchema }
			constraintName := string(constraint)
			if constraintsSeen[constraintName] { return nil, ErrLispSchema }
			constraintsSeen[constraintName] = true
			valueExpr := option.Children[1:]
			switch string(constraint) {
			case "min","max","min-length","max-length":
				if len(valueExpr) != 1 || valueExpr[0].IsList { return nil, ErrLispSchema }
				value, ok := valueExpr[0].Atom.(int64); if !ok || value < 0 { return nil, ErrLispSchema }
				switch string(constraint) { case "min": field.Min = &value; case "max": field.Max = &value; case "min-length": field.MinLength = &value; case "max-length": field.MaxLength = &value }
			case "one-of":
				if len(valueExpr) == 0 { return nil, ErrLispSchema }
				for _, item := range valueExpr {
					if item.IsList { return nil, ErrLispSchema }
					switch item.Atom.(type) { case string,int64,bool: default: return nil, ErrLispSchema }
					for _, existing := range field.OneOf { if reflect.DeepEqual(existing,item.Atom) { return nil, ErrLispSchema } }
					field.OneOf = append(field.OneOf,item.Atom)
				}
			default: return nil, ErrLispSchema
			}
		}
		if field.Min != nil && field.Max != nil && *field.Min > *field.Max { return nil, ErrLispSchema }
		if field.MinLength != nil && field.MaxLength != nil && *field.MinLength > *field.MaxLength { return nil, ErrLispSchema }
		if !presenceSpecified { return nil, ErrLispSchema }
		if (field.Min != nil || field.Max != nil) && field.Type != "integer" && field.Type != "number" { return nil, ErrLispSchema }
		if (field.MinLength != nil || field.MaxLength != nil) && field.Type != "string" && field.Type != "list" && field.Type != "map" { return nil, ErrLispSchema }
		for _, candidate := range field.OneOf {
			valid := false
			switch field.Type { case "string": _,valid=candidate.(string); case "integer": _,valid=candidate.(int64); case "number": switch candidate.(type) { case int64,float64: valid=true }; case "boolean": _,valid=candidate.(bool) }
			if !valid { return nil, ErrLispSchema }
		}
		schema.Fields = append(schema.Fields,field)
	}
	sort.Slice(schema.Fields,func(i,j int)bool{return schema.Fields[i].Name<schema.Fields[j].Name})
	fingerprint, err := schemaFingerprint(schema)
	if err != nil { return nil, ErrLispSchema }
	schema.Fingerprint = fingerprint
	if err := validateLispSchemaDefinition(schema, s.limits.MaxCollectionSize); err != nil { return nil, err }
	if err := s.persistSchema(schema); err != nil { return nil, err }
	s.schemas[id] = cloneLispSchema(schema)
	return id,nil
}

func (s *lispEvaluation) defineMigration(arguments []LispExpr, depth int) (any,error) {
	if len(arguments) < 4 || arguments[2].IsList == false { return nil, ErrLispMigration }
	fromValue,err:=s.evaluate(arguments[0],depth); if err!=nil{return nil,err}
	toValue,err:=s.evaluate(arguments[1],depth); if err!=nil{return nil,err}
	from,fromOK:=fromValue.(string); to,toOK:=toValue.(string)
	if !fromOK || !toOK || from==to { return nil,ErrLispMigration }
	fromVersion, fromValid := schemaVersion(from)
	toVersion, toValid := schemaVersion(to)
	if !fromValid || !toValid || toVersion <= fromVersion || strings.TrimSuffix(from,"@"+strconv.FormatUint(fromVersion,10)) != strings.TrimSuffix(to,"@"+strconv.FormatUint(toVersion,10)) { return nil,ErrLispMigration }
	if _,ok:=s.schemas[from]; !ok { return nil,ErrLispSchemaUnknown }
	if _,ok:=s.schemas[to]; !ok { return nil,ErrLispSchemaUnknown }
	params:=arguments[2]
	if len(params.Children)!=1 { return nil,ErrLispMigration }
	param,ok:=params.Children[0].Atom.(LispSymbol)
	if !ok || params.Children[0].IsList || len(arguments)<4 { return nil,ErrLispMigration }
	closure:=&lispClosure{parameters:[]string{string(param)},body:append([]LispExpr(nil),arguments[3:]...),environment:s.env}
	key:=from+"\x00"+to
	if _,exists:=s.migrations[key]; exists { return nil,ErrLispMigration }
	s.migrations[key]=closure
	return true,nil
}

func (s *lispEvaluation) previewMigration(record LispRecord,target string,depth int)(any,error) {
	if _,ok:=s.schemas[record.Type]; !ok{return nil,ErrLispSchemaUnknown}
	if _,ok:=s.schemas[target]; !ok{return nil,ErrLispSchemaUnknown}
	if err:=validateLispRecordTree(record,s.schemas,s.limits.MaxDepth,s.limits.MaxCollectionSize);err!=nil{return nil,err}
	migration:=s.migrations[record.Type+"\x00"+target]
	if migration==nil{return nil,ErrLispMigration}
	previous:=s.migrationMode; s.migrationMode=true
	var value any
	var err error
	func() { defer func(){ s.migrationMode=previous }(); value,err=s.apply(migration,[]any{record},depth) }()
	if err!=nil{return nil,err}
	migrated,ok:=value.(LispRecord)
	if !ok || migrated.Type!=target{return nil,ErrLispMigration}
	if err:=validateLispRecordTree(migrated,s.schemas,s.limits.MaxDepth,s.limits.MaxCollectionSize);err!=nil{return nil,err}
	return migrated,nil
}

func decodeLispJSON(source []byte, maxDepth, maxCollection int) (any,error) {
	if len(source) > defaultLispMaxSourceBytes || !utf8.Valid(source) { return nil, ErrLispSourceLimit }
	decoder := json.NewDecoder(bytes.NewReader(source)); decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil { return nil, ErrLispEvaluation }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return nil, ErrLispEvaluation }
	return normalizeLispJSON(decoded,maxDepth,maxCollection,0)
}

func validateLispRecordTree(record LispRecord, schemas map[string]LispSchema, maxDepth, maxCollection int) error {
	return validateLispValueTree(record, schemas, maxDepth, maxCollection, 0)
}

func validateLispValueTree(value any, schemas map[string]LispSchema, maxDepth, maxCollection, depth int) error {
	if depth > maxDepth { return ErrLispDepthLimit }
	switch typed := value.(type) {
	case LispRecord:
		schema, ok := schemas[typed.Type]
		if !ok { return ErrLispSchemaUnknown }
		if err := validateLispRecord(typed, schema, maxDepth, maxCollection); err != nil { return err }
		for _, field := range typed.Fields { if err := validateLispValueTree(field, schemas, maxDepth, maxCollection, depth+1); err != nil { return err } }
	case map[string]any:
		if len(typed) > maxCollection { return ErrLispCollectionLimit }
		for _, field := range typed { if err := validateLispValueTree(field, schemas, maxDepth, maxCollection, depth+1); err != nil { return err } }
	case []any:
		if len(typed) > maxCollection { return ErrLispCollectionLimit }
		for _, field := range typed { if err := validateLispValueTree(field, schemas, maxDepth, maxCollection, depth+1); err != nil { return err } }
	}
	return nil
}

// validateLispManifestRecords enforces schema contracts at the content-manifest
// boundary, not only inside the LISPAI interpreter. It is used by persistence and
// recovery so callers cannot bypass schema validation with a hand-built operation.
func validateLispManifestRecords(ctx context.Context, store ContentBlockStore, manifest *ContentManifest) error {
	if store == nil || manifest == nil { return nil }
	schemas, err := loadLispSchemasFromManifest(ctx, store, manifest, defaultLispMaxCollectionSize)
	if err != nil { return err }
	if len(schemas) == 0 { return nil }
	for _, entry := range manifest.Entries {
		if strings.HasPrefix(entry.Path, lispSchemaContentPrefix) || strings.HasPrefix(entry.Path, lispMigrationContentPrefix) { continue }
		mediaType, _, err := mime.ParseMediaType(entry.MediaType)
		if err != nil { return ErrInvalidContentManifest }
		if mediaType != "application/json" && !strings.HasSuffix(mediaType, "+json") { continue }
		block, err := store.Get(ctx, entry.CID)
		if err != nil || uint64(len(block)) != entry.Size || rawSHA256CID(block) != string(entry.CID) { return ErrInvalidContentManifest }
		decoded, err := decodeLispJSON(block, 128, defaultLispMaxCollectionSize)
		if err != nil { return fmt.Errorf("%w: JSON content %q is invalid", ErrLispSchemaValidation, entry.Path) }
		record, typedRecord := decoded.(LispRecord)
		if !typedRecord {
			object, isObject := decoded.(map[string]any)
			if isObject { if _, marker := object["$type"]; marker { return fmt.Errorf("%w: malformed typed record at %q", ErrLispSchemaValidation, entry.Path) } }
			continue
		}
		if err := validateLispRecordTree(record, schemas, 128, defaultLispMaxCollectionSize); err != nil {
			return fmt.Errorf("%w: content record %q: %v", ErrLispSchemaValidation, entry.Path, err)
		}
	}
	return nil
}

func validateLispRecord(record LispRecord,schema LispSchema,maxDepth,maxCollection int)error {
	if record.Type!=schema.ID || len(record.Fields)>maxCollection{return ErrLispSchemaValidation}
	fields:=make(map[string]LispFieldSchema,len(schema.Fields))
	for _,field:=range schema.Fields{fields[field.Name]=field}
	for name,value:=range record.Fields{
		field,exists:=fields[name]
		if !exists{return fmt.Errorf("%w: unexpected field %q",ErrLispSchemaValidation,name)}
		if !lispSchemaValueMatches(value,field,maxDepth,maxCollection,0){return fmt.Errorf("%w: field %q must satisfy %s",ErrLispSchemaValidation,name,field.Type)}
	}
	for _,field:=range schema.Fields{if field.Required{if _,exists:=record.Fields[field.Name];!exists{return fmt.Errorf("%w: missing required field %q",ErrLispSchemaValidation,field.Name)}}}
	return nil
}

func lispSchemaValueMatches(value any,field LispFieldSchema,maxDepth,maxCollection,depth int)bool{
	if depth>maxDepth{return false}
	typeOK:=false
	switch field.Type{
	case "string": _,typeOK=value.(string)
	case "integer": _,typeOK=value.(int64)
	case "number": switch value.(type){case int64,float64:typeOK=true}
	case "boolean": _,typeOK=value.(bool)
	case "map": _,typeOK=value.(map[string]any)
	case "list": _,typeOK=value.([]any)
	case "record": _,typeOK=value.(LispRecord)
	case "any":
		switch value.(type) { case nil,bool,string,int64,float64,LispSymbol,map[string]any,[]any,LispRecord: typeOK=true }
	}
	if !typeOK{return false}
	if len(field.OneOf)>0{matched:=false;for _,candidate:=range field.OneOf{if reflect.DeepEqual(candidate,value){matched=true;break}};if !matched{return false}}
	if field.Min!=nil||field.Max!=nil{
		switch typed:=value.(type){
		case int64:
			if field.Min!=nil && typed < *field.Min { return false }
			if field.Max!=nil && typed > *field.Max { return false }
		case float64:
			if math.IsNaN(typed)||math.IsInf(typed,0){return false}
			rational := new(big.Rat).SetFloat64(typed)
			if rational == nil { return false }
			if field.Min!=nil && rational.Cmp(new(big.Rat).SetInt64(*field.Min)) < 0 { return false }
			if field.Max!=nil && rational.Cmp(new(big.Rat).SetInt64(*field.Max)) > 0 { return false }
		default:return false
		}
	}
	var length int64=-1
	switch typed:=value.(type){case string:length=int64(len([]rune(typed)));case []any:if len(typed)>maxCollection{return false};length=int64(len(typed));case map[string]any:if len(typed)>maxCollection{return false};length=int64(len(typed))}
	if field.MinLength!=nil&&(length<0||length<*field.MinLength){return false}
	if field.MaxLength!=nil&&(length<0||length>*field.MaxLength){return false}
	switch typed:=value.(type){
	case []any: for _,item:=range typed{if depth>=maxDepth||!lispSchemaValueMatches(item,LispFieldSchema{Type:"any"},maxDepth,maxCollection,depth+1){return false}}
	case map[string]any: for _,item:=range typed{if depth>=maxDepth||!lispSchemaValueMatches(item,LispFieldSchema{Type:"any"},maxDepth,maxCollection,depth+1){return false}}
	case LispRecord:
		if typed.Type == "" || len(typed.Fields)>maxCollection { return false }
		for _,item:=range typed.Fields { if depth>=maxDepth||!lispSchemaValueMatches(item,LispFieldSchema{Type:"any"},maxDepth,maxCollection,depth+1){return false} }
	}
	return true
}
