package per

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestComputationalEvaluationRecordRecomputesAndPinsModel(t *testing.T) {
	model := testComputationalModel()
	result, err := EvaluateComputationalModel(model, map[string]float64{"input": 0.75})
	if err != nil { t.Fatal(err) }
	record, err := SealComputationalEvaluationRecord("eval-001", model, result)
	if err != nil { t.Fatal(err) }
	if err := record.Validate(model); err != nil { t.Fatal(err) }

	tampered := record
	tampered.Result = cloneComputationalInferenceResult(record.Result)
	tampered.Result.Outputs["output"] = 0.123
	if err := tampered.Validate(model); err == nil { t.Fatal("tampered output was accepted") }
	tampered = record
	tampered.ModelSnapshot.Synapses = append([]ComputationalSynapse(nil), record.ModelSnapshot.Synapses...)
	tampered.ModelSnapshot.Synapses[0].Weight = 0.99
	if err := tampered.Validate(model); err == nil { t.Fatal("tampered pinned model snapshot was accepted") }
	tampered = record
	tampered.ModelDigest = strings.Repeat("a", 64)
	if err := tampered.Validate(model); err == nil { t.Fatal("record detached from model was accepted") }
}

func TestComputationalEvaluationRecordProposalUsesPERTransitionAndIsAppendOnly(t *testing.T) {
	model := testComputationalModel()
	modelJSON, err := json.Marshal(model)
	if err != nil { t.Fatal(err) }
	result, err := EvaluateComputationalModel(model, map[string]float64{"input": 0.25})
	if err != nil { t.Fatal(err) }
	record, err := SealComputationalEvaluationRecord("eval-append", model, result)
	if err != nil { t.Fatal(err) }
	proposal, err := NewComputationalEvaluationRecordProposal(record)
	if err != nil { t.Fatal(err) }

	state := &MutableState{values: map[string]string{computationalModelStateKey(model.ID): string(modelJSON)}}
	if err := proposal.Apply(state); err != nil { t.Fatal(err) }
	snapshot := Snapshot{Version: 1, values: clone(state.values)}
	loaded, ok, err := LoadComputationalEvaluationRecord(snapshot, record.ID)
	if err != nil || !ok || loaded.ContentDigest != record.ContentDigest {
		t.Fatalf("load record = (%v,%v,%v)", loaded, ok, err)
	}
	if err := proposal.Apply(state); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("duplicate append error = %v", err)
	}

	next := model
	next.Revision = 2
	next.PreviousDigest = model.ContentDigest
	next, err = SealComputationalModel(next)
	if err != nil { t.Fatal(err) }
	nextJSON, _ := json.Marshal(next)
	state.Set(computationalModelStateKey(model.ID), string(nextJSON))
	historical, ok, err := LoadComputationalEvaluationRecord(Snapshot{values: clone(state.values)}, record.ID)
	if err != nil || !ok || historical.ModelDigest != model.ContentDigest {
		t.Fatalf("historical record did not retain its pinned model: (%v,%v,%v)", historical, ok, err)
	}
}

func TestComputationalEvaluationRecordRequiresDedicatedCapability(t *testing.T) {
	fixture := newTestFixture(t, nil)
	model := testComputationalModel()
	result, err := EvaluateComputationalModel(model, map[string]float64{"input": 0.5})
	if err != nil { t.Fatal(err) }
	record, err := SealComputationalEvaluationRecord("eval-auth", model, result)
	if err != nil { t.Fatal(err) }
	proposal, err := NewComputationalEvaluationRecordProposal(record)
	if err != nil { t.Fatal(err) }
	_, err = fixture.entity.RequestTransition(context.Background(), TransitionRequest{
		ID: "evaluation-record-without-capability", ActorID: "worker",
		Capability: ComputationalEvaluationRecordCapability, ExpectedVersion: 0, Operation: proposal,
	})
	if err == nil { t.Fatal("evaluation record committed without dedicated capability") }
}

func TestListComputationalEvaluationRecordsFailsClosed(t *testing.T) {
	snapshot := Snapshot{values: map[string]string{computationalEvaluationRecordStatePrefix + "broken": "{invalid"}}
	if _, err := ListComputationalEvaluationRecords(snapshot); err == nil {
		t.Fatal("corrupt evaluation record was silently ignored")
	}
}
