package arkea

import (
	"context"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestPlanGraphRecursiveDecompositionsExpandsAndStopsAtEvidenceFrontier(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	plan, err := PlanGraphRecursiveDecompositions(
		context.Background(), graph, need, per.RootCID("root:agent"), 9,
		GraphRecursiveDecompositionOptions{MaxDepth: 3, MaxNodes: 16, MaxCandidatesPerNeed: 16},
	)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Root == nil || plan.Root.Proposal == nil || len(plan.Root.Children) != 2 {
		t.Fatalf("root decomposition was not discovered: %+v", plan.Root)
	}
	if plan.EvaluatedNodes < 3 {
		t.Fatalf("recursive search did not expand child needs: %+v", plan)
	}
	if plan.ParentRootCID != "root:agent" || plan.ParentVersion != 9 {
		t.Fatalf("plan lost PER snapshot binding: %+v", plan)
	}
	if len(plan.UnresolvedNeedIDs) == 0 {
		t.Fatalf("unresolved semantic frontier was hidden: %+v", plan)
	}
	if plan.Truncated {
		t.Fatalf("small evidence frontier should terminate without budget truncation: %+v", plan)
	}
}

func TestPlanGraphRecursiveDecompositionsDoesNotReuseSiblingSources(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	plan, err := PlanGraphRecursiveDecompositions(
		context.Background(), graph, need, per.RootCID("root:agent"), 9,
		GraphRecursiveDecompositionOptions{MaxDepth: 3, MaxNodes: 16, MaxCandidatesPerNeed: 16},
	)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Root == nil || plan.Root.Proposal == nil {
		t.Fatalf("root proposal was not discovered: %+v", plan.Root)
	}
	parentSources := make(map[string]struct{}, len(plan.Root.Proposal.Components))
	for _, component := range plan.Root.Proposal.Components {
		parentSources[component.abstractionKey()] = struct{}{}
	}
	var inspect func(*GraphRecursiveDecompositionNode)
	inspect = func(node *GraphRecursiveDecompositionNode) {
		if node == nil {
			return
		}
		if node.Proposal != nil {
			for _, component := range node.Proposal.Components {
				if _, reused := parentSources[component.abstractionKey()]; reused {
					t.Errorf("recursive child reused a source already selected by its parent: %s", component.abstractionKey())
				}
			}
		}
		for _, child := range node.Children {
			inspect(child)
		}
	}
	for _, child := range plan.Root.Children {
		inspect(child)
	}
}

func TestPlanGraphRecursiveDecompositionsEnforcesNodeBudget(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	plan, err := PlanGraphRecursiveDecompositions(
		context.Background(), graph, need, per.RootCID("root:agent"), 9,
		GraphRecursiveDecompositionOptions{MaxDepth: 8, MaxNodes: 2, MaxCandidatesPerNeed: 16},
	)
	if err != nil {
		t.Fatal(err)
	}
	if plan.EvaluatedNodes != 2 || !plan.Truncated || len(plan.DeferredNeedIDs) == 0 {
		t.Fatalf("node budget was not enforced and reported: %+v", plan)
	}
}

func TestPlanGraphRecursiveDecompositionsHonorsCancellation(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := PlanGraphRecursiveDecompositions(
		ctx, graph, need, per.RootCID("root:agent"), 9,
		GraphRecursiveDecompositionOptions{MaxDepth: 3, MaxNodes: 8, MaxCandidatesPerNeed: 8},
	); err == nil {
		t.Fatal("recursive graph search ignored cancellation")
	}
}

func TestPlanGraphRecursiveDecompositionsRejectsInvalidBudgets(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	if _, err := PlanGraphRecursiveDecompositions(
		context.Background(), graph, need, per.RootCID("root:agent"), 9,
		GraphRecursiveDecompositionOptions{MaxDepth: maxGraphRecursiveDepth + 1, MaxNodes: 8, MaxCandidatesPerNeed: 8},
	); err == nil {
		t.Fatal("oversized recursive depth was accepted")
	}
}
