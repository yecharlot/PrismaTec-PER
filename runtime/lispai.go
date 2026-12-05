package per

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrLispSyntax = errors.New("per: invalid LISPAI syntax")
	ErrLispEvaluation = errors.New("per: LISPAI evaluation failed")
	ErrLispIndeterminateCondition = errors.New("per: LISPAI cannot branch on unresolved Zyrion value 2")
	ErrLispStepLimit = errors.New("per: LISPAI evaluation step limit reached")
	ErrLispDepthLimit = errors.New("per: LISPAI evaluation depth limit reached")
	ErrLispSourceLimit = errors.New("per: LISPAI source size limit reached")
	ErrLispTokenLimit = errors.New("per: LISPAI token limit reached")
	ErrLispParseDepthLimit = errors.New("per: LISPAI parse depth limit reached")
	ErrLispCollectionLimit = errors.New("per: LISPAI collection size limit reached")
	ErrLispArithmetic = errors.New("per: LISPAI arithmetic error")
	ErrLispMacroExpansion = errors.New("per: LISPAI macro expansion failed")
	ErrLispMacroEffect = errors.New("per: LISPAI macros cannot propose persistent effects")
	ErrLispModule = errors.New("per: invalid LISPAI module")
	ErrLispSchema = errors.New("per: invalid LISPAI schema")
	ErrLispSchemaUnknown = errors.New("per: LISPAI schema is not defined")
	ErrLispSchemaValidation = errors.New("per: LISPAI record violates schema")
	ErrLispMigration = errors.New("per: invalid LISPAI migration")
	ErrLispMigrationEffect = errors.New("per: migrations cannot propose persistent effects")
	ErrLispSchemaIntegrity = errors.New("per: persisted LISPAI schema catalog is invalid")
)

type LispSymbol string

type LispExpr struct {
	Atom     any
	Children []LispExpr
	IsList   bool
}

type LispSyntax struct {
	expression LispExpr
}

// LispRecord is a typed symbolic value whose fields can be serialized into versioned content.
type LispRecord struct {
	Type string
	Fields map[string]any
}

type LispLimits struct {
	MaxSteps int
	MaxDepth int
	MaxCollectionSize int
	MaxCallDepth int
}

type LispCompileLimits struct {
	MaxSourceBytes int
	MaxTokens int
	MaxParseDepth int
}

const (
	defaultLispMaxSourceBytes = 1 << 20
	defaultLispMaxTokens = 100000
	defaultLispMaxParseDepth = 256
	defaultLispMaxCollectionSize = 10000
	defaultLispMaxCallDepth = 128
)

type LispMutation struct {
	Key    string
	Value  string
	Delete bool
}

type LispProgramResult struct {
	Value any
	Mutations []LispMutation
	ContentManifest *ContentManifest
	Schemas []LispSchema
	ExpectedVersion uint64
	expectedVersionBound bool
}

// LispProgram is an immutable parsed LISPAI program.
type LispProgram struct {
	root LispExpr
}

func CompileLispAI(source string) (*LispProgram, error) {
	return CompileLispAIWithLimits(source, LispCompileLimits{MaxSourceBytes:defaultLispMaxSourceBytes, MaxTokens:defaultLispMaxTokens, MaxParseDepth:defaultLispMaxParseDepth})
}

func CompileLispAIWithLimits(source string, limits LispCompileLimits) (*LispProgram, error) {
	if limits.MaxSourceBytes < 1 || limits.MaxTokens < 1 || limits.MaxParseDepth < 1 { return nil, ErrInvalidProposal }
	if len(source) > limits.MaxSourceBytes { return nil, ErrLispSourceLimit }
	tokens, err := tokenizeLispAI(source)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 { return nil, ErrLispSyntax }
	if len(tokens) > limits.MaxTokens { return nil, ErrLispTokenLimit }
	root, next, err := parseLispAIAt(tokens, 0, 0, limits.MaxParseDepth)
	if err != nil { return nil, err }
	if next != len(tokens) { return nil, ErrLispSyntax }
	return &LispProgram{root: root}, nil
}

// Evaluate reads a defensive entity snapshot and produces a transition plan.
// It never mutates the Entity or Snapshot. The returned plan only takes effect
// if its Operation is submitted through RequestTransition.
func (p *LispProgram) Evaluate(ctx context.Context, snapshot Snapshot, limits LispLimits) (LispProgramResult, error) {
	return p.evaluate(ctx, snapshot, "", nil, limits)
}

// EvaluateWithContent exposes the entity version's immutable content to LISPAI.
// Content writes remain proposals: Operation() returns a governed manifest transition.
func (p *LispProgram) EvaluateWithContent(ctx context.Context, snapshot Snapshot, root RootCID, store ContentBlockStore, limits LispLimits) (LispProgramResult, error) {
	if root == "" || store == nil { return LispProgramResult{}, ErrContentStoreRequired }
	return p.evaluate(ctx, snapshot, root, store, limits)
}

func (p *LispProgram) evaluate(ctx context.Context, snapshot Snapshot, root RootCID, store ContentBlockStore, limits LispLimits) (LispProgramResult, error) {
	if p == nil || ctx == nil || limits.MaxSteps < 1 || limits.MaxDepth < 1 { return LispProgramResult{}, ErrInvalidProposal }
	state := &lispEvaluation{ctx:ctx, snapshot:snapshot.Data(), limits:normalizeLispLimits(limits), env:&lispEnvironment{values:make(map[string]any)}, contentRoot:root, contentStore:store, modules:make(map[ContentCID]*lispModule), loadingModules:make(map[ContentCID]bool), schemas:make(map[string]LispSchema), migrations:make(map[string]*lispClosure)}
	if store != nil {
		var manifest ContentManifest
		var err error
		if snapshot.ContentManifestCID != "" { manifest, err = loadVerifiedContentManifest(ctx, store, root, snapshot.Version, snapshot.ContentManifestCID) } else { manifest, err = NewContentManifest(root, snapshot.Version, nil) }
		if err != nil { return LispProgramResult{}, err }
		state.contentManifest = &manifest
		state.schemas, err = loadLispSchemasFromManifest(ctx, store, state.contentManifest, state.limits.MaxCollectionSize)
		if err != nil { return LispProgramResult{}, err }
	}
	value, err := state.evaluate(p.root, 0)
	if err != nil { return LispProgramResult{}, err }
	var nextManifest *ContentManifest
	if state.contentChanged {
		if snapshot.Version == ^uint64(0) { return LispProgramResult{}, ErrVersionExhausted }
		manifest, manifestErr := NewContentManifest(root, snapshot.Version+1, state.contentManifest.Entries)
		if manifestErr != nil { return LispProgramResult{}, manifestErr }
		nextManifest = &manifest
	}
	return LispProgramResult{Value:value, Mutations:append([]LispMutation(nil), state.mutations...), ContentManifest:nextManifest, Schemas:state.schemaSnapshot(), ExpectedVersion:snapshot.Version, expectedVersionBound:true}, nil
}

// Operation converts the evaluated plan into a normal REP transition operation.
// The operation still cannot commit by itself; RequestTransition owns the commit.
func (r LispProgramResult) Operation() TransitionOperation {
	mutations := append([]LispMutation(nil), r.Mutations...)
	operation := lispPlanOperation{mutations:mutations, expectedVersion:r.ExpectedVersion, versionBound:r.expectedVersionBound}
	if r.ContentManifest != nil { return ContentManifestTransition{Manifest:*r.ContentManifest, Operation:operation} }
	return operation
}

type lispPlanOperation struct {
	mutations []LispMutation
	expectedVersion uint64
	versionBound bool
}

