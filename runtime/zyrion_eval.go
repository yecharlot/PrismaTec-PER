// ES: Evaluación de evidencia, reglas y coordinación Mind para Zyrion.
// EN: Zyrion evidence evaluation, rules, and Mind decision coordination.
package per

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ZyrionEvaluate preserves ATS-001 input semantics: unknown or absent evidence is 2.
func ZyrionEvaluate(input any) ZyrionValue {
	switch value := input.(type) {
	case bool:
		if value {
			return ZyrionTrue
		}
		return ZyrionFalse
	case nil:
		return ZyrionIndeterminate
	case string:
		switch value {
		case "true", "TRUE", "V", "yes", "si":
			return ZyrionTrue
		case "false", "FALSE", "F", "no":
			return ZyrionFalse
		default:
			return ZyrionIndeterminate
		}
	default:
		return ZyrionIndeterminate
	}
}

// ZyrionCondition is a typed comparison against one committed entity-memory path.
type ZyrionCondition struct {
	Path     string
	Operator string
	Expected any
}

// Evaluate applies one of the original ARL comparators to an immutable snapshot.
func (c ZyrionCondition) Evaluate(snapshot Snapshot) (ZyrionValue, error) {
	if strings.TrimSpace(c.Path) == "" {
		return ZyrionIndeterminate, fmt.Errorf("per: Zyrion condition path is empty")
	}
	switch c.Operator {
	case "exists", "missing":
		_, exists := snapshot.Value(c.Path)
		if c.Operator == "exists" && exists || c.Operator == "missing" && !exists {
			return ZyrionTrue, nil
		}
		return ZyrionFalse, nil
	case "eq", "ne", "gt", "gte", "lt", "lte":
		// Supported below.
	default:
		return ZyrionIndeterminate, fmt.Errorf("per: unsupported Zyrion comparator %q", c.Operator)
	}
	actual, exists := snapshot.Value(c.Path)
	if !exists {
		return ZyrionIndeterminate, nil
	}
	comparison, known := compareZyrionValues(actual, c.Expected)
	if !known {
		return ZyrionIndeterminate, nil
	}
	matched := false
	switch c.Operator {
	case "eq":
		matched = comparison == 0
	case "ne":
		matched = comparison != 0
	case "gt":
		matched = comparison > 0
	case "gte":
		matched = comparison >= 0
	case "lt":
		matched = comparison < 0
	case "lte":
		matched = comparison <= 0
	}
	if matched {
		return ZyrionTrue, nil
	}
	return ZyrionFalse, nil
}

