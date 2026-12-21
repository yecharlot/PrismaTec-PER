package per

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"
)

const computationalRecoveryRoot RootCID = "root:computational-execution-recovery"

func newComputationalRecoveryEntity(t *testing.T, path string) (*IPFSStore, *Entity) {
	t.Helper()
	store, err := OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	entity, err := NewEntity(Config{
		Identity:      Identity{RootCID: computationalRecoveryRoot, NodeID: "node:execution-test", PeerID: "peer:execution-test"},
		Authority:     NewAuthority("owner", map[string][]string{"worker": {ComputationalModelCapability, ComputationalExecutionCapability}}),
		Authenticator: allowAllAuthenticator{},
		Persister:     store,
		Outbox:        store,
	})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	return store, entity
}

func createCommittedComputationalExecution(t *testing.T, ctx context.Context, entity *Entity) (ComputationalModel, ComputationalExecution) {
	t.Helper()
	model := testComputationalModel()
	modelProposal, err := NewComputationalModelProposal(model)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "model-create", ActorID: "worker", Capability: ComputationalModelCapability,
		ExpectedVersion: 0, Operation: modelProposal,
	}); err != nil {
		t.Fatalf("commit model: %v", err)
	}

	execution := testComputationalExecution(model)
	for i := range execution.Neurons {
		switch execution.Neurons[i].NodeID {
		case "hidden", "output":
			execution.Neurons[i].Threshold = 0.5
			execution.Neurons[i].LeakRate = 0
		}
	}
	execution.PendingPulses = []ComputationalPulse{{
		ID: "input-stimulus", RequestID: "request:recovery-test", OriginPeerID: "peer:stimulus",
		SourceNodeID: "input", TargetNodeID: "hidden", Intensity: 0.8, TTL: 4, CreatedStep: 0,
	}}
	execution, err = SealComputationalExecution(execution, model)
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := NewComputationalExecutionProposal(execution, model)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "execution-create", ActorID: "worker", Capability: ComputationalExecutionCapability,
		ExpectedVersion: entity.Snapshot().Version, Operation: proposal,
	}); err != nil {
		t.Fatalf("commit initial execution: %v", err)
	}
	return model, execution
}

func advanceAndCommitComputationalExecution(t *testing.T, ctx context.Context, entity *Entity, model ComputationalModel, execution ComputationalExecution) (ComputationalExecution, ComputationalStepResult) {
	t.Helper()
	next, result, err := AdvanceComputationalExecution(execution)
	if err != nil {
		t.Fatalf("advance execution step %d: %v", execution.Step+1, err)
	}
	proposal, err := NewComputationalExecutionProposal(next, model)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID:      "execution-step-" + strconv.FormatUint(next.Step, 10),
		ActorID: "worker", Capability: ComputationalExecutionCapability,
		ExpectedVersion: entity.Snapshot().Version, Operation: proposal,
	}); err != nil {
		t.Fatalf("commit execution step %d: %v", next.Step, err)
	}
	return next, result
}

