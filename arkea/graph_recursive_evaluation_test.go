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


func graphCompositionContractsForPlan(t *testing.T, plan GraphRecursiveDecompositionPlan) map[string]GraphCompositionContract {
	t.Helper()
	contracts := make(map[string]GraphCompositionContract)
	var visit func(*GraphRecursiveDecompositionNode)
	visit = func(node *GraphRecursiveDecompositionNode) {
		if node == nil {
			return
		}
		if node.Proposal != nil {
			firstID := node.Proposal.Components[0].Capability.ID
			secondID := node.Proposal.Components[1].Capability.ID
			contract, err := GraphCompositionContractFromProposal(
				*node.Proposal,
				[]GraphCompositionPort{{ID: "input", DataType: "record", Required: true}},
				[]GraphCompositionPort{{ID: "output", DataType: "record", Required: true}},
				[]GraphCompositionBinding{
					{FromPortID: "input", ToCapabilityID: firstID, ToPortID: "input"},
					{FromCapabilityID: firstID, FromPortID: "output", ToCapabilityID: secondID, ToPortID: "input"},
					{FromCapabilityID: secondID, FromPortID: "output", ToPortID: "output"},
				},
				[]string{"privacy"}, []string{"privacy"},
			)
			if err != nil {
				t.Fatalf("build typed composition contract: %v", err)
			}
			contracts[node.Need.ID] = contract
		}
		for _, child := range node.Children {
			visit(child)
		}
	}
	visit(plan.Root)
	return contracts
}

func TestEvaluateGraphRecursiveCandidatesRequiresCompositionContract(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	plan, err := PlanGraphRecursiveDecompositions(
		context.Background(), graph, need, per.RootCID("root:agent"), 9,
		GraphRecursiveDecompositionOptions{MaxDepth: 2, MaxNodes: 8, MaxCandidatesPerNeed: 16},
	)
	if err != nil {
		t.Fatal(err)
	}
	evaluation, err := EvaluateGraphRecursiveCandidatesWithComposition(
		plan, recursiveAssessmentMap(plan, per.ZyrionTrue), nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if evaluation.Aggregate.Value != per.ZyrionIndeterminate {
		t.Fatalf("missing composition contracts were accepted: %+v", evaluation.Aggregate)
	}
	for _, entry := range evaluation.Entries {
		if entry.Candidate != nil && entry.Composition == nil {
			t.Fatalf("candidate was generated without a composition contract: %+v", entry)
		}
	}
}

func TestEvaluateGraphRecursiveCandidatesAppliesTypedCompositionGate(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	plan, err := PlanGraphRecursiveDecompositions(
		context.Background(), graph, need, per.RootCID("root:agent"), 9,
		GraphRecursiveDecompositionOptions{MaxDepth: 1, MaxNodes: 8, MaxCandidatesPerNeed: 16},
	)
	if err != nil {
		t.Fatal(err)
	}
	contracts := graphCompositionContractsForPlan(t, plan)
	evaluation, err := EvaluateGraphRecursiveCandidatesWithComposition(
		plan, recursiveAssessmentMap(plan, per.ZyrionTrue), contracts,
	)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range evaluation.Entries {
		if entry.Composition != nil {
			found = true
			if entry.Composition.Value != per.ZyrionTrue || !entry.Composition.Complete {
				t.Fatalf("valid structural composition did not pass its gate: %+v", entry.Composition)
			}
			if entry.Candidate == nil || !entry.Candidate.Eligible {
				t.Fatalf("independently assessed candidate did not pass after structural gate: %+v", entry)
			}
		}
	}
	if !found {
		t.Fatal("plan had no proposal to evaluate")
	}
	if evaluation.Aggregate.Value != per.ZyrionIndeterminate {
		t.Fatalf("unresolved recursive frontier should keep aggregate indeterminate: %+v", evaluation.Aggregate)
	}
}


func TestEvaluateGraphRecursiveCandidatesRequiresSemanticEvidenceAfterStructuralPass(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	plan, err := PlanGraphRecursiveDecompositions(
		context.Background(), graph, need, per.RootCID("root:agent"), 9,
		GraphRecursiveDecompositionOptions{MaxDepth: 1, MaxNodes: 8, MaxCandidatesPerNeed: 16},
	)
	if err != nil {
		t.Fatal(err)
	}
	evaluation, err := EvaluateGraphRecursiveCandidatesWithComposition(
		plan, nil, graphCompositionContractsForPlan(t, plan),
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range evaluation.Entries {
		if entry.Composition != nil && entry.Composition.Value == per.ZyrionTrue {
			if entry.Candidate != nil || entry.Value != per.ZyrionIndeterminate || entry.Decision != DecisionGatherEvidence {
				t.Fatalf("structural pass was mistaken for semantic validation: %+v", entry)
			}
		}
	}
	if evaluation.Aggregate.Value != per.ZyrionIndeterminate {
		t.Fatalf("missing semantic evidence did not keep the aggregate indeterminate: %+v", evaluation.Aggregate)
	}
}
