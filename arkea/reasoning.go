// Package arkea defines PER-native contracts for recursive abstract reasoning.
package arkea

import (
	"context"
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// Statement is a small semantic relation. Terms are opaque identifiers or values;
// ARKEA does not infer meaning from natural-language strings.
type Statement struct {
	Subject   string `json:"subject"`
	Predicate string `json:"predicate"`
	Object    string `json:"object"`
}

// ReasoningFact is a scoped assertion. False facts are retained as counterevidence
// but are not used as positive premises by this first inference engine.
type ReasoningFact struct {
	Statement    Statement       `json:"statement"`
	Value        per.ZyrionValue `json:"value"`
	EvidenceCIDs []string        `json:"evidence_cids,omitempty"`
}

// Pattern is a statement template. Terms beginning with "$" are variables.
type Pattern struct {
	Subject   string `json:"subject"`
	Predicate string `json:"predicate"`
	Object    string `json:"object"`
}

// InferenceRule is a declarative Horn-style syllogism. Its conclusion variables
// must be bound by at least one premise.
type InferenceRule struct {
	ID         string    `json:"id"`
	Premises   []Pattern `json:"premises"`
	Conclusion Pattern   `json:"conclusion"`
}

// ReasoningOptions bound recursive closure. Exhausting any budget is explicit.
type ReasoningOptions struct {
	MaxRounds      int `json:"max_rounds"`
	MaxDerivations int `json:"max_derivations"`
	MaxEvaluations int `json:"max_evaluations"`
}

// Derivation records the rule, exact premises, conclusion, ternary value,
// source evidence, and PER identity/version against which it was reasoned.
type Derivation struct {
	RuleID          string          `json:"rule_id"`
	RootCID         per.RootCID     `json:"root_cid"`
	ObservedVersion uint64          `json:"observed_version"`
	Premises        []ReasoningFact `json:"premises"`
	Conclusion      ReasoningFact   `json:"conclusion"`
}

// ReasoningRequest is evaluated against one immutable PER snapshot boundary.
type ReasoningRequest struct {
	RootCID         per.RootCID      `json:"root_cid"`
	ObservedVersion uint64           `json:"observed_version"`
	Facts           []ReasoningFact  `json:"facts"`
	Rules           []InferenceRule  `json:"rules"`
	Options         ReasoningOptions `json:"options"`
}

// ReasoningResult is a pure result; it never mutates or authorizes a PER entity.
type ReasoningResult struct {
	RootCID         per.RootCID     `json:"root_cid"`
	ObservedVersion uint64          `json:"observed_version"`
	Facts           []ReasoningFact `json:"facts"`
	Contradictions  []Statement     `json:"contradictions,omitempty"`
	Derivations     []Derivation    `json:"derivations"`
	Rounds          int             `json:"rounds"`
	Evaluations     int             `json:"evaluations"`
	Truncated       bool            `json:"truncated"`
}

// ReasonForAbstraction verifies that an abstraction still names the current
// PER entity version before evaluating its scoped facts and rules. The result
// remains a proposal and does not mutate the entity.
func ReasonForAbstraction(
	ctx context.Context,
	entity *per.Entity,
	abstraction Abstraction,
	facts []ReasoningFact,
	rules []InferenceRule,
	options ReasoningOptions,
) (ReasoningResult, error) {
	if entity == nil {
		return ReasoningResult{}, fmt.Errorf("arkea: PER entity is required")
	}
	if err := abstraction.ValidateBinding(entity); err != nil {
		return ReasoningResult{}, err
	}
	return Reason(ctx, ReasoningRequest{
		RootCID: abstraction.RootCID, ObservedVersion: abstraction.EntityVersion,
		Facts: facts, Rules: rules, Options: options,
	})
}

// Reason recursively applies declarative relational syllogisms until a fixed
// point or an explicit resource bound. Only True/Indeterminate premises support
// a conclusion; Zyrion AND propagates uncertainty without coercion.
func Reason(ctx context.Context, request ReasoningRequest) (ReasoningResult, error) {
	if ctx == nil || request.RootCID == "" || request.Options.MaxRounds < 1 ||
		request.Options.MaxRounds > 64 || request.Options.MaxDerivations < 1 ||
		request.Options.MaxDerivations > 10000 || request.Options.MaxEvaluations < 1 ||
		request.Options.MaxEvaluations > 100000 {
		return ReasoningResult{}, fmt.Errorf("arkea: invalid reasoning request or resource budget")
	}
	result := ReasoningResult{RootCID: request.RootCID, ObservedVersion: request.ObservedVersion}
	facts := make(map[string]ReasoningFact)
	for index, fact := range request.Facts {
		if err := validateFact(fact); err != nil {
			return ReasoningResult{}, fmt.Errorf("arkea: fact %d: %w", index, err)
		}
		mergeFact(facts, fact)
	}
	rules := append([]InferenceRule(nil), request.Rules...)
	sort.Slice(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })
	seenRules := make(map[string]struct{}, len(rules))
	for _, rule := range rules {
		if err := validateInferenceRule(rule); err != nil {
			return ReasoningResult{}, err
		}
		if _, exists := seenRules[rule.ID]; exists {
			return ReasoningResult{}, fmt.Errorf("arkea: duplicate inference rule %q", rule.ID)
		}
		seenRules[rule.ID] = struct{}{}
	}

	derivationKeys := make(map[string]struct{})
	for round := 0; round < request.Options.MaxRounds; round++ {
		if err := ctx.Err(); err != nil {
			return ReasoningResult{}, fmt.Errorf("arkea: reasoning canceled: %w", err)
		}
		result.Rounds++
		changed := false
		factList, contradictions := reasoningSupportFacts(facts)
		result.Contradictions = contradictions
		for _, rule := range rules {
			var matched []ReasoningFact
			bindings := make(map[string]string)
			var join func(int, per.ZyrionValue, map[string]string) error
			join = func(position int, value per.ZyrionValue, current map[string]string) error {
				if err := ctx.Err(); err != nil {
					return err
				}
				if position == len(rule.Premises) {
					conclusion, err := instantiate(rule.Conclusion, current)
					if err != nil {
						return err
					}
					premiseKeys := make([]string, len(matched))
					evidence := make([]string, 0)
					for i, premise := range matched {
						premiseKeys[i] = factKey(premise)
						evidence = append(evidence, premise.EvidenceCIDs...)
					}
					key := rule.ID + "|" + statementKey(conclusion) + "|" + value.String() + "|" + strings.Join(premiseKeys, "|")
					if _, exists := derivationKeys[key]; exists {
						return nil
					}
					if len(result.Derivations) >= request.Options.MaxDerivations {
						result.Truncated = true
						return errReasoningBudget
					}
					derivationKeys[key] = struct{}{}
					derived := ReasoningFact{Statement: conclusion, Value: value, EvidenceCIDs: uniqueSorted(evidence)}
					derivation := Derivation{
						RuleID: rule.ID, RootCID: request.RootCID, ObservedVersion: request.ObservedVersion,
						Premises: cloneFacts(matched), Conclusion: cloneFact(derived),
					}
					result.Derivations = append(result.Derivations, derivation)
					if mergeFact(facts, derived) {
						changed = true
					}
					return nil
				}
				pattern := rule.Premises[position]
				for _, fact := range factList {
					if fact.Value == per.ZyrionFalse {
						continue
					}
					result.Evaluations++
					if result.Evaluations > request.Options.MaxEvaluations {
						result.Truncated = true
						return errReasoningBudget
					}
					next := cloneBindings(current)
					if !unify(pattern, fact.Statement, next) {
						continue
					}
					nextValue, err := per.ZyrionAnd(value, fact.Value)
					if err != nil {
						return err
					}
					matched = append(matched, fact)
					err = join(position+1, nextValue, next)
					matched = matched[:len(matched)-1]
					if err != nil {
						return err
					}
				}
				return nil
			}
			if err := join(0, per.ZyrionTrue, bindings); err != nil {
				if err == errReasoningBudget {
					break
				}
				return ReasoningResult{}, err
			}
			if result.Truncated {
				break
			}
		}
		if result.Truncated || !changed {
			break
		}
		if round == request.Options.MaxRounds-1 {
			result.Truncated = true
		}
	}
	result.Facts = sortedFacts(facts)
	sort.Slice(result.Derivations, func(i, j int) bool {
		left, right := result.Derivations[i], result.Derivations[j]
		if left.RuleID != right.RuleID {
			return left.RuleID < right.RuleID
		}
		if statementKey(left.Conclusion.Statement) != statementKey(right.Conclusion.Statement) {
			return statementKey(left.Conclusion.Statement) < statementKey(right.Conclusion.Statement)
		}
		return factKey(left.Conclusion) < factKey(right.Conclusion)
	})
	return result, nil
}