func compareZyrionValues(actual string, expected any) (int, bool) {
	switch value := expected.(type) {
	case string:
		return strings.Compare(actual, value), true
	case bool:
		parsed, err := strconv.ParseBool(actual)
		if err != nil {
			return 0, false
		}
		if parsed == value {
			return 0, true
		}
		if !parsed {
			return -1, true
		}
		return 1, true
	case int:
		return compareZyrionInt(actual, int64(value))
	case int64:
		return compareZyrionInt(actual, value)
	case float64:
		parsed, err := strconv.ParseFloat(actual, 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || math.IsNaN(value) || math.IsInf(value, 0) {
			return 0, false
		}
		if parsed < value {
			return -1, true
		}
		if parsed > value {
			return 1, true
		}
		return 0, true
	default:
		return 0, false
	}
}

func compareZyrionInt(actual string, expected int64) (int, bool) {
	parsed, err := strconv.ParseInt(actual, 10, 64)
	if err != nil {
		return 0, false
	}
	if parsed < expected {
		return -1, true
	}
	if parsed > expected {
		return 1, true
	}
	return 0, true
}

// ZyrionRule preserves the original all-conditions-AND rule semantics.
type ZyrionRule struct {
	ID                  string
	Conditions          []ZyrionCondition
	ThenValue           string
	ThenOnIndeterminate *string
}

// ZyrionRuleProposal is a suggested state value, not a committed mutation.
type ZyrionRuleProposal struct {
	RuleID string
	Path   string
	Value  string
}

// ZyrionRuleResult includes the ternary conclusion and optional typed proposal.
type ZyrionRuleResult struct {
	Value      ZyrionValue
	Proposal   *ZyrionRuleProposal
	Resolution ZyrionResolutionResult
}

// EvaluateZyrionRule evaluates all conditions and never mutates the snapshot/entity.
func EvaluateZyrionRule(rule ZyrionRule, targetPath string, snapshot Snapshot) (ZyrionRuleResult, error) {
	if strings.TrimSpace(rule.ID) == "" || strings.TrimSpace(targetPath) == "" {
		return ZyrionRuleResult{}, fmt.Errorf("per: Zyrion rule ID and target path are required")
	}
	if len(rule.Conditions) == 0 {
		return ZyrionRuleResult{}, fmt.Errorf("per: Zyrion rule requires at least one condition")
	}
	result := ZyrionTrue
	for _, condition := range rule.Conditions {
		value, err := condition.Evaluate(snapshot)
		if err != nil {
			return ZyrionRuleResult{}, err
		}
		result, err = ZyrionAnd(result, value)
		if err != nil {
			return ZyrionRuleResult{}, err
		}
	}
	out := ZyrionRuleResult{Value: result}
	switch result {
	case ZyrionTrue:
		out.Proposal = &ZyrionRuleProposal{RuleID: rule.ID, Path: targetPath, Value: rule.ThenValue}
	case ZyrionIndeterminate:
		if rule.ThenOnIndeterminate != nil {
			out.Proposal = &ZyrionRuleProposal{RuleID: rule.ID, Path: targetPath, Value: *rule.ThenOnIndeterminate}
		}
	}
	return out, nil
}

// ZyrionIndeterminatePolicy selects Mind's explicit uncertainty strategy.
type ZyrionIndeterminatePolicy uint8

const (
	ZyrionStopOnIndeterminate ZyrionIndeterminatePolicy = iota
	ZyrionEscalateIndeterminate
)

// ZyrionMindAction is a recommendation; it does not grant a capability.
type ZyrionMindAction uint8

const (
	ZyrionMindStop ZyrionMindAction = iota
	ZyrionMindEvaluate
	ZyrionMindExecuteGene
)

// ZyrionMindDecide preserves AlsetOS Mind's stop/evaluate/Gene decision boundary.
func ZyrionMindDecide(value ZyrionValue, geneCapability bool, policy ZyrionIndeterminatePolicy) ZyrionMindAction {
	switch value {
	case ZyrionTrue:
		if geneCapability {
			return ZyrionMindExecuteGene
		}
	case ZyrionIndeterminate:
		if policy == ZyrionEscalateIndeterminate {
			return ZyrionMindEvaluate
		}
	}
	return ZyrionMindStop
}

// ZyrionEvaluateIndeterminate reads the original "evaluacion" memory convention.
// Only an explicit "si" plus an independently supplied Gene capability recommends execution.
func ZyrionEvaluateIndeterminate(memory map[string]string, geneCapability bool) ZyrionMindAction {
	switch memory["evaluacion"] {
	case "si":
		if geneCapability {
			return ZyrionMindExecuteGene
		}
	case "no":
		return ZyrionMindStop
	}
	return ZyrionMindStop
}

// ZyrionResolutionRequest carries the same evaluator contract to the next explicit level.
type ZyrionResolutionRequest struct {
	Level      int
	Previous   ZyrionValue
	Evidence   []string
	Scope      string
	RuleID     string
	TargetPath string
}

// ZyrionResolutionStep is an auditable result returned by one resolution level.
type ZyrionResolutionStep struct {
	Level    int
	Value    ZyrionValue
	Evidence string
}

// ZyrionResolutionResult preserves the terminal ternary value and consulted levels.
type ZyrionResolutionResult struct {
	Value ZyrionValue
	Steps []ZyrionResolutionStep
}

// ZyrionLevelEvaluator evaluates one level using its supplied context/evidence.
type ZyrionLevelEvaluator func(context.Context, ZyrionResolutionRequest) (ZyrionValue, string, error)

// ResolveZyrionFractal escalates only Indeterminate, with explicit depth/step budgets.
// Exhaustion remains Indeterminate; no authority or entity state is changed.
func ResolveZyrionFractal(ctx context.Context, initial ZyrionValue, maxDepth, maxSteps int, evidence []string, evaluate ZyrionLevelEvaluator) (ZyrionResolutionResult, error) {
	if ctx == nil || !initial.Valid() || evaluate == nil {
		return ZyrionResolutionResult{}, fmt.Errorf("per: invalid Zyrion resolution request")
	}
	if maxDepth < 0 || maxSteps < 0 {
		return ZyrionResolutionResult{}, fmt.Errorf("per: negative Zyrion resolution budget")
	}
	result := ZyrionResolutionResult{Value: initial}
	if initial != ZyrionIndeterminate {
		return result, nil
	}
	contextEvidence := append([]string(nil), evidence...)
	for level := 1; level <= maxDepth && len(result.Steps) < maxSteps; level++ {
		if err := ctx.Err(); err != nil {
			return result, fmt.Errorf("per: Zyrion resolution canceled: %w", err)
		}
		value, note, err := evaluate(ctx, ZyrionResolutionRequest{
			Level: level, Previous: result.Value, Evidence: append([]string(nil), contextEvidence...),
		})
		if err != nil {
			return result, fmt.Errorf("per: Zyrion level %d: %w", level, err)
		}
		if !value.Valid() {
			return result, fmt.Errorf("per: Zyrion level %d returned invalid value %d", level, value)
		}
		result.Steps = append(result.Steps, ZyrionResolutionStep{Level: level, Value: value, Evidence: note})
		if note != "" {
			contextEvidence = append(contextEvidence, note)
		}
		result.Value = value
		if value != ZyrionIndeterminate {
			break
		}
	}
	return result, nil
}
