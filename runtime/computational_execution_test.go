package per

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func testComputationalExecution(model ComputationalModel) ComputationalExecution {
	neurons := make([]ComputationalNeuronState, 0, len(model.Nodes))
	for _, node := range model.Nodes {
		neurons = append(neurons, ComputationalNeuronState{
			NodeID: node.ID, MembranePotential: 0.1, Threshold: 1, LeakRate: 0.05,
		})
	}
	synapses := make([]ComputationalSynapseState, 0, len(model.Synapses))
	for _, synapse := range model.Synapses {
		synapses = append(synapses, ComputationalSynapseState{SynapseID: synapse.ID})
	}
	execution, err := SealComputationalExecution(ComputationalExecution{
		SchemaVersion: ComputationalExecutionSchemaVersion,
		ID:            "run-001", Revision: 1, Step: 0, Status: ExecutionRunning,
		Neurons: neurons, Synapses: synapses,
	}, model)
	if err != nil {
		panic(err)
	}
	return execution
}

func TestComputationalExecutionPinsTopologyAndCanonicalizesState(t *testing.T) {
	model := testComputationalModel()
	execution := testComputationalExecution(model)
	reordered, err := SealComputationalExecution(ComputationalExecution{
		SchemaVersion: ComputationalExecutionSchemaVersion,
		ID:            execution.ID, Revision: 1, Step: 0, Status: ExecutionRunning,
		Neurons:  []ComputationalNeuronState{execution.Neurons[2], execution.Neurons[0], execution.Neurons[1]},
		Synapses: []ComputationalSynapseState{execution.Synapses[1], execution.Synapses[0]},
	}, model)
	if err != nil {
		t.Fatal(err)
	}
	if execution.ContentDigest != reordered.ContentDigest {
		t.Fatal("canonical execution state changed digest after reordering")
	}
	if execution.ModelDigest != model.ContentDigest || execution.ModelRevision != model.Revision {
		t.Fatal("execution did not pin the exact topology revision")
	}
	execution.Neurons[0].MembranePotential = 9
	if err := execution.Validate(); err == nil {
		t.Fatal("tampered dynamic state passed digest validation")
	}
}