var errReasoningBudget = fmt.Errorf("arkea: reasoning resource budget exhausted")

func reasoningSupportFacts(facts map[string]ReasoningFact) ([]ReasoningFact, []Statement) {
	type group struct {
		statement        Statement
		hasTrue          bool
		hasFalse         bool
		hasIndeterminate bool
		evidence         []string
	}
	groups := make(map[string]*group, len(facts))
	for _, fact := range facts {
		key := statementKey(fact.Statement)
		item := groups[key]
		if item == nil {
			item = &group{statement: fact.Statement}
			groups[key] = item
		}
		switch fact.Value {
		case per.ZyrionTrue:
			item.hasTrue = true
		case per.ZyrionFalse:
			item.hasFalse = true
		case per.ZyrionIndeterminate:
			item.hasIndeterminate = true
		}
		item.evidence = append(item.evidence, fact.EvidenceCIDs...)
	}
	support := make([]ReasoningFact, 0, len(groups))
	contradictions := make([]Statement, 0)
	for _, item := range groups {
		value := per.ZyrionFalse
		switch {
		case item.hasTrue && (item.hasFalse || item.hasIndeterminate):
			value = per.ZyrionIndeterminate
		case item.hasTrue:
			value = per.ZyrionTrue
		case item.hasIndeterminate:
			value = per.ZyrionIndeterminate
		}
		if item.hasTrue && item.hasFalse {
			contradictions = append(contradictions, item.statement)
		}
		support = append(support, ReasoningFact{
			Statement: item.statement, Value: value, EvidenceCIDs: uniqueSorted(item.evidence),
		})
	}
	sort.Slice(support, func(i, j int) bool { return factKey(support[i]) < factKey(support[j]) })
	sort.Slice(contradictions, func(i, j int) bool {
		return statementKey(contradictions[i]) < statementKey(contradictions[j])
	})
	return support, contradictions
}

