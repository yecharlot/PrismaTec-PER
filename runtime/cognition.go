package per

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

const CognitiveRecordSchemaVersion uint8 = 1

// CognitiveInferenceRecord is the reproducible output of one Mind evaluation.
// It records the epistemic gate, Zyrion result, fractal trace, rules, proposals,
// and all immutable evidence references consulted by that pass.
type CognitiveInferenceRecord struct {
	BeliefValue  ZyrionValue            `json:"belief_value"`
	Value        ZyrionValue            `json:"value"`
	Fractal      ZyrionResolutionResult `json:"fractal"`
	RuleResults  []ZyrionRuleResult     `json:"rule_results,omitempty"`
	Proposals    []MindActionRequest    `json:"proposals,omitempty"`
	EvidenceCIDs []string               `json:"evidence_cids"`
}

// CognitiveRecord binds the beliefs and inference that motivated one accepted
// transition. BeliefCIDs and InferenceCID form explicit DAG edges; the enclosing
// immutable Record block commits those edges with the entity state and outbox.
type CognitiveRecord struct {
	SchemaVersion    uint8                    `json:"schema_version"`
	RootCID          RootCID                  `json:"root_cid"`
	TransitionID     string                   `json:"transition_id"`
	ObservedVersion  uint64                   `json:"observed_version"`
	CreatedAt        time.Time                `json:"created_at"`
	Beliefs          []CoreBelief             `json:"beliefs"`
	BeliefCIDs       []string                 `json:"belief_cids"`
	InferenceCID     string                   `json:"inference_cid"`
	Inference        CognitiveInferenceRecord `json:"inference"`
	AcceptedProposal  MindActionRequest   `json:"accepted_proposal"`
	AcceptedProposals []MindActionRequest `json:"accepted_proposals,omitempty"`
}

// NewCognitiveRecord creates a deterministic, defensive snapshot of a Mind pass
// and identifies exactly which proposal the caller intends Gene to execute.
func NewCognitiveRecord(transitionID string, evaluation MindEvaluation, beliefs []CoreBelief, accepted MindActionRequest, createdAt time.Time) (CognitiveRecord, error) {
	return NewCognitiveRecordWithAcceptedProposals(transitionID, evaluation, beliefs, []MindActionRequest{accepted}, createdAt)
}

// NewCognitiveRecordWithAcceptedProposals binds every Gene effect in one atomic
// transition to a distinct Mind proposal from the same cognitive evaluation.
func NewCognitiveRecordWithAcceptedProposals(transitionID string, evaluation MindEvaluation, beliefs []CoreBelief, accepted []MindActionRequest, createdAt time.Time) (CognitiveRecord, error) {
	if len(accepted) == 0 {
		return CognitiveRecord{}, fmt.Errorf("%w: cognitive record requires accepted proposals", ErrInvalidProposal)
	}
	record := CognitiveRecord{
		SchemaVersion:   CognitiveRecordSchemaVersion,
		RootCID:         evaluation.RootCID,
		TransitionID:    transitionID,
		ObservedVersion: evaluation.ObservedVersion,
		CreatedAt:       createdAt.UTC(),
		Beliefs:         make([]CoreBelief, len(beliefs)),
		Inference: CognitiveInferenceRecord{
			BeliefValue:  evaluation.BeliefValue,
			Value:        evaluation.Value,
			Fractal:      evaluation.Fractal,
			RuleResults:  append([]ZyrionRuleResult(nil), evaluation.RuleResults...),
			Proposals:    cloneMindActions(evaluation.Actions),
			EvidenceCIDs: append([]string(nil), evaluation.EvidenceCIDs...),
		},
		AcceptedProposal: cloneMindAction(accepted[0]),
		AcceptedProposals: cloneMindActions(accepted),
	}
	for i := range beliefs {
		record.Beliefs[i] = beliefs[i].Clone()
	}
	sort.Slice(record.Beliefs, func(i, j int) bool {
		left, leftErr := record.Beliefs[i].ContentCID()
		right, rightErr := record.Beliefs[j].ContentCID()
		return leftErr == nil && rightErr == nil && left < right
	})
	for _, belief := range record.Beliefs {
		contentCID, err := belief.ContentCID()
		if err != nil {
			return CognitiveRecord{}, err
		}
		record.BeliefCIDs = append(record.BeliefCIDs, contentCID)
	}
	record.Inference.Fractal.Steps = append([]ZyrionResolutionStep(nil), evaluation.Fractal.Steps...)
	for i := range record.Inference.RuleResults {
		record.Inference.RuleResults[i].Resolution.Steps = append(
			[]ZyrionResolutionStep(nil),
			evaluation.RuleResults[i].Resolution.Steps...,
		)
		if evaluation.RuleResults[i].Proposal != nil {
			proposal := *evaluation.RuleResults[i].Proposal
			record.Inference.RuleResults[i].Proposal = &proposal
		}
	}
	sort.Strings(record.Inference.EvidenceCIDs)
	inferenceBytes, err := json.Marshal(record.Inference)
	if err != nil {
		return CognitiveRecord{}, err
	}
	record.InferenceCID, err = ContentCID(inferenceBytes)
	if err != nil {
		return CognitiveRecord{}, err
	}
	if err := record.Validate(); err != nil {
		return CognitiveRecord{}, err
	}
	return record, nil
}

