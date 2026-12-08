package per

import (
	"fmt"
	"sort"
	"time"
)

const CognitiveRecordSchemaVersion uint8 = 1

// CognitiveInferenceRecord is the reproducible output of one Mind evaluation.
// It records the epistemic gate, Zyrion result, fractal trace, rules, proposals,
// and all immutable evidence references consulted by that pass.
type CognitiveInferenceRecord struct {
	BeliefValue    ZyrionValue        `json:"belief_value"`
	Value          ZyrionValue        `json:"value"`
	Fractal        ZyrionResolutionResult `json:"fractal"`
	RuleResults    []ZyrionRuleResult `json:"rule_results,omitempty"`
	Proposals      []MindActionRequest `json:"proposals,omitempty"`
	EvidenceCIDs   []string           `json:"evidence_cids"`
}

// CognitiveRecord binds the beliefs and inference that motivated one accepted
// transition. It is stored inside the same immutable Record block as the state
// transition, so recovery cannot observe one without the other.
type CognitiveRecord struct {
	SchemaVersion   uint8                    `json:"schema_version"`
	RootCID         RootCID                  `json:"root_cid"`
	TransitionID    string                   `json:"transition_id"`
	ObservedVersion uint64                   `json:"observed_version"`
	CreatedAt       time.Time                `json:"created_at"`
	Beliefs         []CoreBelief             `json:"beliefs"`
	Inference       CognitiveInferenceRecord `json:"inference"`
	AcceptedProposal MindActionRequest        `json:"accepted_proposal"`
}

// NewCognitiveRecord creates a deterministic, defensive snapshot of a Mind pass
// and identifies exactly which proposal the caller intends Gene to execute.
func NewCognitiveRecord(transitionID string, evaluation MindEvaluation, beliefs []CoreBelief, accepted MindActionRequest, createdAt time.Time) (CognitiveRecord, error) {
	record := CognitiveRecord{
		SchemaVersion: CognitiveRecordSchemaVersion,
		RootCID: evaluation.RootCID,
		TransitionID: transitionID,
		ObservedVersion: evaluation.ObservedVersion,
		CreatedAt: createdAt.UTC(),
		Beliefs: make([]CoreBelief, len(beliefs)),
		Inference: CognitiveInferenceRecord{
			BeliefValue: evaluation.BeliefValue,
			Value: evaluation.Value,
			Fractal: evaluation.Fractal,
			RuleResults: append([]ZyrionRuleResult(nil), evaluation.RuleResults...),
			Proposals: cloneMindActions(evaluation.Actions),
			EvidenceCIDs: append([]string(nil), evaluation.EvidenceCIDs...),
		},
		AcceptedProposal: cloneMindAction(accepted),
	}
	for i := range beliefs {
		record.Beliefs[i] = beliefs[i].Clone()
	}
	record.Inference.Fractal.Steps = append([]ZyrionResolutionStep(nil), evaluation.Fractal.Steps...)
	for i := range record.Inference.RuleResults {
		if evaluation.RuleResults[i].Proposal != nil {
			proposal := *evaluation.RuleResults[i].Proposal
			record.Inference.RuleResults[i].Proposal = &proposal
		}
	}
	sort.Strings(record.Inference.EvidenceCIDs)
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
		!record.Inference.BeliefValue.Valid() || record.Inference.Value != ZyrionTrue {
		return fmt.Errorf("%w: invalid cognitive record", ErrCorruptRecord)
	}
	evidence := make(map[string]struct{})
	for _, belief := range record.Beliefs {
		if err := belief.Validate(); err != nil || belief.RootCID != record.RootCID {
			return fmt.Errorf("%w: cognitive record contains invalid or foreign belief", ErrCorruptRecord)
		}
		for _, reference := range belief.Evidence {
			evidence[reference.CID] = struct{}{}
		}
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
	foundAccepted := false
	for _, proposal := range record.Inference.Proposals {
		if proposal.RootCID != record.RootCID || proposal.ExpectedVersion != record.ObservedVersion ||
			len(proposal.EvidenceCIDs) != len(expectedEvidence) {
			return fmt.Errorf("%w: proposal identity/version mismatch", ErrCorruptRecord)
		}
		for i := range expectedEvidence {
			if proposal.EvidenceCIDs[i] != expectedEvidence[i] {
				return fmt.Errorf("%w: proposal evidence mismatch", ErrCorruptRecord)
			}
		}
		if equalMindAction(proposal, record.AcceptedProposal) {
			foundAccepted = true
		}
	}
	if !foundAccepted || record.AcceptedProposal.RootCID != record.RootCID ||
		record.AcceptedProposal.ExpectedVersion != record.ObservedVersion {
		return fmt.Errorf("%w: accepted proposal is not part of Mind evaluation", ErrCorruptRecord)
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
	for i := range record.Beliefs {
		cloned.Beliefs[i] = record.Beliefs[i].Clone()
	}
	cloned.Inference.Fractal.Steps = append([]ZyrionResolutionStep(nil), record.Inference.Fractal.Steps...)
	cloned.Inference.RuleResults = append([]ZyrionRuleResult(nil), record.Inference.RuleResults...)
	for i := range cloned.Inference.RuleResults {
		if record.Inference.RuleResults[i].Proposal != nil {
			proposal := *record.Inference.RuleResults[i].Proposal
			cloned.Inference.RuleResults[i].Proposal = &proposal
		}
	}
	cloned.Inference.Proposals = cloneMindActions(record.Inference.Proposals)
	cloned.Inference.EvidenceCIDs = append([]string(nil), record.Inference.EvidenceCIDs...)
	cloned.AcceptedProposal = cloneMindAction(record.AcceptedProposal)
	return &cloned
}
