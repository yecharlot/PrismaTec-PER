package arkea

import (
	"context"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func transitiveRule() InferenceRule {
	return InferenceRule{
		ID: "transitive-parent",
		Premises: []Pattern{
			{Subject: "$x", Predicate: "parent-of", Object: "$y"},
			{Subject: "$y", Predicate: "parent-of", Object: "$z"},
		},
		Conclusion: Pattern{Subject: "$x", Predicate: "parent-of", Object: "$z"},
	}
}

func reasoningOptions() ReasoningOptions {
	return ReasoningOptions{MaxRounds: 8, MaxDerivations: 100, MaxEvaluations: 1000}
}

func hasFact(facts []ReasoningFact, subject, predicate, object string, value per.ZyrionValue) bool {
	for _, fact := range facts {
		if fact.Statement == (Statement{Subject: subject, Predicate: predicate, Object: object}) &&
			fact.Value == value {
			return true
		}
	}
	return false
}

func TestReasonBuildsRecursiveRelationalClosure(t *testing.T) {
	result, err := Reason(context.Background(), ReasoningRequest{
		RootCID:         "root:reasoning",
		ObservedVersion: 4,
		Facts: []ReasoningFact{
			{Statement: Statement{"a", "parent-of", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"cid-a"}},
			{Statement: Statement{"b", "parent-of", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"cid-b"}},
			{Statement: Statement{"c", "parent-of", "d"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"cid-c"}},
		},
		Rules:   []InferenceRule{transitiveRule()},
		Options: reasoningOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !hasFact(result.Facts, "a", "parent-of", "d", per.ZyrionTrue) {
		t.Fatalf("recursive closure did not derive a parent-of d: %+v", result.Facts)
	}
	if result.Rounds < 2 || len(result.Derivations) < 3 {
		t.Fatalf("expected recursive derivations across rounds, got rounds=%d derivations=%d", result.Rounds, len(result.Derivations))
	}
	for _, derivation := range result.Derivations {
		if derivation.RootCID != "root:reasoning" || derivation.ObservedVersion != 4 {
			t.Fatalf("derivation lost PER scope: %+v", derivation)
		}
	}
}

func TestReasonPropagatesZyrionIndeterminate(t *testing.T) {
	result, err := Reason(context.Background(), ReasoningRequest{
		RootCID: "root:uncertain",
		Facts: []ReasoningFact{
			{Statement: Statement{"a", "parent-of", "b"}, Value: per.ZyrionIndeterminate, EvidenceCIDs: []string{"cid-unknown"}},
			{Statement: Statement{"b", "parent-of", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"cid-known"}},
		},
		Rules:   []InferenceRule{transitiveRule()},
		Options: reasoningOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !hasFact(result.Facts, "a", "parent-of", "c", per.ZyrionIndeterminate) {
		t.Fatalf("indeterminate premise was coerced: %+v", result.Facts)
	}
	for _, fact := range result.Facts {
		if fact.Statement == (Statement{"a", "parent-of", "c"}) && len(fact.EvidenceCIDs) != 2 {
			t.Fatalf("derived fact did not retain both evidence references: %+v", fact)
		}
	}
}

func TestReasonDoesNotUseFalsePremisesAsPositiveSupport(t *testing.T) {
	result, err := Reason(context.Background(), ReasoningRequest{
		RootCID: "root:false",
		Facts: []ReasoningFact{
			{Statement: Statement{"a", "parent-of", "b"}, Value: per.ZyrionFalse},
			{Statement: Statement{"b", "parent-of", "c"}, Value: per.ZyrionTrue},
		},
		Rules:   []InferenceRule{transitiveRule()},
		Options: reasoningOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if hasFact(result.Facts, "a", "parent-of", "c", per.ZyrionTrue) ||
		hasFact(result.Facts, "a", "parent-of", "c", per.ZyrionIndeterminate) {
		t.Fatal("false premise incorrectly supported a positive inference")
	}
}

func TestReasonRejectsUnboundConclusionVariable(t *testing.T) {
	rule := InferenceRule{
		ID:         "invalid",
		Premises:   []Pattern{{Subject: "$x", Predicate: "knows", Object: "$y"}},
		Conclusion: Pattern{Subject: "$x", Predicate: "knows", Object: "$z"},
	}
	_, err := Reason(context.Background(), ReasoningRequest{
		RootCID: "root:invalid", Rules: []InferenceRule{rule}, Options: reasoningOptions(),
	})
	if err == nil {
		t.Fatal("unbound conclusion variable was accepted")
	}
}

func TestReasonHonorsDerivationBudget(t *testing.T) {
	options := reasoningOptions()
	options.MaxDerivations = 1
	result, err := Reason(context.Background(), ReasoningRequest{
		RootCID: "root:bounded",
		Facts: []ReasoningFact{
			{Statement: Statement{"a", "parent-of", "b"}, Value: per.ZyrionTrue},
			{Statement: Statement{"b", "parent-of", "c"}, Value: per.ZyrionTrue},
			{Statement: Statement{"c", "parent-of", "d"}, Value: per.ZyrionTrue},
		},
		Rules:   []InferenceRule{transitiveRule()},
		Options: options,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Truncated {
		t.Fatal("exhausted derivation budget was not reported")
	}
}

func TestReasonRejectsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Reason(ctx, ReasoningRequest{
		RootCID: "root:canceled", Options: reasoningOptions(),
	})
	if err == nil {
		t.Fatal("canceled reasoning request was accepted")
	}
}

func TestReasonReportsRoundBudgetExhaustion(t *testing.T) {
	options := reasoningOptions()
	options.MaxRounds = 1
	result, err := Reason(context.Background(), ReasoningRequest{
		RootCID: "root:round-bound",
		Facts: []ReasoningFact{
			{Statement: Statement{"a", "parent-of", "b"}, Value: per.ZyrionTrue},
			{Statement: Statement{"b", "parent-of", "c"}, Value: per.ZyrionTrue},
			{Statement: Statement{"c", "parent-of", "d"}, Value: per.ZyrionTrue},
		},
		Rules:   []InferenceRule{transitiveRule()},
		Options: options,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Truncated || result.Rounds != 1 {
		t.Fatalf("round budget exhaustion was not explicit: %+v", result)
	}
}

func TestReasonForAbstractionUsesPERIdentityAndVersion(t *testing.T) {
	entity := testEntity(t)
	abstraction, err := NewAbstraction(entity, AbstractionSpec{Label: "test abstraction"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := ReasonForAbstraction(context.Background(), entity, abstraction,
		[]ReasoningFact{{Statement: Statement{"organism", "has", "identity"}, Value: per.ZyrionTrue}},
		nil, reasoningOptions())
	if err != nil {
		t.Fatal(err)
	}
	if result.RootCID != entity.Identity().RootCID || result.ObservedVersion != entity.Snapshot().Version {
		t.Fatalf("reasoning escaped abstraction's PER scope: %+v", result)
	}
}

func TestReasonForAbstractionRejectsStalePERVersion(t *testing.T) {
	entity := testEntity(t)
	abstraction, err := NewAbstraction(entity, AbstractionSpec{Label: "stale abstraction"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = entity.RequestTransition(context.Background(), per.TransitionRequest{
		ID: "advance-reasoning", ActorID: "owner", Capability: "any",
		ExpectedVersion: 0, Operation: testOperation{},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ReasonForAbstraction(context.Background(), entity, abstraction, nil, nil, reasoningOptions())
	if err == nil {
		t.Fatal("reasoning accepted an abstraction bound to a stale PER version")
	}
}

func TestReasonPreservesContradictoryPremiseAsIndeterminate(t *testing.T) {
	result, err := Reason(context.Background(), ReasoningRequest{
		RootCID: "root:contradiction",
		Facts: []ReasoningFact{
			{Statement: Statement{"a", "parent-of", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"cid-positive"}},
			{Statement: Statement{"a", "parent-of", "b"}, Value: per.ZyrionFalse, EvidenceCIDs: []string{"cid-negative"}},
			{Statement: Statement{"b", "parent-of", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"cid-chain"}},
		},
		Rules:   []InferenceRule{transitiveRule()},
		Options: reasoningOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !hasFact(result.Facts, "a", "parent-of", "c", per.ZyrionIndeterminate) {
		t.Fatalf("contradictory premise did not produce an indeterminate conclusion: %+v", result.Facts)
	}
	if hasFact(result.Facts, "a", "parent-of", "c", per.ZyrionTrue) {
		t.Fatal("contradictory premise incorrectly supported a true conclusion")
	}
	if len(result.Contradictions) != 1 || result.Contradictions[0] != (Statement{"a", "parent-of", "b"}) {
		t.Fatalf("contradiction was not retained in the result: %+v", result.Contradictions)
	}
}
