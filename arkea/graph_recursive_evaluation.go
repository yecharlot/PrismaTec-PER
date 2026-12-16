package arkea

import (
	"fmt"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type GraphRecursiveCandidateAssessments struct {
	Need      []DimensionAssessment `json:"need"`
	Candidate []DimensionAssessment `json:"candidate"`
}

type GraphRecursiveCandidateEntry struct {
	NeedID    string                `json:"need_id"`
	Depth     int                   `json:"depth"`
	Candidate *AbstractionCandidate `json:"candidate,omitempty"`
	Value     per.ZyrionValue       `json:"value"`
	Decision  ValidationDecision    `json:"decision"`
	Reason    string                    `json:"reason,omitempty"`
	Composition *GraphCompositionAssessment `json:"composition,omitempty"`
}

type GraphRecursiveCandidateEvaluation struct {
	ParentRootCID per.RootCID                    `json:"parent_root_cid"`
	ParentVersion uint64                         `json:"parent_version"`
	Entries       []GraphRecursiveCandidateEntry `json:"entries"`
	Aggregate     RecursiveAbstractionAssessment `json:"aggregate"`
}

// EvaluateGraphRecursiveCandidates independently validates every discovered
// composition proposal. The caller supplies evidence-bearing assessments;
// missing assessments remain Indeterminate and never become synthetic proof.
func EvaluateGraphRecursiveCandidates(plan GraphRecursiveDecompositionPlan, assessments map[string]GraphRecursiveCandidateAssessments) (GraphRecursiveCandidateEvaluation, error) {
	return evaluateGraphRecursiveCandidates(plan, assessments, nil, false)
}

// EvaluateGraphRecursiveCandidatesWithComposition additionally requires an
// explicit typed parent/child contract for every proposal before candidate
// validation can contribute to an accepted recursive result.
func EvaluateGraphRecursiveCandidatesWithComposition(plan GraphRecursiveDecompositionPlan, assessments map[string]GraphRecursiveCandidateAssessments, contracts map[string]GraphCompositionContract) (GraphRecursiveCandidateEvaluation, error) {
	return evaluateGraphRecursiveCandidates(plan, assessments, contracts, true)
}

func evaluateGraphRecursiveCandidates(plan GraphRecursiveDecompositionPlan, assessments map[string]GraphRecursiveCandidateAssessments, contracts map[string]GraphCompositionContract, requireComposition bool) (GraphRecursiveCandidateEvaluation, error) {
	if plan.Root == nil || plan.ParentRootCID == "" {
		return GraphRecursiveCandidateEvaluation{}, fmt.Errorf("arkea: recursive graph plan has no root or parent identity")
	}
	result := GraphRecursiveCandidateEvaluation{
		ParentRootCID: plan.ParentRootCID,
		ParentVersion: plan.ParentVersion,
	}
	var visit func(*GraphRecursiveDecompositionNode) error
	visit = func(node *GraphRecursiveDecompositionNode) error {
		if node == nil {
			return nil
		}
		if node.Proposal != nil {
			entry := GraphRecursiveCandidateEntry{
				NeedID: node.Need.ID, Depth: node.Depth,
				Value: per.ZyrionIndeterminate, Decision: DecisionGatherEvidence,
			}
			contract, hasContract := contracts[node.Need.ID]
			if requireComposition && !hasContract {
				entry.Reason = "explicit typed parent/child composition contract has not been supplied"
			} else if requireComposition {
				composition, err := ValidateGraphComposition(contract)
				if err != nil {
					return fmt.Errorf("arkea: validate composition for need %q: %w", node.Need.ID, err)
				}
				entry.Composition = &composition
				entry.Value = composition.Value
				entry.Decision = DecisionGatherEvidence
				if composition.Value != per.ZyrionTrue {
					entry.Reason = composition.Explanation
				}
			}
			supplied, exists := assessments[node.Need.ID]
			if requireComposition && entry.Composition == nil {\n\t\t\t\tresult.Entries = append(result.Entries, entry)\n\t\t\t} else if entry.Composition != nil && entry.Composition.Value != per.ZyrionTrue {
				result.Entries = append(result.Entries, entry)
			} else if !exists {
				entry.Reason = "independent need and candidate assessments have not been supplied"
				result.Entries = append(result.Entries, entry)
			} else {
				request, err := BuildCandidateRequest(*node.Proposal, supplied.Need, supplied.Candidate)
				if err != nil {
					return fmt.Errorf("arkea: build candidate for need %q: %w", node.Need.ID, err)
				}
				candidate, err := GenerateCandidate(request)
				if err != nil {
					return fmt.Errorf("arkea: validate candidate for need %q: %w", node.Need.ID, err)
				}
				entry.Candidate = &candidate
				entry.Value = candidate.Validation.Value
				entry.Decision = candidate.Validation.Decision
				if entry.Composition != nil && entry.Composition.Value == per.ZyrionTrue {
					entry.Value = candidate.Validation.Value
					entry.Decision = candidate.Validation.Decision
				}
				if !candidate.Eligible && entry.Reason == "" {
					entry.Reason = candidate.Validation.Explanation
				}
			}
			result.Entries = append(result.Entries, entry)
		} else {
			result.Entries = append(result.Entries, GraphRecursiveCandidateEntry{
				NeedID: node.Need.ID, Depth: node.Depth,
				Value: per.ZyrionIndeterminate, Decision: DecisionGatherEvidence,
				Reason: node.Reason,
			})
		}
		for _, child := range node.Children {
			if err := visit(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(plan.Root); err != nil {
		return GraphRecursiveCandidateEvaluation{}, err
	}

	assessmentEntries := make([]RecursiveAbstractionEntry, 0, len(result.Entries))
	for _, entry := range result.Entries {
		candidate := AbstractionCandidate{
			Eligible:   entry.Candidate != nil && entry.Candidate.Eligible,
			Validation: ValidationReport{Value: entry.Value, Decision: entry.Decision},
		}
		assessmentEntries = append(assessmentEntries, RecursiveAbstractionEntry{Candidate: candidate})
	}
	incomplete := plan.Truncated || len(plan.DeferredNeedIDs) > 0 || len(plan.UnresolvedNeedIDs) > 0
	for _, entry := range result.Entries {
		if entry.Candidate == nil {
			incomplete = true
		}
	}
	result.Aggregate = aggregateRecursiveAbstraction(assessmentEntries, incomplete)
	return result, nil
}