func cloneMindAction(action MindActionRequest) MindActionRequest {
	action.EvidenceCIDs = append([]string(nil), action.EvidenceCIDs...)
	return action
}

func cloneMindActions(actions []MindActionRequest) []MindActionRequest {
	cloned := make([]MindActionRequest, len(actions))
	for i := range actions {
		cloned[i] = cloneMindAction(actions[i])
	}
	return cloned
}

func equalMindAction(left, right MindActionRequest) bool {
	if left.RootCID != right.RootCID || left.ExpectedVersion != right.ExpectedVersion ||
		left.RuleID != right.RuleID || left.TargetPath != right.TargetPath || left.Value != right.Value ||
		len(left.EvidenceCIDs) != len(right.EvidenceCIDs) {
		return false
	}
	for i := range left.EvidenceCIDs {
		if left.EvidenceCIDs[i] != right.EvidenceCIDs[i] {
			return false
		}
	}
	return true
}

// Validate enforces provenance and proposal linkage before a cognitive record
// can become part of a durable entity commit.
func (record CognitiveRecord) Validate() error {
	if record.SchemaVersion != CognitiveRecordSchemaVersion || record.RootCID == "" ||
		record.TransitionID == "" || record.CreatedAt.IsZero() || len(record.Beliefs) == 0 ||
		!record.Inference.BeliefValue.Valid() || record.Inference.BeliefValue == ZyrionFalse || record.Inference.Value != ZyrionTrue {
		return fmt.Errorf("%w: invalid cognitive record", ErrCorruptRecord)
	}
	evidence := make(map[string]struct{})
	combinedBelief := ZyrionTrue
	for _, belief := range record.Beliefs {
		if err := belief.Validate(); err != nil || belief.RootCID != record.RootCID {
			return fmt.Errorf("%w: cognitive record contains invalid or foreign belief", ErrCorruptRecord)
		}
		value, err := belief.ToZyrion()
		if err != nil {
			return fmt.Errorf("%w: invalid Core belief adaptation", ErrCorruptRecord)
		}
		combinedBelief, err = ZyrionAnd(combinedBelief, value)
		if err != nil {
			return fmt.Errorf("%w: invalid combined belief value", ErrCorruptRecord)
		}
		for _, reference := range belief.Evidence {
			evidence[reference.CID] = struct{}{}
		}
	}
	if combinedBelief != record.Inference.BeliefValue {
		return fmt.Errorf("%w: cognitive belief gate does not match source beliefs", ErrCorruptRecord)
	}
	if combinedBelief == ZyrionIndeterminate &&
		(record.Inference.Fractal.Value != ZyrionTrue || len(record.Inference.Fractal.Steps) == 0) {
		return fmt.Errorf("%w: indeterminate belief lacks a resolving fractal trace", ErrCorruptRecord)
	}
	if len(record.BeliefCIDs) != len(record.Beliefs) {
		return fmt.Errorf("%w: cognitive belief CID index mismatch", ErrCorruptRecord)
	}
	for i, belief := range record.Beliefs {
		contentCID, err := belief.ContentCID()
		if err != nil || contentCID != record.BeliefCIDs[i] ||
			(i > 0 && record.BeliefCIDs[i-1] >= record.BeliefCIDs[i]) {
			return fmt.Errorf("%w: cognitive belief CID mismatch or ordering", ErrCorruptRecord)
		}
	}
	inferenceBytes, err := json.Marshal(record.Inference)
	if err != nil {
		return fmt.Errorf("%w: encode cognitive inference", ErrCorruptRecord)
	}
	inferenceCID, err := ContentCID(inferenceBytes)
	if err != nil || inferenceCID != record.InferenceCID {
		return fmt.Errorf("%w: cognitive inference CID mismatch", ErrCorruptRecord)
	}
	expectedEvidence := make([]string, 0, len(evidence))
	for cid := range evidence {
		expectedEvidence = append(expectedEvidence, cid)
	}
	sort.Strings(expectedEvidence)
	if len(expectedEvidence) != len(record.Inference.EvidenceCIDs) {
		return fmt.Errorf("%w: cognitive evidence index mismatch", ErrCorruptRecord)
	}
	for i := range expectedEvidence {
		if expectedEvidence[i] != record.Inference.EvidenceCIDs[i] {
			return fmt.Errorf("%w: cognitive evidence index mismatch", ErrCorruptRecord)
		}
	}
	accepted := record.AcceptedProposals
	if len(accepted) == 0 {
		accepted = []MindActionRequest{record.AcceptedProposal}
	}
	if len(accepted) == 0 || !equalMindAction(accepted[0], record.AcceptedProposal) {
		return fmt.Errorf("%w: primary accepted proposal does not match accepted proposal set", ErrCorruptRecord)
	}
	for i, action := range accepted {
		if action.RootCID != record.RootCID || action.ExpectedVersion != record.ObservedVersion {
			return fmt.Errorf("%w: accepted proposal identity/version mismatch", ErrCorruptRecord)
		}
		for prior := 0; prior < i; prior++ {
			if equalMindAction(accepted[prior], action) {
				return fmt.Errorf("%w: duplicate accepted proposal", ErrCorruptRecord)
			}
		}
		found := false
		for _, proposal := range record.Inference.Proposals {
			if equalMindAction(proposal, action) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: accepted proposal is not part of Mind evaluation", ErrCorruptRecord)
		}
	}
	for _, result := range record.Inference.RuleResults {
		if !result.Value.Valid() || !result.Resolution.Value.Valid() {
			return fmt.Errorf("%w: invalid cognitive rule result", ErrCorruptRecord)
		}
		for index, step := range result.Resolution.Steps {
			if !step.Value.Valid() || step.Level != index+1 {
				return fmt.Errorf("%w: invalid rule fractal trace", ErrCorruptRecord)
			}
		}
		if len(result.Resolution.Steps) > 0 &&
			result.Resolution.Steps[len(result.Resolution.Steps)-1].Value != result.Resolution.Value {
			return fmt.Errorf("%w: rule fractal terminal value mismatch", ErrCorruptRecord)
		}
		if result.Value == ZyrionTrue && result.Proposal != nil {
			for _, action := range accepted {
				if result.Proposal.RuleID == action.RuleID &&
					result.Proposal.Path == action.TargetPath &&
					result.Proposal.Value == action.Value {
					foundTrueRule = true
					break
				}
			}
			if foundTrueRule {
				// Every accepted action must have its own True rule; verify the full
				// set below rather than allowing one rule to justify the whole batch.
			}
		}
	}
	if !foundTrueRule {
		return fmt.Errorf("%w: accepted proposal has no true Zyrion rule result", ErrCorruptRecord)
	}
	for _, action := range accepted {
		matched := false
		for _, result := range record.Inference.RuleResults {
			if result.Value == ZyrionTrue && result.Proposal != nil &&
				result.Proposal.RuleID == action.RuleID &&
				result.Proposal.Path == action.TargetPath &&
				result.Proposal.Value == action.Value {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%w: accepted proposal lacks its own True Zyrion rule", ErrCorruptRecord)
		}
	}
	for _, step := range record.Inference.Fractal.Steps {
		if !step.Value.Valid() || step.Level < 1 {
			return fmt.Errorf("%w: invalid cognitive fractal trace", ErrCorruptRecord)
		}
	}
	return nil
}

func cloneCognitiveRecord(record *CognitiveRecord) *CognitiveRecord {
	if record == nil {
		return nil
	}
	cloned := *record
	cloned.Beliefs = make([]CoreBelief, len(record.Beliefs))
	cloned.BeliefCIDs = append([]string(nil), record.BeliefCIDs...)
	for i := range record.Beliefs {
		cloned.Beliefs[i] = record.Beliefs[i].Clone()
	}
	cloned.Inference.Fractal.Steps = append([]ZyrionResolutionStep(nil), record.Inference.Fractal.Steps...)
	cloned.Inference.RuleResults = append([]ZyrionRuleResult(nil), record.Inference.RuleResults...)
	for i := range cloned.Inference.RuleResults {
		cloned.Inference.RuleResults[i].Resolution.Steps = append(
			[]ZyrionResolutionStep(nil),
			record.Inference.RuleResults[i].Resolution.Steps...,
		)
		if record.Inference.RuleResults[i].Proposal != nil {
			proposal := *record.Inference.RuleResults[i].Proposal
			cloned.Inference.RuleResults[i].Proposal = &proposal
		}
	}
	cloned.Inference.Proposals = cloneMindActions(record.Inference.Proposals)
	cloned.Inference.EvidenceCIDs = append([]string(nil), record.Inference.EvidenceCIDs...)
	cloned.AcceptedProposal = cloneMindAction(record.AcceptedProposal)
	cloned.AcceptedProposals = cloneMindActions(record.AcceptedProposals)
	return &cloned
}

// VerifyCognitiveRecordBlocks confirms that each Core belief and the Mind inference
// exist as independent immutable blocks referenced by the cognitive DAG node.
func (store *IPFSStore) VerifyCognitiveRecordBlocks(ctx context.Context, record CognitiveRecord) error {
	if store == nil || ctx == nil {
		return ErrInvalidConfig
	}
	if err := record.Validate(); err != nil {
		return err
	}
	for index, belief := range record.Beliefs {
		expected, err := belief.CanonicalBytes()
		if err != nil {
			return err
		}
		actual, err := store.GetBlock(ctx, record.BeliefCIDs[index])
		if err != nil {
			return fmt.Errorf("per: read cognitive belief block %s: %w", record.BeliefCIDs[index], err)
		}
		if !bytes.Equal(actual, expected) {
			return fmt.Errorf("%w: cognitive belief block mismatch", ErrCorruptRecord)
		}
	}
	expectedInference, err := json.Marshal(record.Inference)
	if err != nil {
		return err
	}
	actualInference, err := store.GetBlock(ctx, record.InferenceCID)
	if err != nil {
		return fmt.Errorf("per: read cognitive inference block %s: %w", record.InferenceCID, err)
	}
	if !bytes.Equal(actualInference, expectedInference) {
		return fmt.Errorf("%w: cognitive inference block mismatch", ErrCorruptRecord)
	}
	return nil
}


// cognitiveCommitBlockCIDs returns the sorted direct dependencies of a cognitive
// record so the commit manifest and peer synchronizer traverse the same DAG.
func cognitiveCommitBlockCIDs(record *CognitiveRecord) []string {
	if record == nil {
		return nil
	}
	unique := make(map[string]struct{}, len(record.BeliefCIDs)+len(record.Inference.EvidenceCIDs)+1)
	for _, contentCID := range record.BeliefCIDs {
		unique[contentCID] = struct{}{}
	}
	for _, contentCID := range record.Inference.EvidenceCIDs {
		unique[contentCID] = struct{}{}
	}
	unique[record.InferenceCID] = struct{}{}
	blocks := make([]string, 0, len(unique))
	for contentCID := range unique {
		blocks = append(blocks, contentCID)
	}
	sort.Strings(blocks)
	return blocks
}
