package per

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"unicode"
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
	if err != nil || next != len(tokens) {
		return nil, ErrLispSyntax
	}
	return &LispProgram{root: root}, nil
}

// Evaluate reads a defensive entity snapshot and produces a transition plan.
// It never mutates the Entity or Snapshot. The returned plan only takes effect
// if its Operation is submitted through RequestTransition.
func (p *LispProgram) Evaluate(ctx context.Context, snapshot Snapshot, limits LispLimits) (LispProgramResult, error) {
	if p == nil || ctx == nil || limits.MaxSteps < 1 || limits.MaxDepth < 1 {
		return LispProgramResult{}, ErrInvalidProposal
	}
	state := &lispEvaluation{
		ctx: ctx,
		snapshot: snapshot.Data(),
		limits: normalizeLispLimits(limits),
		env: &lispEnvironment{values: make(map[string]any)},
	}
	value, err := state.evaluate(p.root, 0)
	if err != nil {
		return LispProgramResult{}, err
	}
	return LispProgramResult{
		Value: value,
		Mutations: append([]LispMutation(nil), state.mutations...),
		ExpectedVersion: snapshot.Version,
		expectedVersionBound: true,
	}, nil
}

// Operation converts the evaluated plan into a normal REP transition operation.
// The operation still cannot commit by itself; RequestTransition owns the commit.
func (r LispProgramResult) Operation() TransitionOperation {
	mutations := append([]LispMutation(nil), r.Mutations...)
	return lispPlanOperation{mutations: mutations, expectedVersion:r.ExpectedVersion, versionBound:r.expectedVersionBound}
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
	body       []LispExpr
	environment *lispEnvironment
}

type lispEvaluation struct {
	ctx context.Context
	snapshot map[string]string
	limits LispLimits
	steps int
	callDepth int
	env *lispEnvironment
	mutations []LispMutation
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
	switch string(operator) {
	case "quote":
		if len(arguments) != 1 {
			return nil, ErrLispSyntax
		}
		return LispSyntax{expression: arguments[0]}, nil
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
	case "begin":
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
		if len(arguments) != 2 || arguments[0].IsList {
			return nil, ErrLispSyntax
		}
		name, ok := arguments[0].Atom.(LispSymbol)
		if !ok {
			return nil, ErrLispSyntax
		}
		value, err := s.evaluate(arguments[1], depth+1)
		if err != nil {
			return nil, err
		}
		s.env.define(string(name), value)
		return value, nil
	case "lambda":
		if len(arguments) < 2 || !arguments[0].IsList {
			return nil, ErrLispSyntax
		}
		parameters := make([]string, 0, len(arguments[0].Children))
		for _, parameter := range arguments[0].Children {
			name, ok := parameter.Atom.(LispSymbol)
			if !ok || parameter.IsList {
				return nil, ErrLispSyntax
			}
			parameters = append(parameters, string(name))
		}
		return &lispClosure{
			parameters: parameters,
			body: append([]LispExpr(nil), arguments[1:]...),
			environment: s.env,
		}, nil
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
	case "propose-set":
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
		values := make([]any, 0, len(arguments))
		for _, argument := range arguments {
			value, err := s.evaluate(argument, depth+1)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		return values, nil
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

func (s *lispEvaluation) apply(function any, arguments []any, depth int) (any, error) {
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
	defer func() { s.env = previous }()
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
