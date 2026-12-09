// ES: Evaluador LispAI puro. Las formas con efectos solo producen propuestas
// tipadas; nunca escriben en la entidad ni acceden a servicios del host.
// EN: Pure LispAI evaluator. Effectful forms only produce typed proposals; they
// never write to an entity or access host services.
package per

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// LispEnvironment is a lexical scope. Child scopes resolve through their parents.
type LispEnvironment struct {
	parent *LispEnvironment
	values map[string]LispValue
}

// NewLispEnvironment creates an empty lexical scope optionally enclosed by parent.
func NewLispEnvironment(parent *LispEnvironment) *LispEnvironment {
	return &LispEnvironment{parent: parent, values: make(map[string]LispValue)}
}

// Define binds a value in the current lexical scope.
func (e *LispEnvironment) Define(name string, value LispValue) error {
	if e == nil || value == nil {
		return fmt.Errorf("per: invalid LispAI environment binding")
	}
	if _, err := NewLispSymbol(name); err != nil {
		return err
	}
	e.values[name] = value
	return nil
}

// Lookup resolves a symbol in the current scope and then its lexical parents.
func (e *LispEnvironment) Lookup(name string) (LispValue, bool) {
	for scope := e; scope != nil; scope = scope.parent {
		if value, ok := scope.values[name]; ok {
			return value, true
		}
	}
	return nil, false
}

// Set updates the nearest existing lexical binding; it never creates a new one.
func (e *LispEnvironment) Set(name string, value LispValue) error {
	if e == nil || value == nil {
		return fmt.Errorf("per: invalid LispAI environment assignment")
	}
	for scope := e; scope != nil; scope = scope.parent {
		if _, ok := scope.values[name]; ok {
			scope.values[name] = value
			return nil
		}
	}
	return fmt.Errorf("per: unbound LispAI symbol %q", name)
}

// LispProposalKind identifies a proposed entity-memory operation.
type LispProposalKind uint8

const (
	LispProposalRemember LispProposalKind = iota + 1
	LispProposalDelete
)

// LispProposal is data for a later PER adapter; it is not an authorization token.
type LispProposal struct {
	Kind  LispProposalKind
	Key   string
	Value string
}

// LispEvaluation contains the computed value and ordered, uncommitted proposals.
type LispEvaluation struct {
	Value     LispValue
	Proposals []LispProposal
}

// LispEvalOptions bounds evaluation and provides a read-only committed memory view.
// Memory must remain immutable for the duration of EvaluateLisp; the evaluator
// reads it lazily and never clones the entire caller-owned map.
type LispEvalOptions struct {
	MaxSteps         int
	MaxDepth         int
	MaxStringBytes   int
	MaxProposalBytes int
	Memory           map[string]string
}

// DefaultLispEvalOptions returns conservative evaluation budgets.
func DefaultLispEvalOptions() LispEvalOptions {
	return LispEvalOptions{MaxSteps: 100_000, MaxDepth: 128, MaxStringBytes: 1 << 20, MaxProposalBytes: 4 << 20}
}

// EvaluateLisp evaluates one parsed form in an explicit lexical environment.
// Memory is a caller-provided immutable snapshot read lazily; proposals are
// returned but never committed.
func EvaluateLisp(ctx context.Context, form LispValue, env *LispEnvironment, options LispEvalOptions) (LispEvaluation, error) {
	if ctx == nil {
		return LispEvaluation{}, fmt.Errorf("per: LispAI context is required")
	}
	if form == nil {
		return LispEvaluation{}, fmt.Errorf("per: LispAI form is nil")
	}
	if env == nil {
		env = NewLispEnvironment(nil)
	}
	defaults := DefaultLispEvalOptions()
	if options.MaxSteps <= 0 {
		options.MaxSteps = defaults.MaxSteps
	}
	if options.MaxDepth <= 0 {
		options.MaxDepth = defaults.MaxDepth
	}
	if options.MaxStringBytes <= 0 {
		options.MaxStringBytes = defaults.MaxStringBytes
	}
	if options.MaxProposalBytes <= 0 {
		options.MaxProposalBytes = defaults.MaxProposalBytes
	}
	memory := options.Memory
	state := &lispEvalState{ctx: ctx, env: env, memory: memory, maxSteps: options.MaxSteps, maxDepth: options.MaxDepth, maxStringBytes: options.MaxStringBytes, maxProposalBytes: options.MaxProposalBytes, decodedMemory: make(map[string]LispValue), overlay: make(map[string]lispMemoryEntry)}
	result, err := state.eval(form, 0)
	if err != nil {
		return LispEvaluation{}, err
	}
	return LispEvaluation{Value: result.value, Proposals: append([]LispProposal(nil), result.proposals...)}, nil
}

