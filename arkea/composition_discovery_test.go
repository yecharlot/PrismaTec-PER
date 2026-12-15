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

func TestDiscoverCompositionsDoesNotPromoteIndeterminateFacts(t *testing.T) {
	facts := []ReasoningFact{
		{Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionIndeterminate, EvidenceCIDs: []string{"u1"}},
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
	if len(rules) != 0 {
		t.Fatalf("indeterminate premise was counted as positive support: %+v", rules)
	}
}

func TestReassessCompositionHypothesisAddsSupportAndPreservesCounterevidence(t *testing.T) {
	facts := []ReasoningFact{
		{Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"b", "located-in", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
		{Statement: Statement{"a", "eligible-for", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e3"}},
		{Statement: Statement{"d", "owns", "e"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e4"}},
		{Statement: Statement{"e", "located-in", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e5"}},
		{Statement: Statement{"d", "eligible-for", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e6"}},
	}
	hypotheses, err := DiscoverCompositions(facts, RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 16})
	if err != nil || len(hypotheses) != 1 {
		t.Fatalf("fixture discovery failed: hypotheses=%+v err=%v", hypotheses, err)
	}
	hypothesis := hypotheses[0]
	newFacts := []ReasoningFact{
		{Statement: Statement{"g", "owns", "h"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e7"}},
		{Statement: Statement{"h", "located-in", "i"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e8"}},
		{Statement: Statement{"g", "eligible-for", "i"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e9"}},
	}
	updated, err := ReassessCompositionHypothesis(hypothesis, newFacts)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Hypothesis.Support != 3 || updated.Hypothesis.Status != "indeterminate" ||
		updated.Hypothesis.Value != per.ZyrionIndeterminate || !updated.Changed {
		t.Fatalf("new positive observation was not incorporated as bounded support: %+v", updated)
	}

	counterFacts := []ReasoningFact{
		{Statement: Statement{"a", "eligible-for", "c"}, Value: per.ZyrionFalse, EvidenceCIDs: []string{"counter-a"}},
	}
	contradicted, err := ReassessCompositionHypothesis(updated.Hypothesis, counterFacts)
	if err != nil {
		t.Fatal(err)
	}
	if contradicted.Hypothesis.Status != "contradicted" || contradicted.Hypothesis.Value != per.ZyrionFalse ||
		len(contradicted.Hypothesis.Counterexamples) == 0 {
		t.Fatalf("explicit counterevidence was not preserved: %+v", contradicted)
	}
}

func TestReassessCompositionHypothesisDoesNotPromoteIndeterminateObservation(t *testing.T) {
	facts := []ReasoningFact{
		{Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"b", "located-in", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
		{Statement: Statement{"a", "eligible-for", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e3"}},
		{Statement: Statement{"d", "owns", "e"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e4"}},
		{Statement: Statement{"e", "located-in", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e5"}},
		{Statement: Statement{"d", "eligible-for", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e6"}},
	}
	hypotheses, err := DiscoverCompositions(facts, RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 16})
	if err != nil || len(hypotheses) != 1 {
		t.Fatalf("fixture discovery failed: hypotheses=%+v err=%v", hypotheses, err)
	}
	updated, err := ReassessCompositionHypothesis(hypotheses[0], []ReasoningFact{
		{Statement: Statement{"g", "owns", "h"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e7"}},
		{Statement: Statement{"h", "located-in", "i"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e8"}},
		{Statement: Statement{"g", "eligible-for", "i"}, Value: per.ZyrionIndeterminate, EvidenceCIDs: []string{"u9"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Hypothesis.Support != 2 || updated.Hypothesis.Value != per.ZyrionIndeterminate {
		t.Fatalf("indeterminate observation increased positive support: %+v", updated)
	}
}


func TestReassessCompositionHypothesisDetectsEvidenceOnlyRevision(t *testing.T) {
	facts := []ReasoningFact{
		{Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"b", "located-in", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
		{Statement: Statement{"a", "eligible-for", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e3"}},
		{Statement: Statement{"d", "owns", "e"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e4"}},
		{Statement: Statement{"e", "located-in", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e5"}},
		{Statement: Statement{"d", "eligible-for", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e6"}},
	}
	hypotheses, err := DiscoverCompositions(facts, RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 16})
	if err != nil || len(hypotheses) != 1 {
		t.Fatalf("fixture discovery failed: hypotheses=%+v err=%v", hypotheses, err)
	}
	updated, err := ReassessCompositionHypothesis(hypotheses[0], []ReasoningFact{
		{Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1", "e1-independent"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !updated.Changed || updated.Hypothesis.Support != hypotheses[0].Support {
		t.Fatalf("evidence-only revision was not detected: %+v", updated)
	}
	found := false
	for _, cid := range updated.Hypothesis.EvidenceCIDs {
		if cid == "e1-independent" {
			found = true
		}
	}
	if !found {
		t.Fatalf("new evidence reference was not incorporated: %+v", updated.Hypothesis.EvidenceCIDs)
	}
}

func TestReassessAlreadyContradictedHypothesisDoesNotDuplicateCounterexamples(t *testing.T) {
	facts := []ReasoningFact{
		{Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"b", "located-in", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
		{Statement: Statement{"a", "eligible-for", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e3"}},
		{Statement: Statement{"d", "owns", "e"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e4"}},
		{Statement: Statement{"e", "located-in", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e5"}},
		{Statement: Statement{"d", "eligible-for", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e6"}},
		{Statement: Statement{"a", "eligible-for", "c"}, Value: per.ZyrionFalse, EvidenceCIDs: []string{"counter-a"}},
	}
	hypotheses, err := DiscoverCompositions(facts, RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 16})
	if err != nil || len(hypotheses) != 1 || hypotheses[0].Status != "contradicted" {
		t.Fatalf("contradicted fixture discovery failed: hypotheses=%+v err=%v", hypotheses, err)
	}
	before := len(hypotheses[0].Counterexamples)
	updated, err := ReassessCompositionHypothesis(hypotheses[0], []ReasoningFact{
		{Statement: Statement{"a", "eligible-for", "c"}, Value: per.ZyrionFalse, EvidenceCIDs: []string{"counter-a"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Hypothesis.Counterexamples) != before {
		t.Fatalf("counterexamples duplicated during reassessment: before=%d after=%d", before, len(updated.Hypothesis.Counterexamples))
	}
	if updated.Hypothesis.Status != "contradicted" || updated.Hypothesis.Value != per.ZyrionFalse {
		t.Fatalf("reassessment lost contradiction: %+v", updated.Hypothesis)
	}
}
