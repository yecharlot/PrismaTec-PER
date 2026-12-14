package arkea

import (
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestNativeLanguageInterpreterExtractsMeaningWithoutClaimingTruth(t *testing.T) {
	result, err := InterpretLanguage("La luz es buena. El fuego causa calor.", "es", []string{"cid:observation"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Complete || len(result.Assertions) != 2 {
		t.Fatalf("unexpected interpretation: %+v", result)
	}
	first := result.Assertions[0]
	if first.Subject != "La luz" || first.Predicate != "is" || first.Object != "buena" ||
		first.Value != per.ZyrionIndeterminate || len(first.Evidence) != 1 {
		t.Fatalf("semantic assertion lost meaning, evidence, or uncertainty: %+v", first)
	}
	second := result.Assertions[1]
	if second.Subject != "El fuego" || second.Predicate != "causes" || second.Object != "calor" {
		t.Fatalf("causal relation not interpreted: %+v", second)
	}
}

func TestNativeLanguageInterpreterPreservesUnresolvedText(t *testing.T) {
	result, err := InterpretLanguage("La luz es buena. Quizás mañana llueva.", "es", nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Assertions) != 1 || len(result.Unresolved) != 1 {
		t.Fatalf("unsupported clause was guessed or discarded: %+v", result)
	}
}

func TestNativeLanguageInterpreterRejectsUnknownLanguage(t *testing.T) {
	if _, err := InterpretLanguage("The sun is bright.", "fr", nil); err == nil {
		t.Fatal("unsupported language was silently accepted")
	}
}

func TestDiscoverRulesInducesTransitivityAndKeepsItIndeterminate(t *testing.T) {
	facts := []ReasoningFact{
		{Statement: Statement{"a", "connected-to", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"b", "connected-to", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
		{Statement: Statement{"d", "connected-to", "e"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e3"}},
		{Statement: Statement{"e", "connected-to", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e4"}},
	}
	rules, err := DiscoverRules(facts, RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 {
		t.Fatalf("expected one induced rule, got %+v", rules)
	}
	rule := rules[0]
	if rule.Status != "indeterminate" || rule.Value != per.ZyrionIndeterminate || rule.Support != 2 ||
		rule.Candidate.ID != "induced-transitivity:connected-to" || len(rule.EvidenceCIDs) != 4 {
		t.Fatalf("candidate rule was not properly scoped or overclaimed: %+v", rule)
	}
}

func TestDiscoverRulesCountsDistinctChainsEvenWhenConclusionMatches(t *testing.T) {
	facts := []ReasoningFact{
		{Statement: Statement{"a", "connected-to", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"b", "connected-to", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
		{Statement: Statement{"a", "connected-to", "d"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e3"}},
		{Statement: Statement{"d", "connected-to", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e4"}},
		// An exact duplicate observation must not inflate the support count.
		{Statement: Statement{"a", "connected-to", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1", "e5"}},
	}
	rules, err := DiscoverRules(facts, RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 {
		t.Fatalf("expected one induced rule, got %+v", rules)
	}
	rule := rules[0]
	if rule.Support != 2 || len(rule.Examples) != 2 {
		t.Fatalf("distinct paths to the same conclusion were collapsed or duplicate facts inflated support: %+v", rule)
	}
	mergedProvenance := false
	for _, example := range rule.Examples {
		if example.Conclusion != (Statement{"a", "connected-to", "c"}) {
			t.Fatalf("unexpected derived conclusion: %+v", example)
		}
		if example.First.Statement == (Statement{"a", "connected-to", "b"}) &&
			len(example.First.EvidenceCIDs) == 2 &&
			example.First.EvidenceCIDs[0] == "e1" && example.First.EvidenceCIDs[1] == "e5" {
			mergedProvenance = true
		}
	}
	if !mergedProvenance {
		t.Fatalf("duplicate observations did not merge their evidence provenance: %+v", rule.Examples)
	}
}

func TestDiscoverRulesMarksObservedCounterexample(t *testing.T) {
	facts := []ReasoningFact{
		{Statement: Statement{"a", "part-of", "b"}, Value: per.ZyrionTrue},
		{Statement: Statement{"b", "part-of", "c"}, Value: per.ZyrionTrue},
		{Statement: Statement{"d", "part-of", "e"}, Value: per.ZyrionTrue},
		{Statement: Statement{"e", "part-of", "f"}, Value: per.ZyrionTrue},
		{Statement: Statement{"a", "part-of", "c"}, Value: per.ZyrionFalse, EvidenceCIDs: []string{"counterexample"}},
	}
	rules, err := DiscoverRules(facts, RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 || rules[0].Status != "contradicted" || rules[0].Value != per.ZyrionFalse ||
		len(rules[0].Counterexamples) != 1 {
		t.Fatalf("counterexample did not constrain the induced rule: %+v", rules)
	}
}

func TestDiscoverRulesRequiresBoundedValidOptions(t *testing.T) {
	if _, err := DiscoverRules(nil, RuleDiscoveryOptions{MinSupport: 1, MaxCandidates: 10}); err == nil {
		t.Fatal("invalid support threshold accepted")
	}
}

func TestNativeLanguageInterpreterPreservesNegation(t *testing.T) {
	spanish, err := InterpretLanguage("La luz no es buena.", "es", nil)
	if err != nil {
		t.Fatal(err)
	}
	english, err := InterpretLanguage("The material is not conductive.", "en", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(spanish.Assertions) != 1 || spanish.Assertions[0].Polarity != "negative" ||
		len(english.Assertions) != 1 || english.Assertions[0].Polarity != "negative" {
		t.Fatalf("explicit negation was lost: es=%+v en=%+v", spanish.Assertions, english.Assertions)
	}
}

func TestNativeLanguageInterpreterPreservesQuantifier(t *testing.T) {
	result, err := InterpretLanguage("All materials are conductive.", "en", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Assertions) != 1 || result.Assertions[0].Subject != "materials" || result.Assertions[0].Quantifier != "universal" {
		t.Fatalf("explicit quantifier was not represented: %+v", result.Assertions)
	}
}
