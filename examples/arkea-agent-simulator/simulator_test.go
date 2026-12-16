package main

import (
	"context"
	"path/filepath"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestPersistentAgentsDeriveAndPreserveContradiction(t *testing.T) {
	w, err := newWorld(filepath.Join(t.TempDir(), "per"))
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()

	report, err := w.runScenario(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !report.Complete || len(report.Agents) != 4 {
		t.Fatalf("scenario incomplete: %+v", report)
	}
	if len(report.Contradictions) != 1 {
		t.Fatalf("critic counterevidence was not retained as a contradiction: %+v", report.Contradictions)
	}
	if len(report.Derived) != 1 || report.Derived[0].Value != per.ZyrionIndeterminate {
		t.Fatalf("contradictory conclusion was not preserved as Indeterminate: %+v", report.Derived)
	}
	if report.Validation.Decision != "GATHER_EVIDENCE" || report.Validation.Value != per.ZyrionIndeterminate.String() {
		t.Fatalf("conflicting synthetic evidence should require further validation: %+v", report.Validation)
	}
	roots := make(map[string]bool)
	for _, item := range report.Agents {
		if roots[item.RootCID] {
			t.Fatalf("agents share a conceptual identity: %s", item.RootCID)
		}
		roots[item.RootCID] = true
		if item.Version == 0 || item.HistoryLength == 0 || item.GraphObjects == 0 {
			t.Fatalf("agent did not persist its own evolution: %+v", item)
		}
	}
}

func TestAgentRecoveryPreservesRootStateAndGraph(t *testing.T) {
	path := filepath.Join(t.TempDir(), "per")
	w, err := newWorld(path)
	if err != nil {
		t.Fatal(err)
	}
	before, err := w.runScenario(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	versions := make(map[string]uint64)
	roots := make(map[string]string)
	history := make(map[string]int)
	for _, item := range before.Agents {
		versions[item.ID], roots[item.ID], history[item.ID] = item.Version, item.RootCID, item.HistoryLength
	}
	if err := w.close(); err != nil {
		t.Fatal(err)
	}

	recovered, err := newWorld(path)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.close()
	after := recovered.report(context.Background(), nil, nil, true)
	if !after.Complete {
		t.Fatal("scenario completion state was not recovered")
	}
	for _, item := range after.Agents {
		if item.RootCID != roots[item.ID] || item.Version != versions[item.ID] || item.HistoryLength != history[item.ID] {
			t.Fatalf("agent continuity changed across restart: before=%+v after=%+v", before.Agents, item)
		}
		if item.GraphObjects == 0 {
			t.Fatalf("agent graph was not recovered: %+v", item)
		}
	}
}

func TestRecoveredScenarioDoesNotDuplicateEvolution(t *testing.T) {
	path := filepath.Join(t.TempDir(), "per")
	w, err := newWorld(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.runScenario(context.Background()); err != nil {
		t.Fatal(err)
	}
	recovered, err := w.restart()
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.close()
	before := recovered.agents["synthesizer"].entity.Snapshot().Version
	if _, err := recovered.runScenario(context.Background()); err != nil {
		t.Fatal(err)
	}
	after := recovered.agents["synthesizer"].entity.Snapshot().Version
	if before != after {
		t.Fatalf("replayed completed scenario changed PER version: before=%d after=%d", before, after)
	}
}

func TestAgentCannotCommitAnotherAgentsEntity(t *testing.T) {
	w, err := newWorld(filepath.Join(t.TempDir(), "per"))
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	scout := w.agents["scout"]
	snapshot := scout.entity.Snapshot()
	_, err = scout.entity.RequestTransition(context.Background(), per.TransitionRequest{
		ID: "unauthorized-cross-agent", ActorID: "agent:critic", Capability: agentCapability,
		ExpectedVersion: snapshot.Version, Operation: stateOperation{values: map[string]string{"agent.status": "hijacked"}},
	})
	if err != per.ErrUnauthorized {
		t.Fatalf("another agent obtained commit authority: %v", err)
	}
	if scout.entity.Snapshot().Version != snapshot.Version {
		t.Fatal("unauthorized proposal changed agent state")
	}
}
