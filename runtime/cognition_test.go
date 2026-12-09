package per

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

type cognitionTestOperation struct {
	proposal MindActionRequest
}

func (operation cognitionTestOperation) Apply(state *MutableState) error {
	state.Set(operation.proposal.TargetPath, operation.proposal.Value)
	return nil
}

func (operation cognitionTestOperation) MindProposal() MindActionRequest {
	return cloneMindAction(operation.proposal)
}

func newCognitionFixture(t *testing.T, store *IPFSStore) (*Entity, []CoreBelief, MindEvaluation, CognitiveRecord) {
	t.Helper()
	config := ipfsConfig(store)
	config.Initial["status"] = "ready"
	entity, err := NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	observedAt := time.Date(2026, 12, 8, 16, 0, 0, 0, time.UTC)
	evidencePayload := []byte("authenticated sensor observation: shipment ready")
	evidenceCID, err := store.PutBlock(ctx, evidencePayload)
	if err != nil {
		t.Fatal(err)
	}
	belief, err := NewCoreBelief(entity.Identity().RootCID, "shipment-1", "status", "ready",
		CoreEpistemicAffirmed,
		[]CoreEvidenceRef{{CID: evidenceCID, SourceKind: "sensor", SourceID: "sensor-17", ObservedAt: observedAt}},
		observedAt)
	if err != nil {
		t.Fatal(err)
	}
	beliefs := []CoreBelief{belief}
	evaluation, err := EvaluateMind(ctx, entity.Snapshot(), beliefs, []MindRule{{
		Rule: ZyrionRule{
			ID:         "accept-shipment",
			Conditions: []ZyrionCondition{{Path: "status", Operator: "eq", Expected: "ready"}},
			ThenValue:  "accepted",
		},
		TargetPath: "decision",
	}}, MindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(evaluation.Actions) != 1 {
		t.Fatalf("Mind proposals=%d, want 1", len(evaluation.Actions))
	}
	cognitive, err := NewCognitiveRecord("cognitive-transition", evaluation, beliefs, evaluation.Actions[0], observedAt)
	if err != nil {
		t.Fatal(err)
	}
	return entity, beliefs, evaluation, cognitive
}

func TestCognitiveRecordCommitsAtomicallyAndSurvivesRecovery(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cognitive-store")
	store := openIPFSStoreAt(t, path)
	entity, _, _, cognitive := newCognitionFixture(t, store)
	operation := cognitionTestOperation{proposal: cognitive.AcceptedProposal}
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: cognitive.TransitionID, ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: operation, Cognition: &cognitive,
	}); err != nil {
		t.Fatal(err)
	}
	if got, _ := entity.Snapshot().Value("decision"); got != "accepted" {
		t.Fatalf("committed decision=%q, want accepted", got)
	}
	records, err := store.LoadRecords(ctx, entity.Identity().RootCID)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Cognition == nil {
		t.Fatalf("durable record lost cognition: %+v", records)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	recovered, err := RecoverEntity(ctx, ipfsConfig(reopened))
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Snapshot().Version != 1 || len(recovered.History()) != 1 {
		t.Fatalf("recovered state version=%d history=%d", recovered.Snapshot().Version, len(recovered.History()))
	}
	cognitiveHistory := recovered.CognitiveHistory()
	if len(cognitiveHistory) != 1 || cognitiveHistory[0].TransitionID != cognitive.TransitionID {
		t.Fatalf("recovered cognitive history=%+v", cognitiveHistory)
	}
	recoveredRecords, err := reopened.LoadRecords(ctx, recovered.Identity().RootCID)
	if err != nil {
		t.Fatal(err)
	}
	if len(recoveredRecords) != 1 || recoveredRecords[0].Cognition == nil ||
		recoveredRecords[0].Cognition.TransitionID != cognitive.TransitionID {
		t.Fatalf("cognitive history did not survive process restart: %+v", recoveredRecords)
	}
}

func TestCognitiveCommitRejectsOperationNotBoundToAcceptedProposal(t *testing.T) {
	ctx := context.Background()
	store := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "proposal-binding"))
	entity, _, _, cognitive := newCognitionFixture(t, store)
	wrong := cloneMindAction(cognitive.AcceptedProposal)
	wrong.Value = "different-value"
	_, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: cognitive.TransitionID, ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: cognitionTestOperation{proposal: wrong}, Cognition: &cognitive,
	})
	if !errors.Is(err, ErrInvalidProposal) {
		t.Fatalf("mismatched Gene proposal error=%v, want ErrInvalidProposal", err)
	}
	if entity.Snapshot().Version != 0 {
		t.Fatal("entity advanced after mismatched cognitive proposal")
	}
}

func TestCognitiveCommitRequiresEvidenceBlocksToExist(t *testing.T) {
	ctx := context.Background()
	store := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "missing-evidence"))
	entity, _, _, cognitive := newCognitionFixture(t, store)
	// Simulate missing/corrupt local evidence after the belief was constructed.
	if err := store.db.Delete(ctx, blockKey(cognitive.Inference.EvidenceCIDs[0])); err != nil {
		t.Fatal(err)
	}
	_, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: cognitive.TransitionID, ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: cognitionTestOperation{proposal: cognitive.AcceptedProposal}, Cognition: &cognitive,
	})
	if err == nil {
		t.Fatal("cognitive commit accepted a missing evidence block")
	}
	if entity.Snapshot().Version != 0 {
		t.Fatal("entity advanced despite missing evidence")
	}
}

func TestCognitiveRecordRejectsAlteredBeliefGate(t *testing.T) {
	store, err := OpenIPFSStore(filepath.Join(t.TempDir(), "belief-gate"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	_, _, _, cognitive := newCognitionFixture(t, store)
	cognitive.Inference.BeliefValue = ZyrionFalse
	if err := cognitive.Validate(); err == nil {
		t.Fatal("cognitive record accepted a belief gate inconsistent with its source beliefs")
	}
}

func TestCognitiveDAGRejectsMissingBeliefBlock(t *testing.T) {
	ctx := context.Background()
	store := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "missing-belief-block"))
	entity, _, _, cognitive := newCognitionFixture(t, store)
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: cognitive.TransitionID, ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: cognitionTestOperation{proposal: cognitive.AcceptedProposal}, Cognition: &cognitive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.db.Delete(ctx, blockKey(cognitive.BeliefCIDs[0])); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadRecords(ctx, entity.Identity().RootCID); err == nil {
		t.Fatal("cognitive DAG accepted a missing content-addressed belief block")
	}
}