func (op lispPlanOperation) ExpectedEntityVersion() (uint64, bool) { return op.expectedVersion, op.versionBound }

func (op lispPlanOperation) Apply(state *MutableState) error {
	if state == nil {
		return ErrInvalidProposal
	}
	for _, mutation := range op.mutations {
		if mutation.Key == "" {
			return ErrInvalidProposal
		}
		if mutation.Delete {
			state.Delete(mutation.Key)
		} else {
			state.Set(mutation.Key, mutation.Value)
		}
	}
	return nil
}

type lispEnvironment struct {
	parent *lispEnvironment
	values map[string]any
}

func (e *lispEnvironment) get(name string) (any, bool) {
	for current := e; current != nil; current = current.parent {
		value, ok := current.values[name]
		if ok {
			return value, true
		}
	}
	return nil, false
}

func (e *lispEnvironment) define(name string, value any) { e.values[name] = value }

func (e *lispEnvironment) assign(name string, value any) bool {
	for current := e; current != nil; current = current.parent { if _, ok := current.values[name]; ok { current.values[name] = value; return true } }
	return false
}

func normalizeLispLimits(limits LispLimits) LispLimits {
	if limits.MaxCollectionSize < 1 { limits.MaxCollectionSize = defaultLispMaxCollectionSize }
	if limits.MaxCallDepth < 1 { limits.MaxCallDepth = defaultLispMaxCallDepth }
	return limits
}

type lispClosure struct {
	parameters []string
	body []LispExpr
	environment *lispEnvironment
}

type lispMacro struct {
	parameters []string
	body []LispExpr
	environment *lispEnvironment
}

type lispModule struct {
	name string
	exports map[string]any
}

type lispEvaluation struct {
	ctx context.Context
	snapshot map[string]string
	limits LispLimits
	steps int
	callDepth int
	env *lispEnvironment
	mutations []LispMutation
	contentRoot RootCID
	contentStore ContentBlockStore
	contentManifest *ContentManifest
	contentChanged bool
	macroExpansion bool
	migrationMode bool
	schemas map[string]LispSchema
	migrations map[string]*lispClosure
	modules map[ContentCID]*lispModule
	loadingModules map[ContentCID]bool
}

func lispMapKey(value any) (string, bool) {
	switch key := value.(type) { case string: return key, key != ""; case LispSymbol: return string(key), string(key) != ""; case LispSyntax: if !key.expression.IsList { if symbol, ok := key.expression.Atom.(LispSymbol); ok { return string(symbol), string(symbol) != "" } }; return "", false; default: return "", false }
}

func cloneLispMap(values map[string]any) map[string]any {
	result := make(map[string]any, len(values)); for key, value := range values { result[key] = value }; return result
}

func lispJSONValue(value any, maxDepth, maxCollection, depth int) (any, error) {
	if depth > maxDepth { return nil, ErrLispDepthLimit }
	switch typed := value.(type) {
	case nil, bool, string, int64, float64: return typed, nil
	case LispSymbol: return string(typed), nil
	case LispRecord:
		if typed.Type == "" || len(typed.Fields) > maxCollection { return nil, ErrLispCollectionLimit }; fields, err := lispJSONValue(typed.Fields, maxDepth, maxCollection, depth+1); if err != nil { return nil, err }; return map[string]any{"$type":typed.Type,"fields":fields}, nil
	case map[string]any:
		if len(typed) > maxCollection { return nil, ErrLispCollectionLimit }; result := make(map[string]any, len(typed)); for key, item := range typed { value, err := lispJSONValue(item, maxDepth, maxCollection, depth+1); if err != nil { return nil, err }; result[key] = value }; return result, nil
	case []any:
		if len(typed) > maxCollection { return nil, ErrLispCollectionLimit }; result := make([]any, len(typed)); for i, item := range typed { value, err := lispJSONValue(item, maxDepth, maxCollection, depth+1); if err != nil { return nil, err }; result[i] = value }; return result, nil
	default: return nil, ErrLispEvaluation
	}
}

func normalizeLispJSON(value any, maxDepth, maxCollection, depth int) (any, error) {
	if depth > maxDepth { return nil, ErrLispDepthLimit }
	switch typed := value.(type) {
	case json.Number:
		if integer, err := typed.Int64(); err == nil { return integer, nil }; decimal, err := typed.Float64(); if err != nil { return nil, ErrLispEvaluation }; return decimal, nil
	case []any:
		if len(typed) > maxCollection { return nil, ErrLispCollectionLimit }; result := make([]any, len(typed)); for i, item := range typed { normalized, err := normalizeLispJSON(item, maxDepth, maxCollection, depth+1); if err != nil { return nil, err }; result[i] = normalized }; return result, nil
	case map[string]any:
		if len(typed) > maxCollection { return nil, ErrLispCollectionLimit }; result := make(map[string]any, len(typed)); for key, item := range typed { normalized, err := normalizeLispJSON(item, maxDepth, maxCollection, depth+1); if err != nil { return nil, err }; result[key] = normalized }
		if typeName, ok := result["$type"].(string); ok && len(result) == 2 { if fields, valid := result["fields"].(map[string]any); valid { return LispRecord{Type:typeName,Fields:fields}, nil } }; return result, nil
	default: return typed, nil
	}
}
func (s *lispEvaluation) expandMacro(macro *lispMacro, arguments []LispExpr, depth int) (LispExpr, error) {
	if len(arguments) != len(macro.parameters) || s.callDepth >= s.limits.MaxCallDepth { return LispExpr{}, ErrLispMacroExpansion }
	environment := &lispEnvironment{parent:macro.environment, values:make(map[string]any, len(arguments))}
	for i, name := range macro.parameters { environment.define(name, LispSyntax{expression:cloneLispExpr(arguments[i])}) }
	previous, previousMacroMode := s.env, s.macroExpansion; s.env, s.macroExpansion = environment, true; s.callDepth++
	defer func(){ s.env, s.macroExpansion = previous, previousMacroMode; s.callDepth-- }()
	var result any; var err error
	for _, expression := range macro.body { result, err = s.evaluate(expression, depth+1); if err != nil { return LispExpr{}, err } }
	syntax, ok := result.(LispSyntax); if !ok { return LispExpr{}, ErrLispMacroExpansion }
	return cloneLispExpr(syntax.expression), nil
}

func (s *lispEvaluation) expandQuasiquote(expression LispExpr, depth int) (LispExpr, error) {
	if !expression.IsList { return cloneLispExpr(expression), nil }
	if len(expression.Children) > 0 {
		if head, ok := expression.Children[0].Atom.(LispSymbol); ok && string(head) == "unquote" {
			if len(expression.Children) != 2 { return LispExpr{}, ErrLispMacroExpansion }
			value, err := s.evaluate(expression.Children[1], depth+1); if err != nil { return LispExpr{}, err }; return lispValueToExpr(value)
		}
		if head, ok := expression.Children[0].Atom.(LispSymbol); ok && string(head) == "unquote-splicing" { return LispExpr{}, ErrLispMacroExpansion }
	}
	children := make([]LispExpr, 0, len(expression.Children))
	for _, child := range expression.Children {
		if child.IsList && len(child.Children) > 0 {
			if head, ok := child.Children[0].Atom.(LispSymbol); ok && string(head) == "unquote-splicing" {
				if len(child.Children) != 2 { return LispExpr{}, ErrLispMacroExpansion }
				value, err := s.evaluate(child.Children[1], depth+1); if err != nil { return LispExpr{}, err }
				items, ok := value.([]any); if !ok { return LispExpr{}, ErrLispMacroExpansion }
				for _, item := range items { converted, err := lispValueToExpr(item); if err != nil { return LispExpr{}, err }; children = append(children, converted) }; continue
			}
		}
		converted, err := s.expandQuasiquote(child, depth+1); if err != nil { return LispExpr{}, err }; children = append(children, converted)
	}
	return LispExpr{IsList:true, Children:children}, nil
}