func validateFact(fact ReasoningFact) error {
	if strings.TrimSpace(fact.Statement.Subject) == "" ||
		strings.TrimSpace(fact.Statement.Predicate) == "" ||
		strings.TrimSpace(fact.Statement.Object) == "" || !fact.Value.Valid() {
		return fmt.Errorf("invalid statement or Zyrion value")
	}
	for _, cid := range fact.EvidenceCIDs {
		if strings.TrimSpace(cid) == "" {
			return fmt.Errorf("empty evidence CID")
		}
	}
	return nil
}

func validateInferenceRule(rule InferenceRule) error {
	if strings.TrimSpace(rule.ID) == "" || len(rule.Premises) == 0 || len(rule.Premises) > 16 {
		return fmt.Errorf("arkea: inference rule requires an ID and 1..16 premises")
	}
	bound := make(map[string]struct{})
	for _, premise := range rule.Premises {
		for _, term := range []string{premise.Subject, premise.Predicate, premise.Object} {
			if err := validatePatternTerm(term); err != nil {
				return err
			}
			if isVariable(term) {
				bound[term] = struct{}{}
			}
		}
	}
	for _, term := range []string{rule.Conclusion.Subject, rule.Conclusion.Predicate, rule.Conclusion.Object} {
		if err := validatePatternTerm(term); err != nil {
			return err
		}
		if isVariable(term) {
			if _, exists := bound[term]; !exists {
				return fmt.Errorf("arkea: conclusion variable %q is not bound by a premise", term)
			}
		}
	}
	return nil
}

