package per

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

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
	index := strings.LastIndex(id, "@")
	if index <= 0 || index == len(id)-1 { return 0, false }
	version, err := strconv.ParseUint(id[index+1:], 10, 64)
	return version, err == nil && version > 0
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
		switch field.Type { case "string","integer","number","boolean","map","list","record","any": default: return nil, ErrLispSchema }
		for _, option := range expression.Children[3:] {
			if !option.IsList && !option.IsList {
				switch option.Atom.(type) {
				case LispSymbol:
					switch string(option.Atom.(LispSymbol)) { case "required": field.Required = true; case "optional": field.Required = false; default: return nil, ErrLispSchema }
				default: return nil, ErrLispSchema
				}
				continue
			}
			if !option.IsList || len(option.Children) < 2 { return nil, ErrLispSchema }
			constraint, ok := option.Children[0].Atom.(LispSymbol)
			if !ok || option.Children[0].IsList { return nil, ErrLispSchema }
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
		if (field.Min != nil || field.Max != nil) && field.Type != "integer" && field.Type != "number" { return nil, ErrLispSchema }
		if (field.MinLength != nil || field.MaxLength != nil) && field.Type != "string" && field.Type != "list" && field.Type != "map" { return nil, ErrLispSchema }
		schema.Fields = append(schema.Fields,field)
	}
	sort.Slice(schema.Fields,func(i,j int)bool{return schema.Fields[i].Name<schema.Fields[j].Name})
	fingerprint, err := schemaFingerprint(schema)
	if err != nil { return nil, ErrLispSchema }
	schema.Fingerprint = fingerprint
	s.schemas[id] = schema
	return id,nil
}

func (s *lispEvaluation) defineMigration(arguments []LispExpr, depth int) (any,error) {
	if len(arguments) < 4 || arguments[2].IsList == false { return nil, ErrLispMigration }
	fromValue,err:=s.evaluate(arguments[0],depth); if err!=nil{return nil,err}
	toValue,err:=s.evaluate(arguments[1],depth); if err!=nil{return nil,err}
	from,fromOK:=fromValue.(string); to,toOK:=toValue.(string)
	if !fromOK || !toOK || from==to { return nil,ErrLispMigration }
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
	sourceSchema,ok:=s.schemas[record.Type]; if !ok{return nil,ErrLispSchemaUnknown}
	targetSchema,ok:=s.schemas[target]; if !ok{return nil,ErrLispSchemaUnknown}
	if err:=validateLispRecord(record,sourceSchema,s.limits.MaxDepth,s.limits.MaxCollectionSize);err!=nil{return nil,err}
	migration:=s.migrations[record.Type+"\x00"+target]
	if migration==nil{return nil,ErrLispMigration}
	previous:=s.migrationMode; s.migrationMode=true
	value,err:=s.apply(migration,[]any{record},depth)
	s.migrationMode=previous
	if err!=nil{return nil,err}
	migrated,ok:=value.(LispRecord)
	if !ok || migrated.Type!=target{return nil,ErrLispMigration}
	if err:=validateLispRecord(migrated,targetSchema,s.limits.MaxDepth,s.limits.MaxCollectionSize);err!=nil{return nil,err}
	return migrated,nil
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
	case "any": typeOK=true
	}
	if !typeOK{return false}
	if len(field.OneOf)>0{matched:=false;for _,candidate:=range field.OneOf{if reflect.DeepEqual(candidate,value){matched=true;break}};if !matched{return false}}
	if field.Min!=nil||field.Max!=nil{
		var number float64
		switch typed:=value.(type){case int64:number=float64(typed);case float64:number=typed;default:return false}
		if field.Min!=nil&&number<float64(*field.Min){return false};if field.Max!=nil&&number>float64(*field.Max){return false}
	}
	var length int64=-1
	switch typed:=value.(type){case string:length=int64(len([]rune(typed)));case []any:if len(typed)>maxCollection{return false};length=int64(len(typed));case map[string]any:if len(typed)>maxCollection{return false};length=int64(len(typed))}
	if field.MinLength!=nil&&(length<0||length<*field.MinLength){return false}
	if field.MaxLength!=nil&&(length<0||length>*field.MaxLength){return false}
	switch typed:=value.(type){
	case []any: for _,item:=range typed{if depth>=maxDepth||!lispSchemaValueMatches(item,LispFieldSchema{Type:"any"},maxDepth,maxCollection,depth+1){return false}}
	case map[string]any: for _,item:=range typed{if depth>=maxDepth||!lispSchemaValueMatches(item,LispFieldSchema{Type:"any"},maxDepth,maxCollection,depth+1){return false}}
	}
	return true
}