func lispValueToExpr(value any) (LispExpr, error) {
	switch typed := value.(type) {
	case LispSyntax: return cloneLispExpr(typed.expression), nil
	case LispExpr: return cloneLispExpr(typed), nil
	case LispSymbol, string, int64, float64, bool: return LispExpr{Atom:typed}, nil
	case nil: return LispExpr{Atom:nil}, nil
	case map[string]any:
		if len(typed) > defaultLispMaxCollectionSize { return LispExpr{}, ErrLispCollectionLimit }; keys := make([]string, 0, len(typed)); for key := range typed { keys = append(keys, key) }; sort.Strings(keys)
		children := []LispExpr{{Atom:LispSymbol("map")}}; for _, key := range keys { keyExpr, _ := lispValueToExpr(key); valueExpr, err := lispValueToExpr(typed[key]); if err != nil { return LispExpr{}, err }; children = append(children, keyExpr, valueExpr) }; return LispExpr{IsList:true,Children:children}, nil
	case LispRecord:
		if typed.Type == "" || len(typed.Fields) > defaultLispMaxCollectionSize { return LispExpr{}, ErrLispCollectionLimit }; keys := make([]string, 0, len(typed.Fields)); for key := range typed.Fields { keys = append(keys, key) }; sort.Strings(keys)
		typeExpr, _ := lispValueToExpr(typed.Type); children := []LispExpr{{Atom:LispSymbol("record")},typeExpr}; for _, key := range keys { keyExpr, _ := lispValueToExpr(key); valueExpr, err := lispValueToExpr(typed.Fields[key]); if err != nil { return LispExpr{}, err }; children = append(children,keyExpr,valueExpr) }; return LispExpr{IsList:true,Children:children}, nil
	case []any:
		children := make([]LispExpr, 0, len(typed)); for _, item := range typed { child, err := lispValueToExpr(item); if err != nil { return LispExpr{}, err }; children = append(children, child) }; return LispExpr{IsList:true, Children:children}, nil
	default: return LispExpr{}, ErrLispMacroExpansion
	}
}

func cloneLispExpr(expression LispExpr) LispExpr {
	copyExpression := LispExpr{Atom:expression.Atom, IsList:expression.IsList}
	if expression.IsList { copyExpression.Children = make([]LispExpr, len(expression.Children)); for i, child := range expression.Children { copyExpression.Children[i] = cloneLispExpr(child) } }
	return copyExpression
}
func (s *lispEvaluation) findContentEntry(name string) (ContentEntry, bool) {
	if s.contentManifest == nil { return ContentEntry{}, false }
	for _, entry := range s.contentManifest.Entries { if entry.Path == name { return entry, true } }
	return ContentEntry{}, false
}

func (s *lispEvaluation) readContentBytes(entry ContentEntry) ([]byte, error) {
	if s.contentStore == nil { return nil, ErrContentStoreRequired }
	block, err := s.contentStore.Get(s.ctx, entry.CID)
	if err != nil || uint64(len(block)) != entry.Size || rawSHA256CID(block) != string(entry.CID) { return nil, ErrInvalidContentManifest }
	return block, nil
}