func runUninterruptedComputationalExecution(t *testing.T) (ComputationalExecution, ComputationalStepResult) {
	t.Helper()
	ctx := context.Background()
	store, entity := newComputationalRecoveryEntity(t, filepath.Join(t.TempDir(), "uninterrupted"))
	defer store.Close()
	model, execution := createCommittedComputationalExecution(t, ctx, entity)
	execution, first := advanceAndCommitComputationalExecution(t, ctx, entity, model, execution)
	if !containsString(first.FiredNodeIDs, "hidden") {
		t.Fatalf("first step did not fire hidden neuron: %v", first.FiredNodeIDs)
	}
	execution, second := advanceAndCommitComputationalExecution(t, ctx, entity, model, execution)
	if !containsString(second.FiredNodeIDs, "output") {
		t.Fatalf("second step did not fire output neuron: %v", second.FiredNodeIDs)
	}
	return execution, second
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func TestComputationalExecutionContinuesIdenticallyAfterPERRecovery(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "restart")
	store, entity := newComputationalRecoveryEntity(t, path)
	defer func() {
		if store != nil {
			_ = store.Close()
		}
	}()

	model, execution := createCommittedComputationalExecution(t, ctx, entity)
	firstCheckpoint, firstResult := advanceAndCommitComputationalExecution(t, ctx, entity, model, execution)
	if !containsString(firstResult.FiredNodeIDs, "hidden") {
		t.Fatalf("first step did not fire hidden neuron: %v", firstResult.FiredNodeIDs)
	}
	if len(firstCheckpoint.PendingPulses) != 1 || firstCheckpoint.PendingPulses[0].TargetNodeID != "output" {
		t.Fatalf("first step did not persist the expected outgoing pulse: %+v", firstCheckpoint.PendingPulses)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("close first process store: %v", err)
	}
	store = nil

	reopened, err := OpenIPFSStore(path)
	if err != nil {
		t.Fatalf("reopen Pebble store: %v", err)
	}
	store = reopened
	recovered, err := RecoverEntity(ctx, Config{
		Identity:      Identity{RootCID: computationalRecoveryRoot, NodeID: "node:recovered", PeerID: "peer:recovered"},
		Authority:     NewAuthority("owner", map[string][]string{"worker": {ComputationalModelCapability, ComputationalExecutionCapability}}),
		Authenticator: allowAllAuthenticator{},
		Persister:     reopened,
		Outbox:        reopened,
	})
	if err != nil {
		t.Fatalf("recover PER entity: %v", err)
	}
	if recovered.Identity().RootCID != computationalRecoveryRoot || recovered.Snapshot().Version != 3 {
		t.Fatalf("recovered entity identity/version=(%s,%d), want (%s,3)",
			recovered.Identity().RootCID, recovered.Snapshot().Version, computationalRecoveryRoot)
	}
	if got := len(recovered.History()); got != 3 {
		t.Fatalf("recovered causal history=%d, want 3", got)
	}
	recoveredExecution, ok, err := LoadComputationalExecution(recovered.Snapshot(), execution.ID)
	if err != nil || !ok {
		t.Fatalf("load recovered execution: exists=%v err=%v", ok, err)
	}
	if recoveredExecution.ContentDigest != firstCheckpoint.ContentDigest || recoveredExecution.Step != 1 {
		t.Fatalf("recovered checkpoint digest/step=(%s,%d), want (%s,1)",
			recoveredExecution.ContentDigest, recoveredExecution.Step, firstCheckpoint.ContentDigest)
	}

	resumed, resumedResult := advanceAndCommitComputationalExecution(t, ctx, recovered, model, recoveredExecution)
	if !containsString(resumedResult.FiredNodeIDs, "output") {
		t.Fatalf("resumed step did not fire output neuron: %v", resumedResult.FiredNodeIDs)
	}
	if len(resumed.PendingPulses) != 0 {
		t.Fatalf("terminal output step left unexpected pending pulses: %+v", resumed.PendingPulses)
	}
	if recovered.Snapshot().Version != 4 || len(recovered.History()) != 4 {
		t.Fatalf("post-resume entity version/history=(%d,%d), want (4,4)",
			recovered.Snapshot().Version, len(recovered.History()))
	}

	uninterrupted, uninterruptedResult := runUninterruptedComputationalExecution(t)
	if resumed.ContentDigest != uninterrupted.ContentDigest {
		t.Fatalf("recovered continuation diverged: digest=%s uninterrupted=%s",
			resumed.ContentDigest, uninterrupted.ContentDigest)
	}
	if resumedResult.Step != uninterrupted.Step || resumedResult.ContentDigest == "" ||
		resumedResult.ContentDigest != uninterruptedResult.ContentDigest {
		t.Fatalf("resumed result is incomplete: %+v", resumedResult)
	}
}
