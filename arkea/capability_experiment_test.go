package arkea

import (
	"context"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// TestARKEACapabilityExperiment exercises three distinct current mechanisms in
// one reproducible scenario: recursive relational inference, ternary validation,
// and bounded capability composition. It is an experiment over declared inputs,
// not a claim of unrestricted autonomous intelligence.
func TestARKEACapabilityExperiment(t *testing.T) {
	t.Run("recursive relational inference", func(t *testing.T) {
		result, err := Reason(context.Background(), ReasoningRequest{
			RootCID:         "experiment:logistics-network",
			ObservedVersion: 7,
			Facts: []ReasoningFact{
				{Statement: Statement{"warehouse-a", "supplies", "hub-b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"evidence:route-ab"}},
				{Statement: Statement{"hub-b", "supplies", "hub-c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"evidence:route-bc"}},
				{Statement: Statement{"hub-c", "supplies", "warehouse-d"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"evidence:route-cd"}},
			},
			Rules: []InferenceRule{{
				ID: "transitive-supply",
				Premises: []Pattern{
					{Subject: "$origin", Predicate: "supplies", Object: "$middle"},
					{Subject: "$middle", Predicate: "supplies", Object: "$destination"},
				},
				Conclusion: Pattern{Subject: "$origin", Predicate: "supplies", Object: "$destination"},
			}},
			Options: ReasoningOptions{MaxRounds: 8, MaxDerivations: 100, MaxEvaluations: 1000},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !hasFact(result.Facts, "warehouse-a", "supplies", "warehouse-d", per.ZyrionTrue) {
			t.Fatalf("expected transitive supply relation, got facts: %+v", result.Facts)
		}
		var finalDerivation *Derivation
		for i := range result.Derivations {
			if result.Derivations[i].Conclusion.Statement == (Statement{"warehouse-a", "supplies", "warehouse-d"}) {
				finalDerivation = &result.Derivations[i]
				break
			}
		}
		if finalDerivation == nil || finalDerivation.RootCID != "experiment:logistics-network" ||
			finalDerivation.ObservedVersion != 7 || len(finalDerivation.Conclusion.EvidenceCIDs) != 3 {
			t.Fatalf("derived relation lost scope or evidence provenance: %+v", finalDerivation)
		}

		uncertain, err := Reason(context.Background(), ReasoningRequest{
			RootCID: "experiment:uncertain-route",
			Facts: []ReasoningFact{
				{Statement: Statement{"warehouse-x", "supplies", "hub-y"}, Value: per.ZyrionIndeterminate, EvidenceCIDs: []string{"evidence:unknown-route"}},
				{Statement: Statement{"hub-y", "supplies", "warehouse-z"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"evidence:known-route"}},
			},
			Rules: []InferenceRule{{
				ID: "transitive-supply",
				Premises: []Pattern{
					{Subject: "$origin", Predicate: "supplies", Object: "$middle"},
					{Subject: "$middle", Predicate: "supplies", Object: "$destination"},
				},
				Conclusion: Pattern{Subject: "$origin", Predicate: "supplies", Object: "$destination"},
			}},
			Options: ReasoningOptions{MaxRounds: 4, MaxDerivations: 20, MaxEvaluations: 100},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !hasFact(uncertain.Facts, "warehouse-x", "supplies", "warehouse-z", per.ZyrionIndeterminate) {
			t.Fatal("unknown route was incorrectly promoted to a true relation")
		}
	})

	t.Run("three-dimensional validation", func(t *testing.T) {
		makeAssessments := func(external per.ZyrionValue) []DimensionAssessment {
			return []DimensionAssessment{
				{Dimension: DimensionInternal, Value: per.ZyrionTrue, Context: "declared contract", Rationale: "the candidate satisfies its internal contract", EvidenceCIDs: []string{"evidence:internal"}},
				{Dimension: DimensionRelational, Value: per.ZyrionTrue, Context: "declared dependencies", Rationale: "the candidate composes the declared capabilities", EvidenceCIDs: []string{"evidence:relational"}},
				{Dimension: DimensionExternal, Value: external, Context: "field validation", Rationale: "external validation is assessed independently", EvidenceCIDs: []string{"evidence:external"}},
			}
		}
		accepted, err := UnifyValidation(makeAssessments(per.ZyrionTrue))
		if err != nil {
			t.Fatal(err)
		}
		if accepted.Value != per.ZyrionTrue || accepted.Decision != DecisionAccept {
			t.Fatalf("three defined positive dimensions should accept within scope: %+v", accepted)
		}
		uncertain, err := UnifyValidation(makeAssessments(per.ZyrionIndeterminate))
		if err != nil {
			t.Fatal(err)
		}
		if uncertain.Value != per.ZyrionIndeterminate || uncertain.Decision != DecisionGatherEvidence {
			t.Fatalf("missing external certainty must remain indeterminate: %+v", uncertain)
		}
	})

	t.Run("bounded capability composition", func(t *testing.T) {
		request, entity := generatorRequest(t)
		request.NeedAssessments[1].Failure = FailureStructuralInsufficiency
		before := entity.Snapshot().Version
		candidate, err := GenerateCandidate(request)
		if err != nil {
			t.Fatal(err)
		}
		if !candidate.Eligible || candidate.Validation.Decision != DecisionAccept {
			t.Fatalf("fully assessed composed capability should be eligible: %+v", candidate)
		}
		if len(candidate.Sources) != 2 || candidate.ParentRootCID != entity.Identity().RootCID ||
			candidate.ParentVersion != before || entity.Snapshot().Version != before {
			t.Fatalf("candidate lost source scope or mutated its parent entity: %+v", candidate)
		}
	})
}