type lispEvalResult struct {
	value     LispValue
	proposals []LispProposal
}

type lispMemoryEntry struct {
	value   LispValue
	deleted bool
}

type lispEvalState struct {
	ctx              context.Context
	env              *LispEnvironment
	memory           map[string]string
	steps            int
	maxSteps         int
	maxDepth         int
	maxStringBytes   int
	maxProposalBytes int
	proposalBytes    int
	readBytes        int
	decodedMemory    map[string]LispValue
	overlay          map[string]lispMemoryEntry
}

func (s *lispEvalState) tick(depth int) error {
	if err := s.ctx.Err(); err != nil {
		return fmt.Errorf("per: LispAI evaluation canceled: %w", err)
	}
	s.steps++
	if s.steps > s.maxSteps {
		return fmt.Errorf("per: LispAI evaluation step budget exceeded (%d)", s.maxSteps)
	}
	if depth > s.maxDepth {
		return fmt.Errorf("per: LispAI evaluation depth exceeds %d", s.maxDepth)
	}
	return nil
}

func (s *lispEvalState) eval(form LispValue, depth int) (lispEvalResult, error) {
	if err := s.tick(depth); err != nil {
		return lispEvalResult{}, err
	}
	switch value := form.(type) {
	case LispString, LispInteger, LispNil:
		return lispEvalResult{value: value}, nil
	case LispSymbol:
		if bound, ok := s.env.Lookup(value.Name()); ok {
			return lispEvalResult{value: bound}, nil
		}
		if value.Name() == "si" || value.Name() == "no" || value.Name() == "incierto" || value.Name() == "true" || value.Name() == "false" {
			return lispEvalResult{value: value}, nil
		}
		return lispEvalResult{}, fmt.Errorf("per: unbound LispAI symbol %q", value.Name())
	case LispList:
		parts := value.Elements()
		if len(parts) == 0 {
			return lispEvalResult{value: LispNil{}}, nil
		}
		op, ok := parts[0].(LispSymbol)
		if !ok {
			return lispEvalResult{}, fmt.Errorf("per: LispAI operator must be a symbol")
		}
		return s.evalForm(op.Name(), parts[1:], depth)
	default:
		return lispEvalResult{}, fmt.Errorf("per: unsupported LispAI value %T", form)
	}
}