func TestComputationalExecutionRejectsInvalidDynamicStateAndPulses(t *testing.T) {
	model := testComputationalModel()
	cases := []struct {
		name   string
		mutate func(*ComputationalExecution)
	}{
		{"non finite membrane", func(e *ComputationalExecution) { e.Neurons[0].MembranePotential = math.Inf(1) }},
		{"zero threshold", func(e *ComputationalExecution) { e.Neurons[0].Threshold = 0 }},
		{"leak outside range", func(e *ComputationalExecution) { e.Neurons[0].LeakRate = 1.1 }},
		{"future last spike", func(e *ComputationalExecution) { e.Neurons[0].LastSpikeStep = e.Step + 1 }},
		{"unknown synapse", func(e *ComputationalExecution) { e.Synapses[0].SynapseID = "missing" }},
		{"pulse with zero ttl", func(e *ComputationalExecution) {
			e.PendingPulses = []ComputationalPulse{{ID: "p1", RequestID: "req", OriginPeerID: "peer", SourceNodeID: "input", TargetNodeID: "hidden", Intensity: 0.5}}
		}},
		{"pulse not on topology edge", func(e *ComputationalExecution) {
			e.PendingPulses = []ComputationalPulse{{ID: "p1", RequestID: "req", OriginPeerID: "peer", SourceNodeID: "input", TargetNodeID: "output", Intensity: 0.5, TTL: 1}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			execution := testComputationalExecution(model)
			tc.mutate(&execution)
			if _, err := SealComputationalExecution(execution, model); err == nil {
				t.Fatal("invalid execution state was accepted")
			}
		})
	}
}

func TestComputationalExecutionProposalUsesPERDraftAndPreservesPinnedModel(t *testing.T) {
	model := testComputationalModel()
	modelJSON, err := json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	state := &MutableState{values: map[string]string{
		computationalModelStateKey(model.ID): string(modelJSON),
	}}
	execution := testComputationalExecution(model)
	proposal, err := NewComputationalExecutionProposal(execution, model)
	if err != nil {
		t.Fatal(err)
	}
	mutatedCallerCopy := execution
	mutatedCallerCopy.Neurons = append([]ComputationalNeuronState(nil), execution.Neurons...)
	mutatedCallerCopy.Neurons[0].MembranePotential = 99
	if err := proposal.Apply(state); err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{Version: 1, values: clone(state.values)}
	loaded, ok, err := LoadComputationalExecution(snapshot, execution.ID)
	if err != nil || !ok || loaded.ContentDigest != execution.ContentDigest {
		t.Fatalf("load execution = (%v,%v,%v)", loaded, ok, err)
	}

	updated := execution
	updated.Revision = 2
	updated.PreviousDigest = execution.ContentDigest
	updated.Step = 1
	updated.Neurons = append([]ComputationalNeuronState(nil), execution.Neurons...)
	updated.Neurons[0].MembranePotential = 0.2
	updated, err = SealComputationalExecution(updated, model)
	if err != nil {
		t.Fatal(err)
	}
	updateProposal, err := NewComputationalExecutionProposal(updated, model)
	if err != nil {
		t.Fatal(err)
	}
	if err := updateProposal.Apply(state); err != nil {
		t.Fatal(err)
	}

	// The execution embeds its immutable model revision, so later model evolution
	// does not make the historical execution unrecoverable.
	nextModel := model
	nextModel.Revision = 2
	nextModel.PreviousDigest = model.ContentDigest
	nextModel, err = SealComputationalModel(nextModel)
	if err != nil {
		t.Fatal(err)
	}
	nextJSON, _ := json.Marshal(nextModel)
	state.Set(computationalModelStateKey(model.ID), string(nextJSON))
	latest, ok, err := LoadComputationalExecution(Snapshot{values: clone(state.values)}, execution.ID)
	if err != nil || !ok || latest.ModelDigest != model.ContentDigest {
		t.Fatalf("pinned execution lost historical model after model revision: (%v,%v,%v)", latest, ok, err)
	}
}

func TestComputationalExecutionLineageAndTerminalStateAreEnforced(t *testing.T) {
	model := testComputationalModel()
	state := &MutableState{values: map[string]string{}}
	modelJSON, _ := json.Marshal(model)
	state.Set(computationalModelStateKey(model.ID), string(modelJSON))
	execution := testComputationalExecution(model)
	first, err := NewComputationalExecutionProposal(execution, model)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Apply(state); err != nil {
		t.Fatal(err)
	}

	stale := execution
	stale.Revision = 2
	stale.PreviousDigest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	stale, err = SealComputationalExecution(stale, model)
	if err != nil {
		t.Fatal(err)
	}
	staleProposal, err := NewComputationalExecutionProposal(stale, model)
	if err != nil {
		t.Fatal(err)
	}
	if err := staleProposal.Apply(state); err == nil || !strings.Contains(err.Error(), "lineage is stale") {
		t.Fatalf("stale execution lineage error = %v", err)
	}

	terminal := execution
	terminal.Revision = 2
	terminal.PreviousDigest = execution.ContentDigest
	terminal.Status = ExecutionCompleted
	terminal, err = SealComputationalExecution(terminal, model)
	if err != nil {
		t.Fatal(err)
	}
	terminalProposal, err := NewComputationalExecutionProposal(terminal, model)
	if err != nil {
		t.Fatal(err)
	}
	if err := terminalProposal.Apply(state); err != nil {
		t.Fatal(err)
	}

	afterTerminal := terminal
	afterTerminal.Revision = 3
	afterTerminal.PreviousDigest = terminal.ContentDigest
	afterTerminal.Step++
	afterTerminal, err = SealComputationalExecution(afterTerminal, model)
	if err != nil {
		t.Fatal(err)
	}
	afterTerminalProposal, err := NewComputationalExecutionProposal(afterTerminal, model)
	if err != nil {
		t.Fatal(err)
	}
	if err := afterTerminalProposal.Apply(state); err == nil || !strings.Contains(err.Error(), "terminal execution") {
		t.Fatalf("terminal execution update error = %v", err)
	}
}

func TestListComputationalExecutionsRejectsCorruptState(t *testing.T) {
	snapshot := Snapshot{values: map[string]string{computationalExecutionStatePrefix + "bad": "{invalid"}}
	if _, err := ListComputationalExecutions(snapshot); err == nil {
		t.Fatal("corrupt execution state was silently omitted")
	}
}

func TestComputationalExecutionRequiresPERExecuteCapability(t *testing.T) {
	fixture := newTestFixture(t, nil)
	model := testComputationalModel()
	execution := testComputationalExecution(model)
	proposal, err := NewComputationalExecutionProposal(execution, model)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fixture.entity.RequestTransition(context.Background(), TransitionRequest{
		ID:              "execution-without-capability",
		ActorID:         "worker",
		Capability:      ComputationalExecutionCapability,
		ExpectedVersion: 0,
		Operation:       proposal,
	})
	if err == nil {
		t.Fatal("execution transition succeeded without model:execute capability")
	}
}