func (s *lispEvaluation) readContent(entry ContentEntry) (string, error) {
	block, err := s.readContentBytes(entry)
	if err != nil { return "", err }
	if !utf8.Valid(block) { return "", fmt.Errorf("%w: content is not UTF-8 text", ErrLispEvaluation) }
	return string(block), nil
}
func (s *lispEvaluation) evaluate(expression LispExpr, depth int) (any, error) {
	if err := s.ctx.Err(); err != nil {
		return nil, err
	}
	s.steps++
	if s.steps > s.limits.MaxSteps {
		return nil, ErrLispStepLimit
	}
	if depth >= s.limits.MaxDepth {
		return nil, ErrLispDepthLimit
	}
	if !expression.IsList {
		if symbol, ok := expression.Atom.(LispSymbol); ok {
			value, found := s.env.get(string(symbol))
			if !found {
				return nil, fmt.Errorf("%w: unbound symbol %q", ErrLispEvaluation, symbol)
			}
			return value, nil
		}
		return expression.Atom, nil
	}
	if len(expression.Children) == 0 {
		return []any{}, nil
	}
	operator, ok := expression.Children[0].Atom.(LispSymbol)
	if !ok || expression.Children[0].IsList {
		return nil, fmt.Errorf("%w: operator must be a symbol", ErrLispEvaluation)
	}
	arguments := expression.Children[1:]
	if candidate, found := s.env.get(string(operator)); found {
		if macro, ok := candidate.(*lispMacro); ok {
			expanded, err := s.expandMacro(macro, arguments, depth+1)
			if err != nil { return nil, err }
			return s.evaluate(expanded, depth+1)
		}
	}
	switch string(operator) {
	case "quote":
		if len(arguments) != 1 {
			return nil, ErrLispSyntax
		}
		return LispSyntax{expression: arguments[0]}, nil
	case "defmacro":
		if len(arguments) < 3 || arguments[0].IsList || !arguments[1].IsList { return nil, ErrLispSyntax }
		name, ok := arguments[0].Atom.(LispSymbol); if !ok { return nil, ErrLispSyntax }
		parameters := make([]string, 0, len(arguments[1].Children)); seen := make(map[string]bool)
		for _, parameter := range arguments[1].Children { symbol, valid := parameter.Atom.(LispSymbol); if !valid || parameter.IsList || seen[string(symbol)] { return nil, ErrLispSyntax }; seen[string(symbol)] = true; parameters = append(parameters, string(symbol)) }
		macro := &lispMacro{parameters:parameters, body:append([]LispExpr(nil), arguments[2:]...), environment:s.env}
		s.env.define(string(name), macro)
		return macro, nil
	case "quasiquote":
		if len(arguments) != 1 { return nil, ErrLispSyntax }
		expression, err := s.expandQuasiquote(arguments[0], depth+1); if err != nil { return nil, err }
		return LispSyntax{expression:expression}, nil
	case "unquote", "unquote-splicing":
		return nil, ErrLispMacroExpansion
	case "macroexpand-1":
		if len(arguments) != 1 { return nil, ErrLispSyntax }
		value, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		syntax, ok := value.(LispSyntax); if !ok { return nil, ErrLispMacroExpansion }
		if !syntax.expression.IsList || len(syntax.expression.Children) == 0 { return syntax, nil }
		macroName, ok := syntax.expression.Children[0].Atom.(LispSymbol); if !ok { return syntax, nil }
		candidate, found := s.env.get(string(macroName)); if !found { return syntax, nil }
		macro, ok := candidate.(*lispMacro); if !ok { return syntax, nil }
		expanded, err := s.expandMacro(macro, syntax.expression.Children[1:], depth+1); if err != nil { return nil, err }
		return LispSyntax{expression:expanded}, nil

	case "eval":
		if len(arguments) != 1 {
			return nil, ErrLispSyntax
		}
		value, err := s.evaluate(arguments[0], depth+1)
		if err != nil {
			return nil, err
		}
		syntax, ok := value.(LispSyntax)
		if !ok {
			return nil, fmt.Errorf("%w: eval requires quoted syntax", ErrLispEvaluation)
		}
		return s.evaluate(syntax.expression, depth+1)
	case "if":
		if len(arguments) != 3 {
			return nil, ErrLispSyntax
		}
		condition, err := s.evaluate(arguments[0], depth+1)
		if err != nil {
			return nil, err
		}
		truth, err := lispTruth(condition)
		if err != nil {
			return nil, err
		}
		if truth {
			return s.evaluate(arguments[1], depth+1)
		}
		return s.evaluate(arguments[2], depth+1)
	case "begin", "progn":
		var result any
		var err error
		for _, part := range arguments {
			result, err = s.evaluate(part, depth+1)
			if err != nil {
				return nil, err
			}
		}
		return result, nil
	case "define":
		if len(arguments) == 2 && !arguments[0].IsList {
			name, ok := arguments[0].Atom.(LispSymbol)
			if !ok { return nil, ErrLispSyntax }
			value, err := s.evaluate(arguments[1], depth+1)
			if err != nil { return nil, err }
			s.env.define(string(name), value)
			return value, nil
		}
		if len(arguments) >= 2 && arguments[0].IsList && len(arguments[0].Children) > 0 {
			name, ok := arguments[0].Children[0].Atom.(LispSymbol)
			if !ok || arguments[0].Children[0].IsList { return nil, ErrLispSyntax }
			parameters := make([]string, 0, len(arguments[0].Children)-1)
			seen := map[string]bool{}
			for _, parameter := range arguments[0].Children[1:] {
				symbol, valid := parameter.Atom.(LispSymbol)
				if !valid || parameter.IsList || seen[string(symbol)] { return nil, ErrLispSyntax }
				seen[string(symbol)] = true
				parameters = append(parameters, string(symbol))
			}
			closure := &lispClosure{parameters:parameters, body:append([]LispExpr(nil), arguments[1:]...), environment:s.env}
			s.env.define(string(name), closure)
			return closure, nil
		}
		return nil, ErrLispSyntax
	case "defun":
		if len(arguments) < 3 || arguments[1].IsList == false { return nil, ErrLispSyntax }
		name, ok := arguments[0].Atom.(LispSymbol)
		if !ok || arguments[0].IsList { return nil, ErrLispSyntax }
		params := LispExpr{IsList:true, Children:arguments[1].Children}
		lambda := LispExpr{IsList:true, Children:append([]LispExpr{{Atom:LispSymbol("lambda")}, params}, arguments[2:]...)}
		define := LispExpr{IsList:true, Children:[]LispExpr{{Atom:LispSymbol("define")},{Atom:name},lambda}}
		return s.evaluate(define, depth+1)
	case "set!":
		if len(arguments) != 2 || arguments[0].IsList { return nil, ErrLispSyntax }
		name, ok := arguments[0].Atom.(LispSymbol)
		if !ok { return nil, ErrLispSyntax }
		value, err := s.evaluate(arguments[1], depth+1)
		if err != nil { return nil, err }
		if !s.env.assign(string(name), value) { return nil, fmt.Errorf("%w: cannot assign unbound symbol %q", ErrLispEvaluation, name) }
		return value, nil
	case "let":
		if len(arguments) < 2 || !arguments[0].IsList { return nil, ErrLispSyntax }
		bindings := make(map[string]any, len(arguments[0].Children))
		for _, binding := range arguments[0].Children {
			if !binding.IsList || len(binding.Children) != 2 || binding.Children[0].IsList { return nil, ErrLispSyntax }
			name, ok := binding.Children[0].Atom.(LispSymbol)
			if !ok { return nil, ErrLispSyntax }
			if _, duplicate := bindings[string(name)]; duplicate { return nil, ErrLispSyntax }
			value, err := s.evaluate(binding.Children[1], depth+1)
			if err != nil { return nil, err }
			bindings[string(name)] = value
		}
		local := &lispEnvironment{parent:s.env, values:bindings}
		previous := s.env; s.env = local; defer func(){ s.env = previous }()
		var result any
		for _, expression := range arguments[1:] { value, err := s.evaluate(expression, depth+1); if err != nil { return nil, err }; result = value }
		return result, nil
	case "cond":
		for _, clause := range arguments {
			if !clause.IsList || len(clause.Children) < 2 { return nil, ErrLispSyntax }
			isElse := !clause.Children[0].IsList && clause.Children[0].Atom == LispSymbol("else")
			matched := isElse
			if !isElse {
				condition, err := s.evaluate(clause.Children[0], depth+1); if err != nil { return nil, err }
				matched, err = lispTruth(condition); if err != nil { return nil, err }
			}
			if matched { var result any; for _, expression := range clause.Children[1:] { value, err := s.evaluate(expression, depth+1); if err != nil { return nil, err }; result = value }; return result, nil }
		}
		return nil, nil
	case "and", "or":
		wantTrue := string(operator) == "and"
		result := wantTrue
		for _, expression := range arguments {
			value, err := s.evaluate(expression, depth+1); if err != nil { return nil, err }
			truth, err := lispTruth(value); if err != nil { return nil, err }
			if wantTrue && !truth { return false, nil }
			if !wantTrue && truth { return true, nil }
			result = truth
		}
		return result, nil
	case "when", "unless":
		if len(arguments) < 1 { return nil, ErrLispSyntax }
		condition, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		truth, err := lispTruth(condition); if err != nil { return nil, err }
		if (string(operator) == "when" && !truth) || (string(operator) == "unless" && truth) { return nil, nil }
		var result any
		for _, expression := range arguments[1:] { value, err := s.evaluate(expression, depth+1); if err != nil { return nil, err }; result = value }
		return result, nil
	case "lambda":
		if len(arguments) < 2 || !arguments[0].IsList {
			return nil, ErrLispSyntax
		}
		parameters := make([]string, 0, len(arguments[0].Children))
		seenParameters := map[string]bool{}
		for _, parameter := range arguments[0].Children {
			name, ok := parameter.Atom.(LispSymbol)
			if !ok || parameter.IsList {
				return nil, ErrLispSyntax
			}
			if seenParameters[string(name)] { return nil, ErrLispSyntax }; seenParameters[string(name)] = true
			parameters = append(parameters, string(name))
		}
		return &lispClosure{
			parameters: parameters,
			body: append([]LispExpr(nil), arguments[1:]...),
			environment: s.env,
		}, nil
	case "module":
		if len(arguments) < 3 || arguments[0].IsList || !arguments[1].IsList || len(arguments[1].Children) < 2 { return nil, ErrLispModule }
		moduleName, ok := arguments[0].Atom.(string); if !ok || moduleName == "" { return nil, ErrLispModule }
		exportForm := arguments[1]; exportHead, ok := exportForm.Children[0].Atom.(LispSymbol); if !ok || string(exportHead) != "export" { return nil, ErrLispModule }
		exportNames := make([]string, 0, len(exportForm.Children)-1); seenExports := make(map[string]bool)
		for _, item := range exportForm.Children[1:] { name, valid := item.Atom.(LispSymbol); if !valid || item.IsList || seenExports[string(name)] { return nil, ErrLispModule }; seenExports[string(name)] = true; exportNames = append(exportNames, string(name)) }
		moduleEnv := &lispEnvironment{parent:s.env, values:make(map[string]any)}; previous := s.env; s.env = moduleEnv
		var moduleErr error
		for _, body := range arguments[2:] { _, moduleErr = s.evaluate(body, depth+1); if moduleErr != nil { break } }
		s.env = previous; if moduleErr != nil { return nil, moduleErr }
		exports := make(map[string]any, len(exportNames))
		for _, name := range exportNames { value, exists := moduleEnv.values[name]; if !exists { return nil, fmt.Errorf("%w: exported symbol %q is not defined by module", ErrLispModule, name) }; exports[name] = value }
		return &lispModule{name:moduleName, exports:exports}, nil
	case "load-module":
		if len(arguments) != 1 { return nil, ErrLispSyntax }
		if s.contentStore == nil || s.contentManifest == nil { return nil, ErrContentStoreRequired }
		pathValue, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		name, ok := pathValue.(string); if !ok { return nil, ErrLispModule }
		entry, exists := s.findContentEntry(name); if !exists { return nil, ErrLispModule }
		if cached := s.modules[entry.CID]; cached != nil { return cached, nil }
		if s.loadingModules[entry.CID] { return nil, fmt.Errorf("%w: cyclic module dependency", ErrLispModule) }
		s.loadingModules[entry.CID] = true
		defer delete(s.loadingModules, entry.CID)
		source, err := s.readContent(entry); if err != nil { return nil, err }
		program, err := CompileLispAI(source); if err != nil { return nil, err }
		value, err := s.evaluate(program.root, depth+1); if err != nil { return nil, err }
		module, ok := value.(*lispModule); if !ok { return nil, ErrLispModule }
		s.modules[entry.CID] = module; return module, nil
	case "module-ref", "import-module":
		if len(arguments) < 2 || len(arguments) > 3 { return nil, ErrLispSyntax }
		moduleValue, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		module, ok := moduleValue.(*lispModule); if !ok { return nil, ErrLispModule }
		nameValue, err := s.evaluate(arguments[1], depth+1); if err != nil { return nil, err }
		name, ok := nameValue.(string); if !ok { return nil, ErrLispModule }
		exported, exists := module.exports[name]; if !exists { return nil, fmt.Errorf("%w: symbol %q is not exported", ErrLispModule, name) }
		if string(operator) == "module-ref" { if len(arguments) != 2 { return nil, ErrLispSyntax }; return exported, nil }
		alias := name; if len(arguments) == 3 { aliasValue, err := s.evaluate(arguments[2], depth+1); if err != nil { return nil, err }; alias, ok = aliasValue.(string); if !ok || alias == "" { return nil, ErrLispModule } }
		s.env.define(alias, exported); return exported, nil
	case "import-all":
		if len(arguments) != 1 { return nil, ErrLispSyntax }
		moduleValue, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		module, ok := moduleValue.(*lispModule); if !ok { return nil, ErrLispModule }
		names := make([]string, 0, len(module.exports)); for name := range module.exports { names = append(names, name) }; sort.Strings(names)
		for _, name := range names { if _, exists := s.env.get(name); exists { return nil, fmt.Errorf("%w: import would shadow %q", ErrLispModule, name) }; s.env.define(name, module.exports[name]) }
		return module, nil

	case "map":
		if len(arguments)%2 != 0 || len(arguments)/2 > s.limits.MaxCollectionSize { return nil, ErrLispSyntax }
		values, err := s.evaluateArguments(arguments, depth+1); if err != nil { return nil, err }
		result := make(map[string]any, len(values)/2)
		for i := 0; i < len(values); i += 2 { key, ok := lispMapKey(values[i]); if !ok { return nil, ErrLispEvaluation }; if _, exists := result[key]; exists { return nil, ErrLispSyntax }; result[key] = values[i+1] }
		return result, nil
	case "map-get":
		if len(arguments) < 2 || len(arguments) > 3 { return nil, ErrLispSyntax }
		mapValue, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }; values, ok := mapValue.(map[string]any); if !ok { return nil, ErrLispEvaluation }
		keyValue, err := s.evaluate(arguments[1], depth+1); if err != nil { return nil, err }; key, ok := lispMapKey(keyValue); if !ok { return nil, ErrLispEvaluation }
		if value, exists := values[key]; exists { return value, nil }; if len(arguments) == 3 { return s.evaluate(arguments[2], depth+1) }; return nil, nil
	case "map-set":
		if len(arguments) != 3 { return nil, ErrLispSyntax }
		mapValue, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }; values, ok := mapValue.(map[string]any); if !ok { return nil, ErrLispEvaluation }
		keyValue, err := s.evaluate(arguments[1], depth+1); if err != nil { return nil, err }; key, ok := lispMapKey(keyValue); if !ok { return nil, ErrLispEvaluation }
		value, err := s.evaluate(arguments[2], depth+1); if err != nil { return nil, err }; result := cloneLispMap(values); result[key] = value; return result, nil
	case "map-keys":
		if len(arguments) != 1 { return nil, ErrLispSyntax }
		mapValue, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }; values, ok := mapValue.(map[string]any); if !ok { return nil, ErrLispEvaluation }
		if len(values) > s.limits.MaxCollectionSize { return nil, ErrLispCollectionLimit }; keys := make([]string, 0, len(values)); for key := range values { keys = append(keys, key) }; sort.Strings(keys)
		result := make([]any, len(keys)); for i, key := range keys { result[i] = key }; return result, nil
	case "map-merge":
		if len(arguments) != 2 { return nil, ErrLispSyntax }
		leftValue, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }; left, ok := leftValue.(map[string]any); if !ok { return nil, ErrLispEvaluation }
		rightValue, err := s.evaluate(arguments[1], depth+1); if err != nil { return nil, err }; right, ok := rightValue.(map[string]any); if !ok { return nil, ErrLispEvaluation }
		if len(left)+len(right) > s.limits.MaxCollectionSize { return nil, ErrLispCollectionLimit }; result := cloneLispMap(left); for key, value := range right { result[key] = value }; return result, nil
	case "deftype":
		if s.macroExpansion || s.migrationMode { return nil, ErrLispSchema }
		return s.defineSchema(arguments, depth+1)
	case "defmigration":
		if s.macroExpansion || s.migrationMode { return nil, ErrLispMigration }
		return s.defineMigration(arguments, depth+1)
	case "migrate-content":
		if s.macroExpansion { return nil, ErrLispMacroEffect }
		if s.migrationMode { return nil, ErrLispMigrationEffect }
		if len(arguments) != 2 || s.contentStore == nil || s.contentManifest == nil { return nil, ErrContentStoreRequired }
		values, err := s.evaluateArguments(arguments, depth+1); if err != nil { return nil, err }
		logicalPath, pathOK := values[0].(string); target, targetOK := values[1].(string)
		if !pathOK || !targetOK || logicalPath == "" || isReservedLispContentPath(logicalPath) { return nil, ErrLispMigration }
		entry, exists := s.findContentEntry(logicalPath); if !exists { return nil, ErrLispMigration }
		encoded, err := s.readContentBytes(entry); if err != nil { return nil, err }
		decoded, err := decodeLispJSON(encoded, s.limits.MaxDepth, s.limits.MaxCollectionSize); if err != nil { return nil, err }
		record, ok := decoded.(LispRecord); if !ok { return nil, ErrLispMigration }
		canonicalValue, err := lispJSONValue(record, s.limits.MaxDepth, s.limits.MaxCollectionSize, 0); if err != nil { return nil, err }
		canonicalBytes, err := json.Marshal(canonicalValue); if err != nil || !bytes.Equal(canonicalBytes, encoded) { return nil, ErrLispMigration }
		migrated, err := s.previewMigration(record, target, depth+1); if err != nil { return nil, err }
		jsonValue, err := lispJSONValue(migrated, s.limits.MaxDepth, s.limits.MaxCollectionSize, 0); if err != nil { return nil, err }
		content, err := json.Marshal(jsonValue); if err != nil { return nil, ErrLispMigration }
		nextEntry, err := StoreContentEntry(s.ctx, s.contentStore, logicalPath, entry.MediaType, content); if err != nil { return nil, err }
		entries := append([]ContentEntry(nil), s.contentManifest.Entries...)
		replaced := false
		for i := range entries { if entries[i].Path == logicalPath { entries[i] = nextEntry; replaced = true; break } }
		if !replaced { return nil, ErrLispMigration }
		manifest, err := NewContentManifest(s.contentRoot, s.contentManifest.EntityVersion, entries); if err != nil { return nil, err }
		s.contentManifest = &manifest; s.contentChanged = true
		return string(nextEntry.CID), nil
	case "preview-migration":
		if len(arguments) != 2 { return nil, ErrLispSyntax }
		value, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		record, ok := value.(LispRecord); if !ok { return nil, ErrLispMigration }
		targetValue, err := s.evaluate(arguments[1], depth+1); if err != nil { return nil, err }
		target, ok := targetValue.(string); if !ok { return nil, ErrLispMigration }
		return s.previewMigration(record, target, depth+1)
	case "validate-record":
		if len(arguments) != 1 { return nil, ErrLispSyntax }
		value, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		record, ok := value.(LispRecord); if !ok { return nil, ErrLispSchemaValidation }
		schema, exists := s.schemas[record.Type]; if !exists { return nil, ErrLispSchemaUnknown }
		if err := validateLispRecordTree(record, s.schemas, s.limits.MaxDepth, s.limits.MaxCollectionSize); err != nil { return nil, err }
		return true, nil
	case "record":
		if len(arguments) < 1 || (len(arguments)-1)%2 != 0 || (len(arguments)-1)/2 > s.limits.MaxCollectionSize { return nil, ErrLispSyntax }
		values, err := s.evaluateArguments(arguments, depth+1); if err != nil { return nil, err }; typeName, ok := values[0].(string); if !ok || typeName == "" { return nil, ErrLispEvaluation }
		fields := make(map[string]any, (len(values)-1)/2); for i := 1; i < len(values); i += 2 { key, ok := lispMapKey(values[i]); if !ok { return nil, ErrLispEvaluation }; if _, exists := fields[key]; exists { return nil, ErrLispSyntax }; fields[key] = values[i+1] }
		record := LispRecord{Type:typeName, Fields:fields}
		if len(s.schemas) > 0 {
			schema, exists := s.schemas[typeName]; if !exists { return nil, ErrLispSchemaUnknown }
			if err := validateLispRecordTree(record, s.schemas, s.limits.MaxDepth, s.limits.MaxCollectionSize); err != nil { return nil, err }
		}
		return record, nil
	case "record-type", "record-fields":
		if len(arguments) != 1 { return nil, ErrLispSyntax }; value, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }; record, ok := value.(LispRecord); if !ok { return nil, ErrLispEvaluation }
		if string(operator) == "record-type" { return record.Type, nil }; return cloneLispMap(record.Fields), nil
	case "record-get":
		if len(arguments) < 2 || len(arguments) > 3 { return nil, ErrLispSyntax }
		value, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }; record, ok := value.(LispRecord); if !ok { return nil, ErrLispEvaluation }
		keyValue, err := s.evaluate(arguments[1], depth+1); if err != nil { return nil, err }; key, ok := lispMapKey(keyValue); if !ok { return nil, ErrLispEvaluation }
		if field, exists := record.Fields[key]; exists { return field, nil }; if len(arguments) == 3 { return s.evaluate(arguments[2], depth+1) }; return nil, nil
	case "record-set":
		if len(arguments) != 3 { return nil, ErrLispSyntax }
		value, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }; record, ok := value.(LispRecord); if !ok { return nil, ErrLispEvaluation }
		keyValue, err := s.evaluate(arguments[1], depth+1); if err != nil { return nil, err }; key, ok := lispMapKey(keyValue); if !ok { return nil, ErrLispEvaluation }
		field, err := s.evaluate(arguments[2], depth+1); if err != nil { return nil, err }; copyRecord := LispRecord{Type:record.Type, Fields:cloneLispMap(record.Fields)}; copyRecord.Fields[key] = field
		if _, exists := s.schemas[record.Type]; exists { if err := validateLispRecordTree(copyRecord, s.schemas, s.limits.MaxDepth, s.limits.MaxCollectionSize); err != nil { return nil, err } } else if len(s.schemas) > 0 { return nil, ErrLispSchemaUnknown }
		return copyRecord, nil
	case "to-json":
		if len(arguments) != 1 { return nil, ErrLispSyntax }; value, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		jsonValue, err := lispJSONValue(value, s.limits.MaxDepth, s.limits.MaxCollectionSize, 0); if err != nil { return nil, err }; encoded, err := json.Marshal(jsonValue); if err != nil { return nil, fmt.Errorf("%w: JSON encoding failed", ErrLispEvaluation) }; return string(encoded), nil
	case "from-json":
		if len(arguments) != 1 { return nil, ErrLispSyntax }; value, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }; source, ok := value.(string); if !ok || len(source) > defaultLispMaxSourceBytes { return nil, ErrLispSourceLimit }
		decoder := json.NewDecoder(bytes.NewBufferString(source)); decoder.UseNumber(); var decoded any; if err := decoder.Decode(&decoded); err != nil { return nil, ErrLispEvaluation }; var trailing any; if err := decoder.Decode(&trailing); err != io.EOF { return nil, ErrLispEvaluation }; return normalizeLispJSON(decoded, s.limits.MaxDepth, s.limits.MaxCollectionSize, 0)
	case "get":
		if len(arguments) != 1 {
			return nil, ErrLispSyntax
		}
		key, err := s.evaluate(arguments[0], depth+1)
		if err != nil {
			return nil, err
		}
		name, ok := key.(string)
		if !ok {
			return nil, fmt.Errorf("%w: get key must be a string", ErrLispEvaluation)
		}
		value, exists := s.snapshot[name]
		if !exists {
			return nil, nil
		}
		return value, nil
	case "content-get", "content-has?":
		if len(arguments) != 1 { return nil, ErrLispSyntax }
		if s.contentStore == nil || s.contentManifest == nil { return nil, ErrContentStoreRequired }
		pathValue, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		name, ok := pathValue.(string); if !ok { return nil, ErrLispEvaluation }
		entry, exists := s.findContentEntry(name)
		if string(operator) == "content-has?" { return exists, nil }
		if !exists { return nil, nil }
		return s.readContent(entry)
	case "content-list":
		if len(arguments) != 0 { return nil, ErrLispSyntax }
		if s.contentManifest == nil { return nil, ErrContentStoreRequired }
		if len(s.contentManifest.Entries) > s.limits.MaxCollectionSize { return nil, ErrLispCollectionLimit }
		paths := make([]string, 0, len(s.contentManifest.Entries))
		for _, entry := range s.contentManifest.Entries { paths = append(paths, entry.Path) }
		sort.Strings(paths)
		values := make([]any, len(paths)); for i, item := range paths { values[i] = item }
		return values, nil
	case "load-content":
		if len(arguments) != 1 { return nil, ErrLispSyntax }
		if s.contentStore == nil || s.contentManifest == nil { return nil, ErrContentStoreRequired }
		pathValue, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		name, ok := pathValue.(string); if !ok { return nil, ErrLispEvaluation }
		entry, exists := s.findContentEntry(name); if !exists { return nil, ErrLispEvaluation }
		source, err := s.readContent(entry); if err != nil { return nil, err }
		program, err := CompileLispAI(source); if err != nil { return nil, err }
		return s.evaluate(program.root, depth+1)
	case "eval-string":
		if len(arguments) != 1 { return nil, ErrLispSyntax }
		sourceValue, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		source, ok := sourceValue.(string); if !ok { return nil, ErrLispEvaluation }
		program, err := CompileLispAI(source); if err != nil { return nil, err }
		return s.evaluate(program.root, depth+1)
	case "propose-content-set":
		if s.macroExpansion { return nil, ErrLispMacroEffect }
		if s.migrationMode { return nil, ErrLispMigrationEffect }
		if len(arguments) != 3 { return nil, ErrLispSyntax }
		if s.contentStore == nil || s.contentManifest == nil { return nil, ErrContentStoreRequired }
		values, err := s.evaluateArguments(arguments, depth+1); if err != nil { return nil, err }
		logicalPath, pOK := values[0].(string); mediaType, mOK := values[1].(string); content, cOK := values[2].(string)
		if !pOK || !mOK || !cOK { return nil, ErrLispEvaluation }
		if isReservedLispContentPath(logicalPath) { return nil, ErrLispSchema }
		entry, err := StoreContentEntry(s.ctx, s.contentStore, logicalPath, mediaType, []byte(content)); if err != nil { return nil, err }
		entries := append([]ContentEntry(nil), s.contentManifest.Entries...); replaced := false
		for i := range entries { if entries[i].Path == logicalPath { entries[i] = entry; replaced = true; break } }
		if !replaced { entries = append(entries, entry) }
		manifest, err := NewContentManifest(s.contentRoot, s.contentManifest.EntityVersion, entries); if err != nil { return nil, err }
		s.contentManifest = &manifest; s.contentChanged = true
		return string(entry.CID), nil
	case "propose-content-delete":
		if s.macroExpansion { return nil, ErrLispMacroEffect }
		if s.migrationMode { return nil, ErrLispMigrationEffect }
		if len(arguments) != 1 { return nil, ErrLispSyntax }
		if s.contentManifest == nil { return nil, ErrContentStoreRequired }
		pathValue, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		name, ok := pathValue.(string); if !ok || name == "" || isReservedLispContentPath(name) { return nil, ErrLispEvaluation }
		entries := make([]ContentEntry, 0, len(s.contentManifest.Entries)); removed := false
		for _, entry := range s.contentManifest.Entries { if entry.Path == name { removed = true; continue }; entries = append(entries, entry) }
		if removed { manifest, err := NewContentManifest(s.contentRoot, s.contentManifest.EntityVersion, entries); if err != nil { return nil, err }; s.contentManifest = &manifest; s.contentChanged = true }
		return removed, nil
	case "propose-set":
		if s.macroExpansion { return nil, ErrLispMacroEffect }
		if s.migrationMode { return nil, ErrLispMigrationEffect }
		if len(arguments) != 2 {
			return nil, ErrLispSyntax
		}
		key, err := s.evaluate(arguments[0], depth+1)
		if err != nil {
			return nil, err
		}
		value, err := s.evaluate(arguments[1], depth+1)
		if err != nil {
			return nil, err
		}
		keyString, keyOK := key.(string)
		valueString, valueOK := value.(string)
		if !keyOK || !valueOK || keyString == "" {
			return nil, fmt.Errorf("%w: propose-set requires non-empty string key and string value", ErrLispEvaluation)
		}
		s.mutations = append(s.mutations, LispMutation{Key: keyString, Value: valueString})
		return valueString, nil
	case "propose-delete":
		if s.macroExpansion { return nil, ErrLispMacroEffect }
		if s.migrationMode { return nil, ErrLispMigrationEffect }
		if len(arguments) != 1 {
			return nil, ErrLispSyntax
		}
		key, err := s.evaluate(arguments[0], depth+1)
		if err != nil {
			return nil, err
		}
		keyString, ok := key.(string)
		if !ok || keyString == "" {
			return nil, fmt.Errorf("%w: propose-delete requires a non-empty string key", ErrLispEvaluation)
		}
		s.mutations = append(s.mutations, LispMutation{Key: keyString, Delete: true})
		return nil, nil
	case "equal?":
		if len(arguments) != 2 {
			return nil, ErrLispSyntax
		}
		left, err := s.evaluate(arguments[0], depth+1)
		if err != nil {
			return nil, err
		}
		right, err := s.evaluate(arguments[1], depth+1)
		if err != nil {
			return nil, err
		}
		return reflect.DeepEqual(left, right), nil
	case "list":
		if len(arguments) > s.limits.MaxCollectionSize { return nil, ErrLispCollectionLimit }
		values := make([]any, 0, len(arguments))
		for _, argument := range arguments {
			value, err := s.evaluate(argument, depth+1)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		return values, nil
	case "not":
		if len(arguments) != 1 { return nil, ErrLispSyntax }
		value, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		truth, err := lispTruth(value); if err != nil { return nil, err }; return !truth, nil
	case "+", "-", "*", "/":
		values, err := s.evaluateArguments(arguments, depth+1); if err != nil { return nil, err }
		return lispArithmetic(string(operator), values)
	case "<", "<=", ">", ">=":
		if len(arguments) != 2 { return nil, ErrLispSyntax }
		values, err := s.evaluateArguments(arguments, depth+1); if err != nil { return nil, err }
		left, ok1 := values[0].(int64); right, ok2 := values[1].(int64)
		if !ok1 || !ok2 { return nil, ErrLispArithmetic }
		switch string(operator) { case "<": return left < right, nil; case "<=": return left <= right, nil; case ">": return left > right, nil; default: return left >= right, nil }
	case "string-append":
		values, err := s.evaluateArguments(arguments, depth+1); if err != nil { return nil, err }
		var builder strings.Builder
		for _, value := range values { part, ok := value.(string); if !ok { return nil, ErrLispEvaluation }; builder.WriteString(part) }
		return builder.String(), nil
	case "length":
		if len(arguments) != 1 { return nil, ErrLispSyntax }
		value, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		switch typed := value.(type) { case string: return int64(len([]rune(typed))), nil; case []any: return int64(len(typed)), nil; default: return nil, ErrLispEvaluation }
	case "car", "first", "cdr", "rest":
		if len(arguments) != 1 { return nil, ErrLispSyntax }
		value, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		list, ok := value.([]any); if !ok { return nil, ErrLispEvaluation }
		if string(operator) == "car" || string(operator) == "first" { if len(list)==0 { return nil,nil }; return list[0],nil }
		if len(list)==0 { return []any{},nil }; return append([]any(nil),list[1:]...),nil
	case "cons":
		if len(arguments) != 2 { return nil, ErrLispSyntax }
		head, err := s.evaluate(arguments[0], depth+1); if err != nil { return nil, err }
		tail, err := s.evaluate(arguments[1], depth+1); if err != nil { return nil, err }
		list, ok := tail.([]any); if !ok || len(list)+1 > s.limits.MaxCollectionSize { return nil, ErrLispCollectionLimit }
		return append([]any{head},list...),nil
	case "append":
		values, err := s.evaluateArguments(arguments, depth+1); if err != nil { return nil, err }
		result := []any{}
		for _, value := range values { list, ok := value.([]any); if !ok || len(result)+len(list)>s.limits.MaxCollectionSize { return nil, ErrLispCollectionLimit }; result=append(result,list...) }
		return result,nil
	case "null?":
		if len(arguments)!=1 { return nil,ErrLispSyntax }
		value,err:=s.evaluate(arguments[0],depth+1); if err!=nil{return nil,err}
		if value==nil{return true,nil}; list,ok:=value.([]any); return ok && len(list)==0,nil
	case "has-key?":
		if len(arguments)!=1 { return nil,ErrLispSyntax }
		key,err:=s.evaluate(arguments[0],depth+1); if err!=nil{return nil,err}
		name,ok:=key.(string); if !ok{return nil,ErrLispEvaluation}; _,exists:=s.snapshot[name]; return exists,nil
	case "keys":
		if len(arguments)!=0 { return nil,ErrLispSyntax }
		keys:=make([]string,0,len(s.snapshot)); for key:=range s.snapshot{keys=append(keys,key)}; sort.Strings(keys)
		if len(keys)>s.limits.MaxCollectionSize{return nil,ErrLispCollectionLimit}
		result:=make([]any,len(keys)); for i,key:=range keys{result[i]=key}; return result,nil
	case "apply":
		if len(arguments) != 2 {
			return nil, ErrLispSyntax
		}
		function, err := s.evaluate(arguments[0], depth+1)
		if err != nil {
			return nil, err
		}
		values, err := s.evaluate(arguments[1], depth+1)
		if err != nil {
			return nil, err
		}
		list, ok := values.([]any)
		if !ok {
			return nil, fmt.Errorf("%w: apply requires a list of arguments", ErrLispEvaluation)
		}
		return s.apply(function, list, depth+1)
	default:
		function, found := s.env.get(string(operator))
		if !found {
			return nil, fmt.Errorf("%w: unknown form %q", ErrLispEvaluation, operator)
		}
		values := make([]any, 0, len(arguments))
		for _, argument := range arguments {
			value, err := s.evaluate(argument, depth+1)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		return s.apply(function, values, depth+1)
	}
}

