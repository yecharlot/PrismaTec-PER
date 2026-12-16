package arkea

import (
	"context"
	"reflect"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type fixedAgentPolicy []AgentActionProposal

func (p fixedAgentPolicy) Propose(context.Context, AgentContext) ([]AgentActionProposal, error) {
	return append([]AgentActionProposal(nil), p...), nil
}

func baseAgentContext() AgentContext {
	return AgentContext{
		RootCID: per.RootCID("agent:test"),
		Goals:   []AgentGoal{{ID: "g1", Description: "complete task", Status: AgentGoalActive}},
		Capabilities: []AgentCapability{
			{ID: "read", Description: "read observations"},
			{ID: "write", Description: "commit bounded update"},
		},
		Budget: AgentBudget{MaxProposals: 8, MaxActionCost: 10, MaxGoalDepth: 4},
	}
}

func proposal(id, capability string, priority int, cost uint32) AgentActionProposal {
	return AgentActionProposal{
		ID: id, GoalID: "g1", CapabilityID: capability, Kind: "inspect",
		Rationale: "The action addresses the active goal.", Priority: priority, Cost: cost,
	}
}

func TestPlanNextAgentActionSelectsDeterministically(t *testing.T) {
	input := baseAgentContext()
	decision, err := PlanNextAgentAction(context.Background(), fixedAgentPolicy{
		proposal("z", "read", 4, 2), proposal("b", "write", 4, 3), proposal("a", "read", 4, 2),
	}, input)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Proposal.ID != "a" || decision.Alternatives != 2 {
		t.Fatalf("unexpected decision: %+v", decision)
	}
	if decision.RootCID != input.RootCID || decision.ObservedVersion != input.Version {
		t.Fatal("identity/version binding lost")
	}
}

func TestPlanNextAgentActionFiltersUnavailableAndOverBudget(t *testing.T) {
	input := baseAgentContext()
	decision, err := PlanNextAgentAction(context.Background(), fixedAgentPolicy{
		proposal("missing", "network", 99, 1), proposal("expensive", "write", 98, 11), proposal("valid", "read", 1, 1),
	}, input)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Proposal.ID != "valid" {
		t.Fatalf("selected ineligible proposal: %+v", decision)
	}
}

func TestPlanNextAgentActionRejectsClosedGoal(t *testing.T) {
	input := baseAgentContext()
	input.Goals[0].Status = AgentGoalSatisfied
	if _, err := PlanNextAgentAction(context.Background(), fixedAgentPolicy{proposal("a", "read", 1, 1)}, input); err == nil {
		t.Fatal("expected no eligible action")
	}
}

func TestPlanNextAgentActionRejectsGoalCycleAndDepth(t *testing.T) {
	input := baseAgentContext()
	input.Goals = []AgentGoal{
		{ID: "a", ParentID: "b", Description: "a", Status: AgentGoalActive},
		{ID: "b", ParentID: "a", Description: "b", Status: AgentGoalActive},
	}
	if _, err := PlanNextAgentAction(context.Background(), fixedAgentPolicy{}, input); err == nil {
		t.Fatal("expected cycle rejection")
	}
	input.Goals = []AgentGoal{
		{ID: "a", Description: "a", Status: AgentGoalActive},
		{ID: "b", ParentID: "a", Description: "b", Status: AgentGoalActive},
		{ID: "c", ParentID: "b", Description: "c", Status: AgentGoalActive},
	}
	input.Budget.MaxGoalDepth = 2
	if _, err := PlanNextAgentAction(context.Background(), fixedAgentPolicy{}, input); err == nil {
		t.Fatal("expected depth rejection")
	}
}

func TestPlanNextAgentActionRejectsMalformedAndExcessiveOutput(t *testing.T) {
	input := baseAgentContext()
	bad := proposal("a", "read", 1, 1)
	bad.Rationale = " "
	if _, err := PlanNextAgentAction(context.Background(), fixedAgentPolicy{bad}, input); err == nil {
		t.Fatal("expected malformed proposal rejection")
	}
	many := make([]AgentActionProposal, 9)
	for i := range many {
		many[i] = proposal(string(rune('a'+i)), "read", 1, 1)
	}
	if _, err := PlanNextAgentAction(context.Background(), fixedAgentPolicy(many), input); err == nil {
		t.Fatal("expected proposal budget rejection")
	}
}

func TestPlanNextAgentActionDoesNotMutateCallerContext(t *testing.T) {
	input := baseAgentContext()
	original := input.Goals[0]
	if _, err := PlanNextAgentAction(context.Background(), fixedAgentPolicy{proposal("a", "read", 1, 1)}, input); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(input.Goals[0], original) {
		t.Fatal("policy evaluation mutated caller goal slice")
	}
}
