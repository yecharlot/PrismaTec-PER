package arkea

import (
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// RuleDiscoveryOptions bound induction and define the minimum independent
// relational chains needed before a hypothesis is emitted.
type RuleDiscoveryOptions struct {
	MinSupport    int `json:"min_support"`
	MaxCandidates int `json:"max_candidates"`
}

// RuleExample records the observed path supporting a candidate rule.
type RuleExample struct {
	First      ReasoningFact `json:"first"`
	Second     ReasoningFact `json:"second"`
	Conclusion Statement     `json:"conclusion"`
}

// DiscoveredRule is a hypothesis, not an accepted inference rule. A lack of
// counterexamples in a finite sample cannot establish universal truth.
type DiscoveredRule struct {
	Candidate       InferenceRule   `json:"candidate"`
	Status          string          `json:"status"`
	Value           per.ZyrionValue `json:"value"`
	Support         int             `json:"support"`
	Counterexamples []ReasoningFact `json:"counterexamples,omitempty"`
	Examples        []RuleExample   `json:"examples"`
	EvidenceCIDs    []string        `json:"evidence_cids,omitempty"`
	Limitations     []string        `json:"limitations"`
}

// DiscoverRules autonomously induces transitivity hypotheses from observed
// same-predicate chains. It does not accept or install the resulting rules.
func DiscoverRules(facts []ReasoningFact, options RuleDiscoveryOptions) ([]DiscoveredRule, error) {
	if len(facts) > 2048 {
		return nil, fmt.Errorf("arkea: rule discovery is limited to 2048 observations per request")
	}
	if options.MinSupport < 2 || options.MinSupport > 10000 ||
		options.MaxCandidates < 1 || options.MaxCandidates > 1024 {
		return nil, fmt.Errorf("arkea: rule discovery requires min_support 2..10000 and max_candidates 1..1024")
	}
	for i, fact := range facts {
		if err := validateFact(fact); err != nil {
			return nil, fmt.Errorf("arkea: discovery fact %d: %w", i, err)
		}
	}
	ordered := append([]ReasoningFact(nil), facts...)
	sort.Slice(ordered, func(i, j int) bool { return factKey(ordered[i]) < factKey(ordered[j]) })
	byPredicate := make(map[string][]ReasoningFact)
	negative := make(map[string][]ReasoningFact)
	for _, fact := range ordered {
		if fact.Value == per.ZyrionFalse {
			negative[statementKey(fact.Statement)] = append(negative[statementKey(fact.Statement)], fact)
			continue
		}
		byPredicate[fact.Statement.Predicate] = append(byPredicate[fact.Statement.Predicate], fact)
	}
	predicates := make([]string, 0, len(byPredicate))
	for predicate := range byPredicate {
		predicates = append(predicates, predicate)
	}
	sort.Strings(predicates)
	var discovered []DiscoveredRule
	for _, predicate := range predicates {
		group := byPredicate[predicate]
		examples := make([]RuleExample, 0)
		seen := make(map[string]struct{})
		for _, first := range group {
			for _, second := range group {
				if first.Statement.Object != second.Statement.Subject ||
					first.Statement.Subject == second.Statement.Object {
					continue
				}
				conclusion := Statement{Subject: first.Statement.Subject, Predicate: predicate, Object: second.Statement.Object}
				key := statementKey(conclusion)
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = struct{}{}
				examples = append(examples, RuleExample{First: cloneFact(first), Second: cloneFact(second), Conclusion: conclusion})
			}
		}
		if len(examples) < options.MinSupport {
			continue
		}
		sort.Slice(examples, func(i, j int) bool {
			return statementKey(examples[i].Conclusion) < statementKey(examples[j].Conclusion)
		})
		rule := InferenceRule{ID: "induced-transitivity:" + predicate,
			Premises:   []Pattern{{Subject: "$x", Predicate: predicate, Object: "$y"}, {Subject: "$y", Predicate: predicate, Object: "$z"}},
			Conclusion: Pattern{Subject: "$x", Predicate: predicate, Object: "$z"}}
		candidate := DiscoveredRule{Candidate: rule, Status: "indeterminate", Value: per.ZyrionIndeterminate,
			Support: len(examples), Examples: examples,
			Limitations: []string{"induced from a bounded finite observation set", "not proven universal", "requires independent validation before use"}}
		evidence := make([]string, 0)
		for _, example := range examples {
			evidence = append(evidence, example.First.EvidenceCIDs...)
			evidence = append(evidence, example.Second.EvidenceCIDs...)
			if refs := negative[statementKey(example.Conclusion)]; len(refs) > 0 {
				candidate.Counterexamples = append(candidate.Counterexamples, cloneFact(refs[0]))
			}
		}
		candidate.EvidenceCIDs = uniqueSorted(evidence)
		if len(candidate.Counterexamples) > 0 {
			candidate.Status = "contradicted"
			candidate.Value = per.ZyrionFalse
		}
		discovered = append(discovered, candidate)
		if len(discovered) >= options.MaxCandidates {
			break
		}
	}
	sort.Slice(discovered, func(i, j int) bool {
		return strings.Compare(discovered[i].Candidate.ID, discovered[j].Candidate.ID) < 0
	})
	return discovered, nil
}
