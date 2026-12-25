// Computational evaluation records are owned by the PER Entity. They do not
// create a parallel identity, commit history, persistence path, or authority system.
package per

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

const (
	ComputationalEvaluationRecordSchemaVersion uint8 = 1
	ComputationalEvaluationRecordCapability = "model:evaluation:record"
	computationalEvaluationRecordStatePrefix = "prismatec:evaluation:"
)

type ComputationalEvaluationRecord struct {
	SchemaVersion uint8 `json:"schema_version"`
	ID string `json:"id"`
	ModelID string `json:"model_id"`
	ModelRevision uint64 `json:"model_revision"`
	ModelDigest string `json:"model_digest"`
	ModelSnapshot ComputationalModel `json:"model_snapshot"`
	Result ComputationalInferenceResult `json:"result"`
	ContentDigest string `json:"content_digest"`
}

// SealComputationalEvaluationRecord recomputes the inference before sealing;
// a caller-supplied output is not trusted just because it has a digest.
func SealComputationalEvaluationRecord(id string, model ComputationalModel, result ComputationalInferenceResult) (ComputationalEvaluationRecord, error) {
	record := ComputationalEvaluationRecord{
		SchemaVersion: ComputationalEvaluationRecordSchemaVersion,
		ID: strings.TrimSpace(id),
		ModelID: model.ID, ModelRevision: model.Revision, ModelDigest: model.ContentDigest,
		ModelSnapshot: cloneComputationalEvaluationModelSnapshot(model),
		Result: cloneComputationalInferenceResult(result),
	}
	if err := record.validate(model, false); err != nil { return ComputationalEvaluationRecord{}, err }
	digest, err := computationalEvaluationRecordDigest(record)
	if err != nil { return ComputationalEvaluationRecord{}, err }
	record.ContentDigest = digest
	return record, nil
}

func (record ComputationalEvaluationRecord) Validate(model ComputationalModel) error {
	return record.validate(model, true)
}

func (record ComputationalEvaluationRecord) validate(model ComputationalModel, requireDigest bool) error {
	if err := model.Validate(); err != nil { return fmt.Errorf("per: evaluation record model is invalid: %w", err) }
	if err := record.ModelSnapshot.Validate(); err != nil { return fmt.Errorf("per: evaluation record pinned model snapshot is invalid: %w", err) }
	if record.ModelSnapshot.ContentDigest != model.ContentDigest { return fmt.Errorf("per: evaluation record pinned model snapshot mismatch") }
	if record.SchemaVersion != ComputationalEvaluationRecordSchemaVersion ||
		record.ID == "" || record.ID != strings.TrimSpace(record.ID) ||
		record.ModelID != model.ID || record.ModelRevision != model.Revision || record.ModelDigest != model.ContentDigest {
		return fmt.Errorf("per: computational evaluation record identity or model reference is invalid")
	}
	if record.Result.ModelID != model.ID || record.Result.ModelRevision != model.Revision ||
		record.Result.ModelDigest != model.ContentDigest || !validSHA256Digest(record.Result.Digest) {
		return fmt.Errorf("per: computational evaluation result is not bound to the pinned model")
	}
	recomputed, err := EvaluateComputationalModel(model, record.Result.Inputs)
	if err != nil { return fmt.Errorf("per: recompute computational evaluation: %w", err) }
	if !reflect.DeepEqual(recomputed, record.Result) {
		return fmt.Errorf("per: computational evaluation result digest mismatch")
	}
	if requireDigest && !validSHA256Digest(record.ContentDigest) {
		return fmt.Errorf("per: computational evaluation record requires a SHA-256 digest")
	}
	digest, err := computationalEvaluationRecordDigest(record)
	if err != nil { return err }
	if requireDigest && record.ContentDigest != digest {
		return fmt.Errorf("per: computational evaluation record content digest mismatch")
	}
	return nil
}

func computationalEvaluationRecordDigest(record ComputationalEvaluationRecord) (string, error) {
	record.ContentDigest = ""
	encoded, err := json.Marshal(record)
	if err != nil { return "", err }
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}


