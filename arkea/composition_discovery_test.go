package arkea

import (
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestDiscoverCompositionsInducesCrossPredicateHornRule(t *testing.T) {
	facts := []ReasoningFact{
		{Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"b", "located-in", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
		{Statement: Statement{"a", "eligible-for", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e3"}},
		{Statement: Statement{"d", "owns", "e"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e4"}},
		{Statement: Statement{"e", "located-in", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e5"}},
		{Statement: Statement{"d", "eligible-for", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e6"}},
	}
	rules, err := DiscoverCompositions(facts, RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 16})
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 {
		t.Fatalf("expected one composition rule, got %+v", rules)
	}
	rule := rules[0]
	if rule.Candidate.ID != "induced-composition:owns+located-in->eligible-for" ||
		rule.Candidate.Premises[0].Predicate != "owns" ||
		rule.Candidate.Premises[1].Predicate != "located-in" ||
		rule.Candidate.Conclusion.Predicate != "eligible-for" ||
		rule.Support != 2 || rule.Status != "indeterminate" || rule.Value != per.ZyrionIndeterminate ||
		len(rule.EvidenceCIDs) != 6 {
		t.Fatalf("unexpected composition hypothesis: %+v", rule)
	}
}

func TestDiscoverCompositionsRetainsExplicitCounterexamples(t *testing.T) {
	facts := []ReasoningFact{
		{Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionTrue},
		{Statement: Statement{"b", "located-in", "c"}, Value: per.ZyrionTrue},
		{Statement: Statement{"a", "eligible-for", "c"}, Value: per.ZyrionTrue},
		{Statement: Statement{"d", "owns", "e"}, Value: per.ZyrionTrue},
		{Statement: Statement{"e", "located-in", "f"}, Value: per.ZyrionTrue},
		{Statement: Statement{"d", "eligible-for", "f"}, Value: per.ZyrionTrue},
		{Statement: Statement{"a", "eligible-for", "c"}, Value: per.ZyrionFalse, EvidenceCIDs: []string{"counter"}},
	}
	rules, err := DiscoverCompositions(facts, RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 16})
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 || rules[0].Status != "contradicted" ||
		rules[0].Value != per.ZyrionFalse || len(rules[0].Counterexamples) == 0 {
		t.Fatalf("counterevidence was not preserved: %+v", rules)
	}
}

func TestDiscoverCompositionsDoesNotTreatMissingConclusionAsFalse(t *testing.T) {
	facts := []ReasoningFact{
		{Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionTrue},
		{Statement: Statement{"b", "located-in", "c"}, Value: per.ZyrionTrue},
		{Statement: Statement{"d", "owns", "e"}, Value: per.ZyrionTrue},
		{Statement: Statement{"e", "located-in", "f"}, Value: per.ZyrionTrue},
	}
	rules, err := DiscoverCompositions(facts, RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 16})
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 0 {
		t.Fatalf("missing observations were treated as evidence: %+v", rules)
	}
}

func TestDiscoverCompositionsBoundsInputAndOptions(t *testing.T) {
	if _, err := DiscoverCompositions(nil, RuleDiscoveryOptions{MinSupport: 1, MaxCandidates: 1}); err == nil {
		t.Fatal("invalid support threshold accepted")
	}
}
