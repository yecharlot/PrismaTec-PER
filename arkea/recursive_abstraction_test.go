package arkea

import (
	"context"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func recursiveGeneratorRequest(t *testing.T, id, capabilityID string) CandidateRequest {
	t.Helper()
	request, _ := generatorRequest(t)
	request.Need.ID = id
	request.Need.RequiredCapabilityID = capabilityID
	request.ProposedCapability.ID = capabilityID
	request.NeedAssessments[1].Failure = FailureStructuralInsufficiency
	return request
}

func recursiveChildRequest(parent CandidateRequest, id, capabilityID string) CandidateRequest {
	child := parent
	child.Need = cloneNeed(parent.Need)
	child.Need.ID = id
	child.Need.RequiredCapabilityID = capabilityID
	child.ProposedCapability = parent.ProposedCapability
	child.ProposedCapability.ID = capabilityID
	child.NeedAssessments = append([]DimensionAssessment(nil), parent.NeedAssessments...)
	child.CandidateAssessments = append([]DimensionAssessment(nil), parent.CandidateAssessments...)
	for i := range child.NeedAssessments {
		child.NeedAssessments[i].EvidenceCIDs = append([]string(nil), parent.NeedAssessments[i].EvidenceCIDs...)
	}
	for i := range child.CandidateAssessments {
		child.CandidateAssessments[i].EvidenceCIDs = append([]string(nil), parent.CandidateAssessments[i].EvidenceCIDs...)
	}
	return child
}

func TestPlanRecursiveAbstractionsBuildsDeterministicCandidateTree(t *testing.T) {
	rootRequest := recursiveGeneratorRequest(t, "root-need", "root-capability")
	root := RecursiveAbstractionNode{
		Request: rootRequest,
		Children: []RecursiveAbstractionNode{
			{Request: recursiveChildRequest(rootRequest, "z-child", "z-capability")},
			{Request: recursiveChildRequest(rootRequest, "a-child", "a-capability")},
		},
	}
	plan, err := PlanRecursiveAbstractions(context.Background(), root, RecursiveAbstractionOptions{MaxDepth: 4, MaxNodes: 8})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Entries) != 3 || plan.Truncated {
		t.Fatalf("unexpected recursive plan: %+v", plan)
	}
	if plan.Aggregate.Value != per.ZyrionTrue || plan.Aggregate.Decision != DecisionAccept || plan.Aggregate.EligibleCandidates != 3 {
		t.Fatalf("complete recursive plan was not accepted: %+v", plan.Aggregate)
	}
	if plan.Entries[0].NeedID != "root-need" || plan.Entries[0].ParentCandidateID != "" {
		t.Fatalf("root lineage is invalid: %+v", plan.Entries[0])
	}
	if plan.Entries[1].NeedID != "a-child" || plan.Entries[2].NeedID != "z-child" {
		t.Fatalf("children were not ordered deterministically: %+v", plan.Entries)
	}
	for _, entry := range plan.Entries[1:] {
		if entry.ParentNeedID != "root-need" || entry.ParentCandidateID != plan.Entries[0].Candidate.CandidateID {
			t.Fatalf("child lost its decomposition lineage: %+v", entry)
		}
		if !entry.Candidate.Eligible {
			t.Fatalf("fully assessed candidate was not eligible: %+v", entry.Candidate)
		}
	}
}

func TestPlanRecursiveAbstractionsPreservesIndeterminateCandidate(t *testing.T) {
	request := recursiveGeneratorRequest(t, "uncertain-need", "uncertain-capability")
	request.CandidateAssessments = generatorAssessments(per.ZyrionTrue, per.ZyrionIndeterminate, per.ZyrionTrue)
	plan, err := PlanRecursiveAbstractions(context.Background(), RecursiveAbstractionNode{Request: request}, RecursiveAbstractionOptions{MaxDepth: 2, MaxNodes: 2})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Aggregate.Value != per.ZyrionIndeterminate || plan.Aggregate.Decision != DecisionGatherEvidence {
		t.Fatalf("aggregate incorrectly accepted an indeterminate child: %+v", plan.Aggregate)
	}
	if plan.Entries[0].Candidate.Eligible || plan.Entries[0].Candidate.Validation.Value != per.ZyrionIndeterminate {
		t.Fatalf("recursive planner erased uncertainty: %+v", plan.Entries[0].Candidate)
	}
}

