package arkea

import (
	"encoding/json"
	"fmt"
	"sort"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// HypothesisReassessment reports how newly received observations changed a
// composition hypothesis. It is a pure evaluation; it does not persist state.
type HypothesisReassessment struct {
	Hypothesis             CompositionHypothesis `json:"hypothesis"`
	PreviousStatus         string                `json:"previous_status"`
	PreviousValue          per.ZyrionValue       `json:"previous_value"`
	NewEvidenceCIDs        []string              `json:"new_evidence_cids,omitempty"`
	Observations            []ReasoningFact       `json:"observations"`
	ObservationsConsidered int                   `json:"observations_considered"`
	Changed                bool                  `json:"changed"`
}

// ReassessCompositionHypothesis adds observations to the evidence context and
// re-evaluates the same rule. Only explicit True facts support induction;
// explicit False conclusions can refute a previously supported path; unknown
// and missing observations remain indeterminate.
func ReassessCompositionHypothesis(
	hypothesis CompositionHypothesis,
	observations []ReasoningFact,
) (HypothesisReassessment, error) {
	if err := validateCompositionHypothesis(hypothesis); err != nil {
		return HypothesisReassessment{}, err
	}
	if len(observations) == 0 || len(observations) > 2048 {
		return HypothesisReassessment{}, fmt.Errorf("arkea: reassessment requires 1..2048 observations")
	}

	facts := make([]ReasoningFact, 0, len(hypothesis.Examples)*3+len(hypothesis.Counterexamples)*3+len(observations))
	for _, example := range hypothesis.Examples {
		facts = append(facts, cloneFact(example.First), cloneFact(example.Second), cloneFact(example.Conclusion))
	}
	for _, example := range hypothesis.Counterexamples {
		facts = append(facts, cloneFact(example.First), cloneFact(example.Second), cloneFact(example.Conclusion))
	}
	newEvidence := make([]string, 0)
	for index, observation := range observations {
		if err := validateFact(observation); err != nil {
			return HypothesisReassessment{}, fmt.Errorf("arkea: reassessment observation %d: %w", index, err)
		}
		facts = append(facts, cloneFact(observation))
		newEvidence = append(newEvidence, observation.EvidenceCIDs...)
	}
	if len(facts) > 2048 {
		return HypothesisReassessment{}, fmt.Errorf("arkea: combined reassessment context exceeds 2048 facts")
	}

	discovered, err := DiscoverCompositions(facts, RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 1024})
	if err != nil {
		return HypothesisReassessment{}, err
	}
	var updated *CompositionHypothesis
	for index := range discovered {
		if discovered[index].Candidate.ID == hypothesis.Candidate.ID {
			copy := discovered[index]
			updated = &copy
			break
		}
	}
	if updated == nil {
		return HypothesisReassessment{}, fmt.Errorf("arkea: existing hypothesis could not be reconstructed from its evidence")
	}

	newEvidence = uniqueSorted(newEvidence)
	sort.Slice(updated.Examples, func(i, j int) bool {
		return factKey(updated.Examples[i].First)+"\x00"+factKey(updated.Examples[i].Second)+"\x00"+factKey(updated.Examples[i].Conclusion) <
			factKey(updated.Examples[j].First)+"\x00"+factKey(updated.Examples[j].Second)+"\x00"+factKey(updated.Examples[j].Conclusion)
	})
	// Compare the complete canonical result, not just its headline status.
	// Evidence-only revisions are meaningful intellectual-state changes.
	before, err := json.Marshal(hypothesis)
	if err != nil {
		return HypothesisReassessment{}, fmt.Errorf("arkea: encode previous hypothesis: %w", err)
	}
	after, err := json.Marshal(*updated)
	if err != nil {
		return HypothesisReassessment{}, fmt.Errorf("arkea: encode reassessed hypothesis: %w", err)
	}
	changed := string(before) != string(after)
	return HypothesisReassessment{
		Hypothesis:             *updated,
		PreviousStatus:         hypothesis.Status,
		PreviousValue:          hypothesis.Value,
		NewEvidenceCIDs:        newEvidence,
		Observations:            cloneReasoningFacts(observations),
		ObservationsConsidered: len(observations),
		Changed:                changed,
	}, nil
}

func cloneReasoningFacts(facts []ReasoningFact) []ReasoningFact {
	cloned := make([]ReasoningFact, len(facts))
	for i := range facts {
		cloned[i] = cloneFact(facts[i])
	}
	return cloned
}