func cloneComputationalEvaluationModelSnapshot(model ComputationalModel) ComputationalModel {
	copy := model
	copy.Nodes = append([]ComputationalNode(nil), model.Nodes...)
	copy.Synapses = append([]ComputationalSynapse(nil), model.Synapses...)
	copy.EvidenceCIDs = append([]string(nil), model.EvidenceCIDs...)
	return copy
}

func cloneComputationalInferenceResult(result ComputationalInferenceResult) ComputationalInferenceResult {
	copy := result
	copy.Inputs = make(map[string]float64, len(result.Inputs))
	for key, value := range result.Inputs { copy.Inputs[key] = value }
	copy.Outputs = make(map[string]float64, len(result.Outputs))
	for key, value := range result.Outputs { copy.Outputs[key] = value }
	copy.Trace = append([]ComputationalNodeEvaluation(nil), result.Trace...)
	return copy
}

func computationalEvaluationRecordStateKey(id string) string {
	return computationalEvaluationRecordStatePrefix + id
}

// The proposal only edits the isolated transition draft. RequestTransition
// remains the sole commit path; recording has its own capability.
type ComputationalEvaluationRecordProposal struct { record ComputationalEvaluationRecord }

func NewComputationalEvaluationRecordProposal(record ComputationalEvaluationRecord) (ComputationalEvaluationRecordProposal, error) {
	if strings.TrimSpace(record.ID) == "" || !validSHA256Digest(record.ContentDigest) {
		return ComputationalEvaluationRecordProposal{}, fmt.Errorf("per: invalid computational evaluation record proposal")
	}
	record.Result = cloneComputationalInferenceResult(record.Result)
	record.ModelSnapshot = cloneComputationalEvaluationModelSnapshot(record.ModelSnapshot)
	return ComputationalEvaluationRecordProposal{record: record}, nil
}

func (proposal ComputationalEvaluationRecordProposal) Apply(state *MutableState) error {
	if state == nil { return fmt.Errorf("per: computational evaluation record requires a transition draft") }
	record := proposal.record
	if record.ID == "" || record.ID != strings.TrimSpace(record.ID) { return fmt.Errorf("per: computational evaluation record ID is invalid") }
	if _, exists := state.Value(computationalEvaluationRecordStateKey(record.ID)); exists {
		return fmt.Errorf("per: computational evaluation record ID already exists")
	}
	model, exists, err := LoadComputationalModel(Snapshot{values: clone(state.values)}, record.ModelID)
	if err != nil { return err }
	if !exists { return fmt.Errorf("per: computational evaluation model does not exist in transition draft") }
	if err := record.Validate(model); err != nil { return err }
	encoded, err := json.Marshal(record)
	if err != nil { return err }
	state.Set(computationalEvaluationRecordStateKey(record.ID), string(encoded))
	return nil
}

func LoadComputationalEvaluationRecord(snapshot Snapshot, id string) (ComputationalEvaluationRecord, bool, error) {
	id = strings.TrimSpace(id)
	encoded, exists := snapshot.Value(computationalEvaluationRecordStateKey(id))
	if !exists { return ComputationalEvaluationRecord{}, false, nil }
	var record ComputationalEvaluationRecord
	if err := json.Unmarshal([]byte(encoded), &record); err != nil {
		return ComputationalEvaluationRecord{}, true, fmt.Errorf("per: decode computational evaluation record: %w", err)
	}
	model := record.ModelSnapshot
	if err := record.Validate(model); err != nil { return ComputationalEvaluationRecord{}, true, err }
	return record, true, nil
}

func ListComputationalEvaluationRecords(snapshot Snapshot) ([]ComputationalEvaluationRecord, error) {
	records := make([]ComputationalEvaluationRecord, 0)
	for _, key := range snapshot.SortedKeys() {
		if !strings.HasPrefix(key, computationalEvaluationRecordStatePrefix) { continue }
		id := strings.TrimPrefix(key, computationalEvaluationRecordStatePrefix)
		if id == "" { return nil, fmt.Errorf("per: computational evaluation state key has an empty ID") }
		record, exists, err := LoadComputationalEvaluationRecord(snapshot, id)
		if err != nil { return nil, fmt.Errorf("per: computational evaluation record %q failed validation: %w", id, err) }
		if !exists || record.ID != id { return nil, fmt.Errorf("per: computational evaluation state key/ID mismatch for %q", id) }
		records = append(records, record)
	}
	return records, nil
}
