package arkea

import (
	"context"
	"path/filepath"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestPersistentAgentStateSurvivesPERStoreReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "persistent-agent")
	store, err := per.OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	entity, err := per.NewEntity(intellectualTestConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	state := PersistentAgentState{
		SchemaVersion: AgentStateSchemaVersion,
		RootCID:       entity.Identity().RootCID,
		Goals: []AgentGoal{
			{ID: "mission", Description: "maintain verified network coverage", Priority: 10, Status: AgentGoalActive},
			{ID: "inspect", ParentID: "mission", Description: "inspect new observations", Priority: 5, Status: AgentGoalActive},
		},
		Capabilities:  []AgentCapability{{ID: "observe", Description: "inspect committed observations"}},
		DecisionCount: 1,
	}
	decision, err := PlanNextAgentAction(ctx, fixedAgentPolicy{{
		ID: "inspect-next", GoalID: "inspect", CapabilityID: "observe", Kind: "inspect",
		Rationale: "The subgoal has not yet been evaluated.", Priority: 5, Cost: 1,
	}}, AgentContext{
		RootCID: state.RootCID, Version: 0, Goals: state.Goals, Capabilities: state.Capabilities,
		Budget: AgentBudget{MaxProposals: 4, MaxActionCost: 5, MaxGoalDepth: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	state.LastDecision = &decision
	if err := CommitPersistentAgentState(ctx, entity, "arkea-owner", "arkea:agent:write", 0, state); err != nil {
		t.Fatal(err)
	}
	if entity.Snapshot().Version != 1 || len(entity.History()) != 1 {
		t.Fatalf("unexpected version/history: %d/%d", entity.Snapshot().Version, len(entity.History()))
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := per.OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	recovered, err := per.RecoverEntity(ctx, intellectualTestConfig(reopened))
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadPersistentAgentState(recovered)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.RootCID != state.RootCID || loaded.DecisionCount != 1 ||
		len(loaded.Goals) != 2 || loaded.LastDecision == nil ||
		loaded.LastDecision.Proposal.ID != "inspect-next" {
		t.Fatalf("agent state changed across recovery: %+v", loaded)
	}
	if recovered.Snapshot().Version != 1 || len(recovered.History()) != 1 {
		t.Fatalf("recovery version/history=%d/%d", recovered.Snapshot().Version, len(recovered.History()))
	}
}

func TestPersistentAgentCommitRejectsDecisionFromDifferentVersion(t *testing.T) {
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "stale-agent-decision"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entity, err := per.NewEntity(intellectualTestConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	decision := AgentDecision{
		RootCID: entity.Identity().RootCID, ObservedVersion: 0,
		Proposal: proposal("stale", "observe", 1, 1),
	}
	state := PersistentAgentState{
		SchemaVersion: AgentStateSchemaVersion,
		RootCID:       entity.Identity().RootCID,
		Goals:         []AgentGoal{{ID: "g1", Description: "inspect", Status: AgentGoalActive}},
		Capabilities:  []AgentCapability{{ID: "observe", Description: "inspect observations"}},
		LastDecision:  &decision,
	}
	if err := CommitPersistentAgentState(context.Background(), entity, "arkea-owner", "arkea:agent:write", 1, state); err == nil {
		t.Fatal("decision planned against version 0 was committed as version 1")
	}
	if entity.Snapshot().Version != 0 || len(entity.History()) != 0 {
		t.Fatal("stale decision changed PER state")
	}
}
