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

func TestPlanRecursiveAbstractionsBuildsDeterministicCandidateTree(t *testing.T) {
	root := RecursiveAbstractionNode{
		Request: recursiveGeneratorRequest(t, "root-need", "root-capability"),
		Children: []RecursiveAbstractionNode{
			{Request: recursiveGeneratorRequest(t, "z-child", "z-capability")},
			{Request: recursiveGeneratorRequest(t, "a-child", "a-capability")},
		},
	}
	plan, err := PlanRecursiveAbstractions(context.Background(), root, RecursiveAbstractionOptions{MaxDepth: 4, MaxNodes: 8})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Entries) != 3 || plan.Truncated {
		t.Fatalf("unexpected recursive plan: %+v", plan)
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
	if plan.Entries[0].Candidate.Eligible || plan.Entries[0].Candidate.Validation.Value != per.ZyrionIndeterminate {
		t.Fatalf("recursive planner erased uncertainty: %+v", plan.Entries[0].Candidate)
	}
}

func TestPlanRecursiveAbstractionsRejectsDuplicateNeedIDs(t *testing.T) {
	request := recursiveGeneratorRequest(t, "duplicate", "capability-one")
	root := RecursiveAbstractionNode{
		Request: request,
		Children: []RecursiveAbstractionNode{
			{Request: recursiveGeneratorRequest(t, "duplicate", "capability-two")},
		},
	}
	if _, err := PlanRecursiveAbstractions(context.Background(), root, RecursiveAbstractionOptions{MaxDepth: 4, MaxNodes: 8}); err == nil {
		t.Fatal("recursive planner accepted duplicate need IDs")
	}
}

func TestPlanRecursiveAbstractionsDefersWorkAtExplicitBounds(t *testing.T) {
	root := RecursiveAbstractionNode{
		Request: recursiveGeneratorRequest(t, "root", "root-capability"),
		Children: []RecursiveAbstractionNode{
			{
				Request: recursiveGeneratorRequest(t, "child", "child-capability"),
				Children: []RecursiveAbstractionNode{
					{Request: recursiveGeneratorRequest(t, "grandchild", "grandchild-capability")},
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
}

func TestPlanRecursiveAbstractionsRejectsMixedPERSnapshots(t *testing.T) {
	root := RecursiveAbstractionNode{
		Request: recursiveGeneratorRequest(t, "root", "root-capability"),
		Children: []RecursiveAbstractionNode{
			{Request: recursiveGeneratorRequest(t, "child", "child-capability")},
		},
	}
	root.Children[0].Request.ParentVersion++
	if _, err := PlanRecursiveAbstractions(context.Background(), root, RecursiveAbstractionOptions{MaxDepth: 4, MaxNodes: 8}); err == nil {
		t.Fatal("recursive planner accepted candidates from different PER snapshots")
	}
}