func (s *lispEvaluation) evaluateArguments(expressions []LispExpr, depth int) ([]any, error) {
	if len(expressions) > s.limits.MaxCollectionSize { return nil, ErrLispCollectionLimit }
	values := make([]any, 0, len(expressions))
	for _, expression := range expressions { value, err := s.evaluate(expression, depth+1); if err != nil { return nil, err }; values = append(values, value) }
	return values, nil
}

func (s *lispEvaluation) apply(function any, arguments []any, depth int) (any, error) {
	if len(arguments) > s.limits.MaxCollectionSize { return nil, ErrLispCollectionLimit }
	if s.callDepth >= s.limits.MaxCallDepth { return nil, ErrLispDepthLimit }
	closure, ok := function.(*lispClosure)
	if !ok {
		return nil, fmt.Errorf("%w: value is not callable", ErrLispEvaluation)
	}
	if len(arguments) != len(closure.parameters) {
		return nil, fmt.Errorf("%w: function expects %d arguments, got %d", ErrLispEvaluation, len(closure.parameters), len(arguments))
	}
	environment := &lispEnvironment{parent: closure.environment, values: make(map[string]any, len(arguments))}
	for index, name := range closure.parameters {
		environment.define(name, arguments[index])
	}
	previous := s.env
	s.env = environment
	s.callDepth++
	defer func() { s.env = previous; s.callDepth-- }()
	var result any
	var err error
	for _, expression := range closure.body {
		result, err = s.evaluate(expression, depth+1)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func lispArithmetic(operator string, values []any) (any, error) {
	if operator == "-" && len(values)==1 { value,ok:=values[0].(int64); if !ok || value == -1<<63 { return nil,ErrLispArithmetic }; return -value,nil }
	if operator == "/" && len(values)!=2 { return nil,ErrLispSyntax }
	if (operator=="+" || operator=="*") && len(values)==0 { if operator=="+" { return int64(0),nil }; return int64(1),nil }
	if (operator=="-" || operator=="/") && len(values)<2 { return nil,ErrLispSyntax }
	convert:=func(v any)(*big.Int,bool){ n,ok:=v.(int64); if !ok{return nil,false}; return big.NewInt(n),true }
	var result *big.Int
	for i,value:=range values {
		current,ok:=convert(value); if !ok{return nil,ErrLispArithmetic}
		if i==0 { result=current; continue }
		switch operator {
		case "+": result.Add(result,current)
		case "-": result.Sub(result,current)
		case "*": result.Mul(result,current)
		case "/": if current.Sign()==0 {return nil,ErrLispArithmetic}; quotient,remainder:=new(big.Int),new(big.Int); quotient.QuoRem(result,current,remainder); if remainder.Sign()!=0{return nil,ErrLispArithmetic}; result=quotient
		}
		if !result.IsInt64(){return nil,ErrLispArithmetic}
	}
	return result.Int64(),nil
}

func lispTruth(value any) (bool, error) {
	switch typed := value.(type) {
	case bool:
		return typed, nil
	case ZyrionValue:
		switch typed {
		case ZyrionFalse:
			return false, nil
		case ZyrionTrue:
			return true, nil
		case ZyrionIndeterminate:
			return false, ErrLispIndeterminateCondition
		default:
			return false, ErrZyrionInvalidValue
		}
	default:
		return false, fmt.Errorf("%w: if condition must be boolean or resolved Zyrion value", ErrLispEvaluation)
	}
}

func tokenizeLispAI(source string) ([]string, error) {
	var tokens []string
	runes := []rune(source)
	for index := 0; index < len(runes); {
		current := runes[index]
		if unicode.IsSpace(current) {
			index++
			continue
		}
		if current == ';' {
			for index < len(runes) && runes[index] != '\n' {
				index++
			}
			continue
		}
		if current == '(' || current == ')' {
			tokens = append(tokens, string(current))
			index++
			continue
		}
		if current == '"' {
			start := index
			index++
			escaped := false
			for index < len(runes) {
				if runes[index] == '"' && !escaped {
					index++
					break
				}
				if runes[index] == '\\' && !escaped {
					escaped = true
				} else {
					escaped = false
				}
				index++
			}
			if index > len(runes) || runes[index-1] != '"' {
				return nil, ErrLispSyntax
			}
			token := string(runes[start:index])
			if _, err := strconv.Unquote(token); err != nil {
				return nil, ErrLispSyntax
			}
			tokens = append(tokens, token)
			continue
		}
		start := index
		for index < len(runes) && !unicode.IsSpace(runes[index]) && runes[index] != '(' && runes[index] != ')' && runes[index] != ';' {
			index++
		}
		tokens = append(tokens, string(runes[start:index]))
	}
	return tokens, nil
}

func parseLispAI(tokens []string, index int) (LispExpr, int, error) { return parseLispAIAt(tokens, index, 0, defaultLispMaxParseDepth) }

func parseLispAIAt(tokens []string, index, depth, maxDepth int) (LispExpr, int, error) {
	if depth >= maxDepth { return LispExpr{}, index, ErrLispParseDepthLimit }
	if index >= len(tokens) || tokens[index] == ")" {
		return LispExpr{}, index, ErrLispSyntax
	}
	if tokens[index] == "(" {
		children := make([]LispExpr, 0)
		index++
		for index < len(tokens) && tokens[index] != ")" {
			child, next, err := parseLispAIAt(tokens, index, depth+1, maxDepth)
			if err != nil {
				return LispExpr{}, index, err
			}
			children = append(children, child)
			index = next
		}
		if index >= len(tokens) || tokens[index] != ")" {
			return LispExpr{}, index, ErrLispSyntax
		}
		return LispExpr{Children: children, IsList: true}, index + 1, nil
	}
	token := tokens[index]
	if strings.HasPrefix(token, "\"") {
		value, err := strconv.Unquote(token)
		if err != nil {
			return LispExpr{}, index, ErrLispSyntax
		}
		return LispExpr{Atom: value}, index + 1, nil
	}
	switch token {
	case "true":
		return LispExpr{Atom: true}, index + 1, nil
	case "false":
		return LispExpr{Atom: false}, index + 1, nil
	}
	if integer, err := strconv.ParseInt(token, 10, 64); err == nil {
		return LispExpr{Atom: integer}, index + 1, nil
	}
	return LispExpr{Atom: LispSymbol(token)}, index + 1, nil
}
