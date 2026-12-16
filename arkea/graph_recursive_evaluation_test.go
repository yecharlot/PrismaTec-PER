package arkea

import (
	"context"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func recursiveAssessmentMap(plan GraphRecursiveDecompositionPlan, candidateValue per.ZyrionValue) map[string]GraphRecursiveCandidateAssessments {
	result := make(map[string]GraphRecursiveCandidateAssessments)
	var visit func(*GraphRecursiveDecompositionNode)
	visit = func(node *GraphRecursiveDecompositionNode) {
		if node == nil {
			return
		}
		if node.Proposal != nil {
			candidate := generatorAssessments(per.ZyrionTrue, candidateValue, per.ZyrionTrue)
			if candidateValue == per.ZyrionFalse {
				candidate[1].Failure = FailureCorrectable
			}
			need := generatorAssessments(per.ZyrionTrue, per.ZyrionFalse, per.ZyrionTrue)
			need[1].Failure = FailureStructuralInsufficiency
			result[node.Need.ID] = GraphRecursiveCandidateAssessments{Need: need, Candidate: candidate}
		}
		for _, child := range node.Children {
			visit(child)
		}
	}
	visit(plan.Root)
	return result
}

func TestEvaluateGraphRecursiveCandidatesPreservesMissingAssessments(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	plan, err := PlanGraphRecursiveDecompositions(
		context.Background(), graph, need, per.RootCID("root:agent"), 9,
		GraphRecursiveDecompositionOptions{MaxDepth: 3, MaxNodes: 16, MaxCandidatesPerNeed: 16},
	)
	if err != nil {
		t.Fatal(err)
	}
	evaluation, err := EvaluateGraphRecursiveCandidates(plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	if evaluation.Aggregate.Value != per.ZyrionIndeterminate || evaluation.Aggregate.Decision != DecisionGatherEvidence {
		t.Fatalf("missing assessments were treated as proof: %+v", evaluation.Aggregate)
	}
	for _, entry := range evaluation.Entries {
		if entry.Candidate != nil || entry.Value != per.ZyrionIndeterminate {
			t.Fatalf("missing assessments produced a candidate: %+v", entry)
		}
	}
}

func TestEvaluateGraphRecursiveCandidatesUsesIndependentEvidenceAndThreeDimensions(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	plan, err := PlanGraphRecursiveDecompositions(
		context.Background(), graph, need, per.RootCID("root:agent"), 9,
		GraphRecursiveDecompositionOptions{MaxDepth: 3, MaxNodes: 16, MaxCandidatesPerNeed: 16},
	)
	if err != nil {
		t.Fatal(err)
	}
	evaluation, err := EvaluateGraphRecursiveCandidates(plan, recursiveAssessmentMap(plan, per.ZyrionTrue))
	if err != nil {
		t.Fatal(err)
	}
	if evaluation.Aggregate.Value != per.ZyrionIndeterminate {
		t.Fatalf("unresolved graph frontier was incorrectly accepted: %+v", evaluation.Aggregate)
	}
	generated := 0
	for _, entry := range evaluation.Entries {
		if entry.Candidate != nil {
			generated++
			if !entry.Candidate.Eligible || len(entry.Candidate.Validation.Assessments) != 3 {
				t.Fatalf("candidate was not independently validated in all dimensions: %+v", entry)
			}
		}
	}
	if generated == 0 {
		t.Fatalf("no graph-derived candidates were evaluated: %+v", evaluation)
	}
}

func TestEvaluateGraphRecursiveCandidatesRejectsContradictedComposition(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	plan, err := PlanGraphRecursiveDecompositions(
		context.Background(), graph, need, per.RootCID("root:agent"), 9,
		GraphRecursiveDecompositionOptions{MaxDepth: 2, MaxNodes: 8, MaxCandidatesPerNeed: 16},
	)
	if err != nil {
		t.Fatal(err)
	}
	evaluation, err := EvaluateGraphRecursiveCandidates(plan, recursiveAssessmentMap(plan, per.ZyrionFalse))
	if err != nil {
		t.Fatal(err)
	}
	if evaluation.Aggregate.Value != per.ZyrionFalse || evaluation.Aggregate.Decision != DecisionCorrect {
		t.Fatalf("contradiction was not preserved over other results: %+v", evaluation.Aggregate)
	}
}
