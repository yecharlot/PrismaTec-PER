package arkea

import (
	"context"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func discoveredTransitivityForTest(t *testing.T) DiscoveredRule {
	t.Helper()
	facts := []ReasoningFact{
		{Statement: Statement{"a", "connected-to", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"b", "connected-to", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
		{Statement: Statement{"a", "connected-to", "d"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e3"}},
		{Statement: Statement{"d", "connected-to", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e4"}},
	}
	rules, err := DiscoverRules(facts, RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 8})
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 {
		t.Fatalf("discovered rules=%d, want 1", len(rules))
	}
	return rules[0]
}

func TestSpecializeDiscoveredRuleBuildsExecutableEngine(t *testing.T) {
	discovered := discoveredTransitivityForTest(t)
	engine, err := SpecializeDiscoveredRule(discovered,
		[]string{"recognize-relations", "evaluate-conditions"},
		SpecializationOptions{MinimumSupport: 2})
	if err != nil {
		t.Fatal(err)
	}
	if engine.Fingerprint() == "" || engine.HypothesisValue() != per.ZyrionIndeterminate {
		t.Fatalf("specialization lost identity or epistemic status: %q %v", engine.Fingerprint(), engine.HypothesisValue())
	}
	descriptor := engine.Descriptor()
	if descriptor.ID == "" || descriptor.Nature != NatureRelationalInference ||
		!has(descriptor.Capabilities, "transitivity:connected-to") ||
		!equalStrings(descriptor.SourceCapabilities, []string{"evaluate-conditions", "recognize-relations"}) {
		t.Fatalf("specialized engine contract is incomplete: %+v", descriptor)
	}
	result, err := engine.Execute(context.Background(), "root:specialization-test", 7,
		[]ReasoningFact{
			{Statement: Statement{"p", "connected-to", "q"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"input-1"}},
			{Statement: Statement{"q", "connected-to", "r"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"input-2"}},
		},
		ReasoningOptions{MaxRounds: 8, MaxDerivations: 128, MaxEvaluations: 1024})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, fact := range result.Facts {
		if fact.Statement == (Statement{"p", "connected-to", "r"}) && fact.Value == per.ZyrionIndeterminate {
			found = true
		}
	}
	if !found || len(result.Derivations) == 0 {
		t.Fatalf("specialized engine did not execute its bound rule with preserved uncertainty: %+v", result)
	}
	if result.RootCID != "root:specialization-test" || result.ObservedVersion != 7 {
		t.Fatalf("execution lost PER observation boundary: %+v", result)
	}
}

func TestSpecializationRejectsContradictedOrInsufficientHypothesis(t *testing.T) {
	discovered := discoveredTransitivityForTest(t)
	contradicted := discovered
	contradicted.Status = "contradicted"
	contradicted.Value = per.ZyrionFalse
	if _, err := SpecializeDiscoveredRule(contradicted,
		[]string{"recognize-relations", "evaluate-conditions"},
		SpecializationOptions{MinimumSupport: 2}); err == nil {
		t.Fatal("contradicted rule was specialized")
	}
	if _, err := SpecializeDiscoveredRule(discovered,
		[]string{"recognize-relations", "evaluate-conditions"},
		SpecializationOptions{MinimumSupport: 3}); err == nil {
		t.Fatal("insufficiently supported rule was specialized")
	}
}

func TestSpecializedEngineDescriptorIsDefensivelyCopied(t *testing.T) {
	engine, err := SpecializeDiscoveredRule(discoveredTransitivityForTest(t),
		[]string{"recognize-relations", "evaluate-conditions"},
		SpecializationOptions{MinimumSupport: 2})
	if err != nil {
		t.Fatal(err)
	}
	first := engine.Descriptor()
	first.Capabilities[0] = "tampered"
	first.SourceCapabilities[0] = "tampered"
	second := engine.Descriptor()
	if has(second.Capabilities, "tampered") || has(second.SourceCapabilities, "tampered") {
		t.Fatal("caller mutation changed the specialized engine descriptor")
	}
}

func TestSpecializationRejectsInconsistentDiscoveryRecord(t *testing.T) {
	discovered := discoveredTransitivityForTest(t)
	discovered.Support++
	if _, err := SpecializeDiscoveredRule(discovered,
		[]string{"recognize-relations", "evaluate-conditions"},
		SpecializationOptions{MinimumSupport: 2}); err == nil {
		t.Fatal("fabricated support count was accepted")
	}

	discovered = discoveredTransitivityForTest(t)
	discovered.EvidenceCIDs = []string{"unrelated-evidence"}
	if _, err := SpecializeDiscoveredRule(discovered,
		[]string{"recognize-relations", "evaluate-conditions"},
		SpecializationOptions{MinimumSupport: 2}); err == nil {
		t.Fatal("discovery record with missing premise provenance was accepted")
	}

	discovered = discoveredTransitivityForTest(t)
	if _, err := SpecializeDiscoveredRule(discovered,
		[]string{"recognize-relations", "", "evaluate-conditions"},
		SpecializationOptions{MinimumSupport: 2}); err == nil {
		t.Fatal("empty source capability was silently discarded")
	}
}
