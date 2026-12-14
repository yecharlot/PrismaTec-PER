package arkea

import (
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// RuleDiscoveryOptions bounds induction and defines the minimum number of
// distinct observed relational chains required before a hypothesis is emitted.
type RuleDiscoveryOptions struct {
	MinSupport    int `json:"min_support"`
	MaxCandidates int `json:"max_candidates"`
}

// RuleExample records one distinct observed path supporting a candidate rule.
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
// same-predicate chains. Support counts distinct observed chains, not
// statistically independent evidence. It never accepts or installs a rule.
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
	mergedFacts := make(map[string]ReasoningFact, len(facts))
	for _, fact := range facts {
		mergeFact(mergedFacts, fact)
	}
	ordered := make([]ReasoningFact, 0, len(mergedFacts))
	for _, fact := range mergedFacts {
		ordered = append(ordered, fact)
	}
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
		seenChains := make(map[string]struct{})
		for _, first := range group {
			for _, second := range group {
				if first.Statement.Object != second.Statement.Subject ||
					first.Statement.Subject == second.Statement.Object {
					continue
				}
				// Keep distinct paths even when they imply the same conclusion.
				// factKey includes the Zyrion value, so repeated identical semantic
				// observations cannot inflate support. Evidence references are
				// retained separately and are not treated as independent samples.
				chainKey := factKey(first) + "\x00" + factKey(second)
				if _, ok := seenChains[chainKey]; ok {
					continue
				}
				seenChains[chainKey] = struct{}{}
				conclusion := Statement{Subject: first.Statement.Subject, Predicate: predicate, Object: second.Statement.Object}
				examples = append(examples, RuleExample{First: cloneFact(first), Second: cloneFact(second), Conclusion: conclusion})
			}
		}
		if len(examples) < options.MinSupport {
			continue
		}
		sort.Slice(examples, func(i, j int) bool {
			left := statementKey(examples[i].Conclusion) + "\x00" + factKey(examples[i].First) + "\x00" + factKey(examples[i].Second)
			right := statementKey(examples[j].Conclusion) + "\x00" + factKey(examples[j].First) + "\x00" + factKey(examples[j].Second)
			return left < right
		})
		rule := InferenceRule{ID: "induced-transitivity:" + predicate,
			Premises:   []Pattern{{Subject: "$x", Predicate: predicate, Object: "$y"}, {Subject: "$y", Predicate: predicate, Object: "$z"}},
			Conclusion: Pattern{Subject: "$x", Predicate: predicate, Object: "$z"}}
		candidate := DiscoveredRule{Candidate: rule, Status: "indeterminate", Value: per.ZyrionIndeterminate,
			Support: len(examples), Examples: examples,
			Limitations: []string{"induced from a bounded finite observation set", "support counts distinct observed chains, not independent evidence", "not proven universal", "requires independent validation before use"}}
		evidence := make([]string, 0)
		seenCounterexamples := make(map[string]struct{})
		for _, example := range examples {
			evidence = append(evidence, example.First.EvidenceCIDs...)
			evidence = append(evidence, example.Second.EvidenceCIDs...)
			if refs := negative[statementKey(example.Conclusion)]; len(refs) > 0 {
				for _, ref := range refs {
					key := factKey(ref)
					if _, exists := seenCounterexamples[key]; exists {
						continue
					}
					seenCounterexamples[key] = struct{}{}
					candidate.Counterexamples = append(candidate.Counterexamples, cloneFact(ref))
				}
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