func (s *lispEvalState) evalForm(name string, args []LispValue, depth int) (lispEvalResult, error) {
	switch name {
	case "quote":
		if len(args) != 1 {
			return lispEvalResult{}, fmt.Errorf("per: quote requires exactly one form")
		}
		// Code-as-data: do not evaluate the quoted form or collect effects from it.
		if err := s.checkSymbolicDataBudget(args[0]); err != nil {
			return lispEvalResult{}, err
		}
		return lispEvalResult{value: args[0]}, nil
	case "list":
		return s.evalList(args, depth)
	case "cons":
		return s.evalCons(args, depth)
	case "car", "cdr":
		return s.evalCarCdr(name, args, depth)
	case "append":
		return s.evalAppend(args, depth)
	case "length":
		return s.evalLength(args, depth)
	case "subst":
		return s.evalSubst(args, depth)
	case "symbol?":
		return s.evalPredicate(args, depth, "symbol")
	case "atom?":
		return s.evalPredicate(args, depth, "atom")
	case "equal?":
		return s.evalEqual(args, depth)
	case "si":
		return s.evalIf(args, depth)
	case "secuencia", "progn":
		return s.evalSequence(args, depth)
	case "def":
		if len(args) != 2 {
			return lispEvalResult{}, fmt.Errorf("per: def requires a symbol and value")
		}
		symbol, ok := args[0].(LispSymbol)
		if !ok {
			return lispEvalResult{}, fmt.Errorf("per: def name must be a symbol")
		}
		value, err := s.eval(args[1], depth+1)
		if err != nil {
			return lispEvalResult{}, err
		}
		if err := s.env.Define(symbol.Name(), value.value); err != nil {
			return lispEvalResult{}, err
		}
		return value, nil
	case "set!":
		if len(args) != 2 {
			return lispEvalResult{}, fmt.Errorf("per: set! requires a symbol and value")
		}
		symbol, ok := args[0].(LispSymbol)
		if !ok {
			return lispEvalResult{}, fmt.Errorf("per: set! name must be a symbol")
		}
		value, err := s.eval(args[1], depth+1)
		if err != nil {
			return lispEvalResult{}, err
		}
		if err := s.env.Set(symbol.Name(), value.value); err != nil {
			return lispEvalResult{}, err
		}
		return value, nil
	case "recordar", "set-state":
		if len(args) != 2 {
			return lispEvalResult{}, fmt.Errorf("per: %s requires key and value", name)
		}
		key, err := s.literalKey(args[0])
		if err != nil {
			return lispEvalResult{}, err
		}
		value, err := s.eval(args[1], depth+1)
		if err != nil {
			return lispEvalResult{}, err
		}
		return s.proposeRemember(key, value.value, value.proposals)
	case "borrar":
		if len(args) != 1 {
			return lispEvalResult{}, fmt.Errorf("per: borrar requires a key")
		}
		key, err := s.literalKey(args[0])
		if err != nil {
			return lispEvalResult{}, err
		}
		return s.proposeDelete(key, nil)
	case "leer", "get-state":
		if len(args) != 1 {
			return lispEvalResult{}, fmt.Errorf("per: %s requires a key", name)
		}
		key, err := s.literalKey(args[0])
		if err != nil {
			return lispEvalResult{}, err
		}
		value, exists, err := s.readMemory(key)
		if err != nil {
			return lispEvalResult{}, err
		}
		if !exists {
			return lispEvalResult{value: LispNil{}}, nil
		}
		return lispEvalResult{value: value}, nil
	case "incf-state":
		return s.evalIncrementState(args, depth)
	case "toggle-state":
		return s.evalToggleState(args)
	case "when-state":
		return s.evalWhenState(args, depth)
	case "states":
		return s.evalStates(args, depth)
	case "igual":
		if len(args) != 2 {
			return lispEvalResult{}, fmt.Errorf("per: igual requires two values")
		}
		left, err := s.eval(args[0], depth+1)
		if err != nil {
			return lispEvalResult{}, err
		}
		right, err := s.eval(args[1], depth+1)
		if err != nil {
			return lispEvalResult{}, err
		}
		a, err := FormatLispValue(left.value)
		if err != nil {
			return lispEvalResult{}, err
		}
		b, err := FormatLispValue(right.value)
		if err != nil {
			return lispEvalResult{}, err
		}
		result := "no"
		if a == b {
			result = "si"
		}
		symbol, _ := NewLispSymbol(result)
		return lispEvalResult{value: symbol, proposals: append(left.proposals, right.proposals...)}, nil
	case "+":
		return s.evalAdd(args, depth)
	case "str":
		return s.evalString(args, depth)
	default:
		return lispEvalResult{}, fmt.Errorf("per: unknown LispAI form %q", name)
	}
}

