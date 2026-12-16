package arkea

import (
	"context"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func compositionHypothesisForTest(t *testing.T) CompositionHypothesis {
	t.Helper()
	facts := []ReasoningFact{
		{Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"b", "located-in", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
		{Statement: Statement{"a", "eligible-for", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e3"}},
		{Statement: Statement{"d", "owns", "e"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e4"}},
		{Statement: Statement{"e", "located-in", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e5"}},
		{Statement: Statement{"d", "eligible-for", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e6"}},
	}
	items, err := DiscoverCompositions(facts, RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 8})
	if err != nil || len(items) != 1 {
		t.Fatalf("discover composition: items=%+v err=%v", items, err)
	}
	return items[0]
}

func TestSpecializeCompositionExecutesOnUnseenFactsAndPreservesIndeterminacy(t *testing.T) {
	engine, err := SpecializeCompositionHypothesis(compositionHypothesisForTest(t),
		[]string{"recognize-ownership", "resolve-location"},
		SpecializationOptions{MinimumSupport: 2})
	if err != nil {
		t.Fatal(err)
	}
	if engine.Fingerprint() == "" || engine.HypothesisValue() != per.ZyrionIndeterminate {
		t.Fatal("composition specialization lost identity or uncertainty")
	}
	if !has(engine.Descriptor().Capabilities, "composition:owns+located-in->eligible-for") {
		t.Fatalf("wrong engine descriptor: %+v", engine.Descriptor())
	}
	result, err := engine.Execute(context.Background(), "root:composition-test", 12, []ReasoningFact{
		{Statement: Statement{"u", "owns", "v"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"new:1"}},
		{Statement: Statement{"v", "located-in", "w"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"new:2"}},
	}, ReasoningOptions{MaxRounds: 8, MaxDerivations: 128, MaxEvaluations: 1024})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, fact := range result.Facts {
		if fact.Statement == (Statement{"u", "eligible-for", "w"}) && fact.Value == per.ZyrionIndeterminate {
			found = true
		}
	}
	if !found || len(result.Derivations) == 0 {
		t.Fatalf("engine failed on unseen facts or promoted hypothesis: %+v", result)
	}
	if result.RootCID != "root:composition-test" || result.ObservedVersion != 12 {
		t.Fatalf("PER scope was not preserved: %+v", result)
	}
}

func TestSpecializeCompositionRejectsContradictedOrInsufficientHypothesis(t *testing.T) {
	hypothesis := compositionHypothesisForTest(t)
	contradicted := hypothesis
	contradicted.Status = "contradicted"
	contradicted.Value = per.ZyrionFalse
	if _, err := SpecializeCompositionHypothesis(contradicted,
		[]string{"recognize", "resolve"}, SpecializationOptions{MinimumSupport: 2}); err == nil {
		t.Fatal("contradicted composition was specialized")
	}
	if _, err := SpecializeCompositionHypothesis(hypothesis,
		[]string{"recognize", "resolve"}, SpecializationOptions{MinimumSupport: 3}); err == nil {
		t.Fatal("insufficiently supported composition was specialized")
	}
}

func TestSpecializeCompositionRejectsTamperedEvidenceAndExamples(t *testing.T) {
	hypothesis := compositionHypothesisForTest(t)
	hypothesis.EvidenceCIDs = []string{"unrelated"}
	if _, err := SpecializeCompositionHypothesis(hypothesis,
		[]string{"recognize", "resolve"}, SpecializationOptions{MinimumSupport: 2}); err == nil {
		t.Fatal("composition with missing premise provenance was accepted")
	}
	hypothesis = compositionHypothesisForTest(t)
	hypothesis.Examples[0].Conclusion.Statement.Predicate = "different"
	if _, err := SpecializeCompositionHypothesis(hypothesis,
		[]string{"recognize", "resolve"}, SpecializationOptions{MinimumSupport: 2}); err == nil {
		t.Fatal("tampered composition example was accepted")
	}
}

func TestSpecializedCompositionFingerprintIsDeterministic(t *testing.T) {
	hypothesis := compositionHypothesisForTest(t)
	options := SpecializationOptions{MinimumSupport: 2}
	first, err := SpecializeCompositionHypothesis(hypothesis, []string{"resolve", "recognize"}, options)
	if err != nil {
		t.Fatal(err)
	}
	second, err := SpecializeCompositionHypothesis(hypothesis, []string{"recognize", "resolve"}, options)
	if err != nil {
		t.Fatal(err)
	}
	if first.Fingerprint() != second.Fingerprint() {
		t.Fatal("equivalent source capabilities produced different fingerprints")
	}
}

func TestSpecializeCompositionRejectsEvidenceDetachedFromExamples(t *testing.T) {
	hypothesis := compositionHypothesisForTest(t)
	hypothesis.Examples[0].First.EvidenceCIDs = nil
	hypothesis.EvidenceCIDs = append(hypothesis.EvidenceCIDs, "detached:claim")
	if _, err := SpecializeCompositionHypothesis(hypothesis,
		[]string{"recognize", "resolve"}, SpecializationOptions{MinimumSupport: 2}); err == nil {
		t.Fatal("composition with detached summary evidence and an unsupported example was accepted")
	}
}