func validatePatternTerm(term string) error {
	if strings.TrimSpace(term) == "" || strings.TrimSpace(term) != term {
		return fmt.Errorf("arkea: pattern terms must be non-empty and normalized")
	}
	if strings.HasPrefix(term, "$") && len(term) == 1 {
		return fmt.Errorf("arkea: empty pattern variable")
	}
	return nil
}

func isVariable(term string) bool { return strings.HasPrefix(term, "$") }

func unify(pattern Pattern, statement Statement, bindings map[string]string) bool {
	patternTerms := []string{pattern.Subject, pattern.Predicate, pattern.Object}
	statementTerms := []string{statement.Subject, statement.Predicate, statement.Object}
	for i, term := range patternTerms {
		if isVariable(term) {
			if value, exists := bindings[term]; exists {
				if value != statementTerms[i] {
					return false
				}
			} else {
				bindings[term] = statementTerms[i]
			}
		} else if term != statementTerms[i] {
			return false
		}
	}
	return true
}

func instantiate(pattern Pattern, bindings map[string]string) (Statement, error) {
	terms := []string{pattern.Subject, pattern.Predicate, pattern.Object}
	for i, term := range terms {
		if isVariable(term) {
			value, exists := bindings[term]
			if !exists {
				return Statement{}, fmt.Errorf("arkea: unbound conclusion variable %q", term)
			}
			terms[i] = value
		}
	}
	return Statement{Subject: terms[0], Predicate: terms[1], Object: terms[2]}, nil
}

func cloneBindings(source map[string]string) map[string]string {
	cloned := make(map[string]string, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func statementKey(statement Statement) string {
	return statement.Subject + "\x00" + statement.Predicate + "\x00" + statement.Object
}

func factKey(fact ReasoningFact) string {
	return statementKey(fact.Statement) + "\x00" + fact.Value.String()
}

func mergeFact(facts map[string]ReasoningFact, candidate ReasoningFact) bool {
	key := factKey(candidate)
	existing, found := facts[key]
	if !found {
		facts[key] = cloneFact(candidate)
		return true
	}
	merged := uniqueSorted(append(existing.EvidenceCIDs, candidate.EvidenceCIDs...))
	if equalStrings(merged, existing.EvidenceCIDs) {
		return false
	}
	existing.EvidenceCIDs = merged
	facts[key] = existing
	return true
}

func cloneFact(fact ReasoningFact) ReasoningFact {
	fact.EvidenceCIDs = append([]string(nil), fact.EvidenceCIDs...)
	return fact
}

func cloneFacts(facts []ReasoningFact) []ReasoningFact {
	cloned := make([]ReasoningFact, len(facts))
	for i := range facts {
		cloned[i] = cloneFact(facts[i])
	}
	return cloned
}

func sortedFacts(facts map[string]ReasoningFact) []ReasoningFact {
	out := make([]ReasoningFact, 0, len(facts))
	for _, fact := range facts {
		out = append(out, cloneFact(fact))
	}
	sort.Slice(out, func(i, j int) bool { return factKey(out[i]) < factKey(out[j]) })
	return out
}

func uniqueSorted(values []string) []string {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value != "" {
			set[value] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}