func (s *lispEvalState) evalIf(args []LispValue, depth int) (lispEvalResult, error) {
	if len(args) != 2 && len(args) != 3 {
		return lispEvalResult{}, fmt.Errorf("per: si requires condition, action, and optional else")
	}
	condition, err := s.eval(args[0], depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	truth := false
	indeterminate := false
	switch value := condition.value.(type) {
	case LispSymbol:
		truth = value.Name() == "si"
		indeterminate = value.Name() == "incierto"
	case LispInteger:
		// Zyrion's canonical numeric domain is closed: 0=False, 1=True,
		// 2=Indeterminate. Never coerce arbitrary integers into truth values.
		switch value.Value() {
		case 0:
			truth = false
		case 1:
			truth = true
		case 2:
			indeterminate = true
		default:
			return lispEvalResult{}, fmt.Errorf("per: si numeric condition must be Zyrion 0, 1, or 2")
		}
	}
	if truth {
		branch, err := s.eval(args[1], depth+1)
		if err != nil {
			return lispEvalResult{}, err
		}
		branch.proposals = append(condition.proposals, branch.proposals...)
		return branch, nil
	}
	// Zyrion Indeterminate (2) is not False: do not execute either
	// branch when the condition lacks enough evidence.
	if indeterminate {
		return lispEvalResult{value: condition.value, proposals: condition.proposals}, nil
	}
	if len(args) == 3 {
		branch, err := s.eval(args[2], depth+1)
		if err != nil {
			return lispEvalResult{}, err
		}
		branch.proposals = append(condition.proposals, branch.proposals...)
		return branch, nil
	}
	return lispEvalResult{value: func() LispValue { v, _ := NewLispSymbol("no"); return v }(), proposals: condition.proposals}, nil
}

func (s *lispEvalState) evalSequence(args []LispValue, depth int) (lispEvalResult, error) {
	result := lispEvalResult{value: LispNil{}}
	for _, expression := range args {
		next, err := s.eval(expression, depth+1)
		if err != nil {
			return lispEvalResult{}, err
		}
		result.value = next.value
		result.proposals = append(result.proposals, next.proposals...)
	}
	return result, nil
}

func (s *lispEvalState) literalKey(value LispValue) (string, error) {
	switch key := value.(type) {
	case LispSymbol:
		return key.Name(), nil
	case LispString:
		return key.Value(), nil
	default:
		return "", fmt.Errorf("per: LispAI memory key must be a symbol or string")
	}
}

func (s *lispEvalState) proposeRemember(key string, value LispValue, prior []LispProposal) (lispEvalResult, error) {
	if key == "" || value == nil {
		return lispEvalResult{}, fmt.Errorf("per: invalid LispAI state proposal")
	}
	remaining := s.maxProposalBytes - s.proposalBytes - len(key) - 1
	encodedBound, err := lispCanonicalSizeBound(value, remaining)
	if err != nil || encodedBound > remaining {
		return lispEvalResult{}, fmt.Errorf("per: LispAI proposal byte budget exceeded (%d)", s.maxProposalBytes)
	}
	encoded, err := FormatLispValue(value)
	if err != nil {
		return lispEvalResult{}, err
	}
	proposalBytes := len(key) + 1 + len(encoded)
	if proposalBytes > s.maxProposalBytes-s.proposalBytes {
		return lispEvalResult{}, fmt.Errorf("per: LispAI proposal byte budget exceeded (%d)", s.maxProposalBytes)
	}
	s.proposalBytes += proposalBytes
	s.overlay[key] = lispMemoryEntry{value: value}
	proposals := append([]LispProposal(nil), prior...)
	proposals = append(proposals, LispProposal{Kind: LispProposalRemember, Key: key, Value: encoded})
	return lispEvalResult{value: value, proposals: proposals}, nil
}

func (s *lispEvalState) proposeDelete(key string, prior []LispProposal) (lispEvalResult, error) {
	if key == "" || len(key) > s.maxStringBytes {
		return lispEvalResult{}, fmt.Errorf("per: invalid LispAI state key")
	}
	if len(key) > s.maxProposalBytes-s.proposalBytes {
		return lispEvalResult{}, fmt.Errorf("per: LispAI proposal byte budget exceeded (%d)", s.maxProposalBytes)
	}
	s.proposalBytes += len(key)
	s.overlay[key] = lispMemoryEntry{deleted: true}
	proposals := append([]LispProposal(nil), prior...)
	proposals = append(proposals, LispProposal{Kind: LispProposalDelete, Key: key})
	return lispEvalResult{value: LispNil{}, proposals: proposals}, nil
}

// readMemory observes staged writes/deletes first, then the immutable entity snapshot.
func (s *lispEvalState) readMemory(key string) (LispValue, bool, error) {
	if staged, ok := s.overlay[key]; ok {
		if staged.deleted {
			return LispNil{}, false, nil
		}
		return staged.value, true, nil
	}
	encoded, exists := s.memory[key]
	if !exists {
		return LispNil{}, false, nil
	}
	if decoded, cached := s.decodedMemory[key]; cached {
		return decoded, true, nil
	}
	if len(encoded) > s.maxProposalBytes-s.readBytes {
		return nil, false, fmt.Errorf("per: LispAI memory read byte budget exceeded (%d)", s.maxProposalBytes)
	}
	parseOptions := DefaultLispParseOptions()
	parseOptions.MaxInputBytes = s.maxProposalBytes
	parseOptions.MaxTokenBytes = s.maxProposalBytes
	decoded, err := ParseLispValue(encoded, parseOptions)
	if err != nil {
		return nil, false, fmt.Errorf("per: decode committed LispAI memory value for %q: %w", key, err)
	}
	s.readBytes += len(encoded)
	s.decodedMemory[key] = decoded
	return decoded, true, nil
}

func (s *lispEvalState) evalIncrementState(args []LispValue, depth int) (lispEvalResult, error) {
	if len(args) != 1 && len(args) != 2 {
		return lispEvalResult{}, fmt.Errorf("per: incf-state requires a key and optional integer delta")
	}
	key, err := s.literalKey(args[0])
	if err != nil {
		return lispEvalResult{}, err
	}
	current, exists, err := s.readMemory(key)
	if err != nil {
		return lispEvalResult{}, err
	}
	var total int64
	if exists {
		number, ok := current.(LispInteger)
		if !ok {
			return lispEvalResult{}, fmt.Errorf("per: incf-state target %q is not an integer", key)
		}
		total = number.Value()
	}
	delta := int64(1)
	var prior []LispProposal
	if len(args) == 2 {
		value, evalErr := s.eval(args[1], depth+1)
		if evalErr != nil {
			return lispEvalResult{}, evalErr
		}
		number, ok := value.value.(LispInteger)
		if !ok {
			return lispEvalResult{}, fmt.Errorf("per: incf-state delta must be an integer")
		}
		delta = number.Value()
		prior = value.proposals
	}
	if (delta > 0 && total > int64(^uint64(0)>>1)-delta) ||
		(delta < 0 && total < -int64(^uint64(0)>>1)-1-delta) {
		return lispEvalResult{}, fmt.Errorf("per: incf-state integer overflow")
	}
	return s.proposeRemember(key, NewLispInteger(total+delta), prior)
}

func (s *lispEvalState) evalToggleState(args []LispValue) (lispEvalResult, error) {
	if len(args) != 1 {
		return lispEvalResult{}, fmt.Errorf("per: toggle-state requires one key")
	}
	key, err := s.literalKey(args[0])
	if err != nil {
		return lispEvalResult{}, err
	}
	current, exists, err := s.readMemory(key)
	if err != nil {
		return lispEvalResult{}, err
	}
	next := "true"
	if exists {
		switch value := current.(type) {
		case LispNil:
			// nil is the false/default state for an unset UI toggle.
		case LispSymbol:
			if value.Name() != "true" && value.Name() != "false" {
				return lispEvalResult{}, fmt.Errorf("per: toggle-state target %q is not boolean", key)
			}
			if value.Name() == "true" {
				next = "false"
			}
		default:
			return lispEvalResult{}, fmt.Errorf("per: toggle-state target %q is not boolean", key)
		}
	}
	value, _ := NewLispSymbol(next)
	return s.proposeRemember(key, value, nil)
}

func (s *lispEvalState) evalWhenState(args []LispValue, depth int) (lispEvalResult, error) {
	if len(args) != 3 {
		return lispEvalResult{}, fmt.Errorf("per: when-state requires key, expected value, and action")
	}
	key, err := s.literalKey(args[0])
	if err != nil {
		return lispEvalResult{}, err
	}
	expected, err := s.eval(args[1], depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	current, exists, err := s.readMemory(key)
	if err != nil {
		return lispEvalResult{}, err
	}
	if !exists {
		return lispEvalResult{value: LispNil{}, proposals: expected.proposals}, nil
	}
	currentText, err := FormatLispValue(current)
	if err != nil {
		return lispEvalResult{}, err
	}
	expectedText, err := FormatLispValue(expected.value)
	if err != nil {
		return lispEvalResult{}, err
	}
	if currentText != expectedText {
		return lispEvalResult{value: LispNil{}, proposals: expected.proposals}, nil
	}
	action, err := s.eval(args[2], depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	proposals := append([]LispProposal(nil), expected.proposals...)
	proposals = append(proposals, action.proposals...)
	return lispEvalResult{value: action.value, proposals: proposals}, nil
}

func (s *lispEvalState) evalStates(args []LispValue, depth int) (lispEvalResult, error) {
	if len(args) != 0 {
		return lispEvalResult{}, fmt.Errorf("per: states takes no arguments")
	}
	keys := make(map[string]struct{}, len(s.memory)+len(s.overlay))
	for key := range s.memory {
		keys[key] = struct{}{}
	}
	for key := range s.overlay {
		keys[key] = struct{}{}
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	if len(ordered) > s.maxSteps-s.steps {
		return lispEvalResult{}, fmt.Errorf("per: states exceeds remaining evaluation step budget")
	}
	items := make([]LispValue, 0, len(ordered))
	for _, key := range ordered {
		if err := s.tick(depth + 1); err != nil {
			return lispEvalResult{}, err
		}
		value, exists, err := s.readMemory(key)
		if err != nil {
			return lispEvalResult{}, err
		}
		if !exists {
			continue
		}
		entry, err := NewLispList(NewLispString(key), value)
		if err != nil {
			return lispEvalResult{}, err
		}
		items = append(items, entry)
	}
	result, err := NewLispList(items...)
	if err != nil {
		return lispEvalResult{}, err
	}
	if err := s.checkSymbolicDataBudget(result); err != nil {
		return lispEvalResult{}, err
	}
	return lispEvalResult{value: result}, nil
}

func (s *lispEvalState) evalAdd(args []LispValue, depth int) (lispEvalResult, error) {
	var total int64
	var proposals []LispProposal
	for _, arg := range args {
		value, err := s.eval(arg, depth+1)
		if err != nil {
			return lispEvalResult{}, err
		}
		number, ok := value.value.(LispInteger)
		if !ok {
			return lispEvalResult{}, fmt.Errorf("per: + accepts integer values only")
		}
		if (number.Value() > 0 && total > int64(^uint64(0)>>1)-number.Value()) ||
			(number.Value() < 0 && total < -int64(^uint64(0)>>1)-1-number.Value()) {
			return lispEvalResult{}, fmt.Errorf("per: LispAI integer addition overflow")
		}
		total += number.Value()
		proposals = append(proposals, value.proposals...)
	}
	return lispEvalResult{value: NewLispInteger(total), proposals: proposals}, nil
}

func (s *lispEvalState) evalString(args []LispValue, depth int) (lispEvalResult, error) {
	var builder strings.Builder
	var proposals []LispProposal
	for _, arg := range args {
		value, err := s.eval(arg, depth+1)
		if err != nil {
			return lispEvalResult{}, err
		}
		var piece string
		switch v := value.value.(type) {
		case LispString:
			piece = v.Value()
		case LispSymbol:
			piece = v.Name()
		case LispInteger:
			piece = strconv.FormatInt(v.Value(), 10)
		case LispNil:
			piece = "nil"
		default:
			return lispEvalResult{}, fmt.Errorf("per: str cannot format %T", value.value)
		}
		// Check the byte budget before Builder grows its backing allocation.
		if len(piece) > s.maxStringBytes-builder.Len() {
			return lispEvalResult{}, fmt.Errorf("per: LispAI string byte budget exceeded (%d)", s.maxStringBytes)
		}
		builder.WriteString(piece)
		proposals = append(proposals, value.proposals...)
	}
	return lispEvalResult{value: NewLispString(builder.String()), proposals: proposals}, nil
}

// lispCanonicalSizeBound returns a conservative upper bound without building
// the canonical string. It stops as soon as the remaining budget is exceeded.
func lispCanonicalSizeBound(value LispValue, limit int) (int, error) {
	if limit < 0 {
		return 0, fmt.Errorf("proposal size limit exceeded")
	}
	add := func(total, part int) (int, error) {
		if part < 0 || part > limit-total {
			return 0, fmt.Errorf("proposal size limit exceeded")
		}
		return total + part, nil
	}
	switch v := value.(type) {
	case LispSymbol:
		return add(0, len(v.Name()))
	case LispString:
		// strconv.Quote uses short escapes for common controls, four-byte
		// hexadecimal escapes for other ASCII controls/invalid UTF-8 bytes,
		// and six-/ten-byte Unicode escapes for non-printable runes.
		// Compute the bound before formatting so the proposal budget also
		// bounds peak serialization allocation.
		total := 2 // surrounding quotes
		for value := v.Value(); len(value) > 0; {
			r, width := utf8.DecodeRuneInString(value)
			part := 0
			switch r {
			case '\a', '\b', '\f', '\n', '\r', '\t', '\v', '\\', '"':
				part = 2
			default:
				switch {
				case r == utf8.RuneError && width == 1:
					part = 4 // invalid byte: \\xNN
				case r < 0x20 || r == 0x7f:
					part = 4 // control byte: \\xNN
				case strconv.IsPrint(r):
					part = width
				case r <= 0xffff:
					part = 6 // \\uNNNN
				default:
					part = 10 // \\UNNNNNNNN
				}
			}
			if part > limit-total {
				return 0, fmt.Errorf("proposal size limit exceeded")
			}
			total += part
			value = value[width:]
		}
		return total, nil
	case LispInteger:
		return add(0, len(strconv.FormatInt(v.Value(), 10)))
	case LispNil:
		return add(0, 3)
	case LispList:
		total := 2
		for i, element := range v.Elements() {
			if i > 0 {
				var err error
				total, err = add(total, 1)
				if err != nil {
					return 0, err
				}
			}
			size, err := lispCanonicalSizeBound(element, limit-total)
			if err != nil {
				return 0, err
			}
			total, err = add(total, size)
			if err != nil {
				return 0, err
			}
		}
		return total, nil
	default:
		return 0, fmt.Errorf("unsupported LispAI value %T", value)
	}
}

// LispStateKeys returns stable keys for state inspection adapters.
func LispStateKeys(snapshot Snapshot) []string {
	keys := snapshot.SortedKeys()
	sort.Strings(keys)
	return keys
}

// evalList evaluates arguments left-to-right and returns their values as data.
func (s *lispEvalState) evalList(args []LispValue, depth int) (lispEvalResult, error) {
	values := make([]LispValue, 0, len(args))
	var proposals []LispProposal
	for _, arg := range args {
		value, err := s.eval(arg, depth+1)
		if err != nil {
			return lispEvalResult{}, err
		}
		values = append(values, value.value)
		proposals = append(proposals, value.proposals...)
	}
	list, err := NewLispList(values...)
	if err != nil {
		return lispEvalResult{}, err
	}
	if err := s.checkSymbolicDataBudget(list); err != nil {
		return lispEvalResult{}, err
	}
	return lispEvalResult{value: list, proposals: proposals}, nil
}

// evalCons prepends one evaluated value to a proper list or nil.
func (s *lispEvalState) evalCons(args []LispValue, depth int) (lispEvalResult, error) {
	if len(args) != 2 {
		return lispEvalResult{}, fmt.Errorf("per: cons requires a value and a list")
	}
	head, err := s.eval(args[0], depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	tail, err := s.eval(args[1], depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	var elements []LispValue
	switch value := tail.value.(type) {
	case LispList:
		elements = value.Elements()
	case LispNil:
	default:
		return lispEvalResult{}, fmt.Errorf("per: cons tail must be a list or nil")
	}
	elements = append([]LispValue{head.value}, elements...)
	list, err := NewLispList(elements...)
	if err != nil {
		return lispEvalResult{}, err
	}
	if err := s.checkSymbolicDataBudget(list); err != nil {
		return lispEvalResult{}, err
	}
	return lispEvalResult{value: list, proposals: append(head.proposals, tail.proposals...)}, nil
}

// evalCarCdr extracts the first element or tail of a proper list.
func (s *lispEvalState) evalCarCdr(name string, args []LispValue, depth int) (lispEvalResult, error) {
	if len(args) != 1 {
		return lispEvalResult{}, fmt.Errorf("per: %s requires one list", name)
	}
	value, err := s.eval(args[0], depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	list, ok := value.value.(LispList)
	if !ok {
		if _, nilValue := value.value.(LispNil); nilValue {
			return lispEvalResult{value: LispNil{}, proposals: value.proposals}, nil
		}
		return lispEvalResult{}, fmt.Errorf("per: %s requires a list or nil", name)
	}
	elements := list.Elements()
	if len(elements) == 0 {
		return lispEvalResult{value: LispNil{}, proposals: value.proposals}, nil
	}
	if name == "car" {
		return lispEvalResult{value: elements[0], proposals: value.proposals}, nil
	}
	tail, err := NewLispList(elements[1:]...)
	if err != nil {
		return lispEvalResult{}, err
	}
	if len(elements) == 1 {
		return lispEvalResult{value: LispNil{}, proposals: value.proposals}, nil
	}
	return lispEvalResult{value: tail, proposals: value.proposals}, nil
}

// evalAppend concatenates proper lists. Nil contributes no elements.
func (s *lispEvalState) evalAppend(args []LispValue, depth int) (lispEvalResult, error) {
	var elements []LispValue
	var proposals []LispProposal
	for _, arg := range args {
		value, err := s.eval(arg, depth+1)
		if err != nil {
			return lispEvalResult{}, err
		}
		switch list := value.value.(type) {
		case LispList:
			elements = append(elements, list.Elements()...)
		case LispNil:
		default:
			return lispEvalResult{}, fmt.Errorf("per: append accepts lists or nil")
		}
		proposals = append(proposals, value.proposals...)
	}
	list, err := NewLispList(elements...)
	if err != nil {
		return lispEvalResult{}, err
	}
	if err := s.checkSymbolicDataBudget(list); err != nil {
		return lispEvalResult{}, err
	}
	return lispEvalResult{value: list, proposals: proposals}, nil
}

func (s *lispEvalState) evalLength(args []LispValue, depth int) (lispEvalResult, error) {
	if len(args) != 1 {
		return lispEvalResult{}, fmt.Errorf("per: length requires one list")
	}
	value, err := s.eval(args[0], depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	switch list := value.value.(type) {
	case LispList:
		return lispEvalResult{value: NewLispInteger(int64(len(list.elements))), proposals: value.proposals}, nil
	case LispNil:
		return lispEvalResult{value: NewLispInteger(0), proposals: value.proposals}, nil
	default:
		return lispEvalResult{}, fmt.Errorf("per: length requires a list or nil")
	}
}

func (s *lispEvalState) evalPredicate(args []LispValue, depth int, predicate string) (lispEvalResult, error) {
	if len(args) != 1 {
		return lispEvalResult{}, fmt.Errorf("per: %s? requires one value", predicate)
	}
	value, err := s.eval(args[0], depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	matched := false
	switch predicate {
	case "symbol":
		_, matched = value.value.(LispSymbol)
	case "atom":
		_, matched = value.value.(LispList)
		matched = !matched
	}
	result := "no"
	if matched {
		result = "si"
	}
	symbol, _ := NewLispSymbol(result)
	return lispEvalResult{value: symbol, proposals: value.proposals}, nil
}

func (s *lispEvalState) evalEqual(args []LispValue, depth int) (lispEvalResult, error) {
	if len(args) != 2 {
		return lispEvalResult{}, fmt.Errorf("per: equal? requires two values")
	}
	left, err := s.eval(args[0], depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	right, err := s.eval(args[1], depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	equal, err := s.valuesEqual(left.value, right.value, depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	result := "no"
	if equal {
		result = "si"
	}
	symbol, _ := NewLispSymbol(result)
	return lispEvalResult{value: symbol, proposals: append(left.proposals, right.proposals...)}, nil
}

// evalSubst recursively replaces every structurally equal occurrence of old
// with new. Traversal consumes the same depth/step budgets as normal evaluation.
func (s *lispEvalState) evalSubst(args []LispValue, depth int) (lispEvalResult, error) {
	if len(args) != 3 {
		return lispEvalResult{}, fmt.Errorf("per: subst requires replacement, target, and form")
	}
	replacement, err := s.eval(args[0], depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	target, err := s.eval(args[1], depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	form, err := s.eval(args[2], depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	value, err := s.substitute(form.value, target.value, replacement.value, depth+1)
	if err != nil {
		return lispEvalResult{}, err
	}
	proposals := append(replacement.proposals, target.proposals...)
	proposals = append(proposals, form.proposals...)
	if err := s.checkSymbolicDataBudget(value); err != nil {
		return lispEvalResult{}, err
	}
	return lispEvalResult{value: value, proposals: proposals}, nil
}

func (s *lispEvalState) substitute(form, target, replacement LispValue, depth int) (LispValue, error) {
	if err := s.tick(depth); err != nil {
		return nil, err
	}
	equal, err := s.valuesEqual(form, target, depth+1)
	if err != nil {
		return nil, err
	}
	if equal {
		return replacement, nil
	}
	list, ok := form.(LispList)
	if !ok {
		return form, nil
	}
	original := list.Elements()
	updated := make([]LispValue, len(original))
	for index, element := range original {
		updated[index], err = s.substitute(element, target, replacement, depth+1)
		if err != nil {
			return nil, err
		}
	}
	return NewLispList(updated...)
}

// valuesEqual compares symbolic values structurally without allocating canonical
// strings. Every visited node consumes the evaluator's bounded step/depth budget.
func (s *lispEvalState) valuesEqual(left, right LispValue, depth int) (bool, error) {
	if err := s.tick(depth); err != nil {
		return false, err
	}
	switch a := left.(type) {
	case LispSymbol:
		b, ok := right.(LispSymbol)
		return ok && a.Name() == b.Name(), nil
	case LispString:
		b, ok := right.(LispString)
		return ok && a.Value() == b.Value(), nil
	case LispInteger:
		b, ok := right.(LispInteger)
		return ok && a.Value() == b.Value(), nil
	case LispNil:
		_, ok := right.(LispNil)
		return ok, nil
	case LispList:
		b, ok := right.(LispList)
		if !ok || len(a.elements) != len(b.elements) {
			return false, nil
		}
		for index := range a.elements {
			equal, err := s.valuesEqual(a.elements[index], b.elements[index], depth+1)
			if err != nil || !equal {
				return equal, err
			}
		}
		return true, nil
	default:
		return false, fmt.Errorf("per: unsupported LispAI value %T in structural comparison", left)
	}
}

// checkSymbolicDataBudget bounds canonical output size for generated data forms.
// This prevents repeated references in append/subst from producing unbounded
// serialization output even when the in-memory structure itself is shared.
func (s *lispEvalState) checkSymbolicDataBudget(value LispValue) error {
	type node struct {
		value LispValue
		depth int
	}
	stack := []node{{value: value}}
	total := 0
	add := func(size int) bool {
		if size < 0 || size > s.maxStringBytes-total {
			return false
		}
		total += size
		return true
	}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if err := s.tick(current.depth); err != nil {
			return err
		}
		switch item := current.value.(type) {
		case LispList:
			elements := item.Elements()
			overhead := 2
			if len(elements) > 1 {
				overhead += len(elements) - 1
			}
			if !add(overhead) {
				return fmt.Errorf("per: LispAI symbolic data byte budget exceeded (%d)", s.maxStringBytes)
			}
			for index := len(elements) - 1; index >= 0; index-- {
				stack = append(stack, node{value: elements[index], depth: current.depth + 1})
			}
		case LispSymbol, LispString, LispInteger, LispNil:
			size, err := lispCanonicalSizeBound(item, s.maxStringBytes-total)
			if err != nil || !add(size) {
				return fmt.Errorf("per: LispAI symbolic data byte budget exceeded (%d)", s.maxStringBytes)
			}
		default:
			return fmt.Errorf("per: unsupported LispAI symbolic value %T", current.value)
		}
	}
	return nil
}