func TestPlanRecursiveAbstractionsRejectsDuplicateNeedIDs(t *testing.T) {
	rootRequest := recursiveGeneratorRequest(t, "duplicate", "capability-one")
	root := RecursiveAbstractionNode{
		Request: rootRequest,
		Children: []RecursiveAbstractionNode{
			{Request: recursiveChildRequest(rootRequest, "duplicate", "capability-two")},
		},
	}
	if _, err := PlanRecursiveAbstractions(context.Background(), root, RecursiveAbstractionOptions{MaxDepth: 4, MaxNodes: 8}); err == nil {
		t.Fatal("recursive planner accepted duplicate need IDs")
	}
}

func TestPlanRecursiveAbstractionsDefersWorkAtExplicitBounds(t *testing.T) {
	rootRequest := recursiveGeneratorRequest(t, "root", "root-capability")
	childRequest := recursiveChildRequest(rootRequest, "child", "child-capability")
	root := RecursiveAbstractionNode{
		Request: rootRequest,
		Children: []RecursiveAbstractionNode{
			{
				Request: childRequest,
				Children: []RecursiveAbstractionNode{
					{Request: recursiveChildRequest(rootRequest, "grandchild", "grandchild-capability")},
				},
			},
		},
	}
	plan, err := PlanRecursiveAbstractions(context.Background(), root, RecursiveAbstractionOptions{MaxDepth: 1, MaxNodes: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Entries) != 1 || !plan.Truncated || plan.DeferredNodes != 2 {
		t.Fatalf("resource bounds were not explicit: %+v", plan)
	}
	if plan.Aggregate.Value != per.ZyrionIndeterminate || plan.Aggregate.Decision != DecisionGatherEvidence {
		t.Fatalf("truncated recursive plan was accepted: %+v", plan.Aggregate)
	}
}

func TestPlanRecursiveAbstractionsRejectsMixedPERSnapshots(t *testing.T) {
	rootRequest := recursiveGeneratorRequest(t, "root", "root-capability")
	childRequest := recursiveChildRequest(rootRequest, "child", "child-capability")
	childRequest.ParentVersion++
	root := RecursiveAbstractionNode{
		Request:  rootRequest,
		Children: []RecursiveAbstractionNode{{Request: childRequest}},
	}
	if _, err := PlanRecursiveAbstractions(context.Background(), root, RecursiveAbstractionOptions{MaxDepth: 4, MaxNodes: 8}); err == nil {
		t.Fatal("recursive planner accepted candidates from different PER snapshots")
	}
}

func TestPlanRecursiveAbstractionsHonorsCancellation(t *testing.T) {
	request := recursiveGeneratorRequest(t, "cancelled", "cancelled-capability")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := PlanRecursiveAbstractions(ctx, RecursiveAbstractionNode{Request: request}, RecursiveAbstractionOptions{MaxDepth: 2, MaxNodes: 2}); err == nil {
		t.Fatal("recursive planner ignored context cancellation")
	}
}

func TestPlanRecursiveAbstractionsRejectsAggregateContradiction(t *testing.T) {
	request := recursiveGeneratorRequest(t, "contradicted", "contradicted-capability")
	request.CandidateAssessments = generatorAssessments(per.ZyrionTrue, per.ZyrionFalse, per.ZyrionTrue)
	request.CandidateAssessments[1].Failure = FailureCorrectable
	plan, err := PlanRecursiveAbstractions(context.Background(), RecursiveAbstractionNode{Request: request}, RecursiveAbstractionOptions{MaxDepth: 2, MaxNodes: 2})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Aggregate.Value != per.ZyrionFalse || plan.Aggregate.Decision != DecisionCorrect {
		t.Fatalf("aggregate contradiction was not preserved: %+v", plan.Aggregate)
	}
}
