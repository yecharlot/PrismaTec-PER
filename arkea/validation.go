package arkea

import (
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// ValidationDimension is permanent: contextual relevance never removes a dimension.
type ValidationDimension string

const (
	DimensionInternal   ValidationDimension = "internal"
	DimensionRelational ValidationDimension = "relational"
	DimensionExternal   ValidationDimension = "external"
)

// FailureMode describes why a dimension rejected a creation.
type FailureMode uint8

const (
	FailureNone FailureMode = iota
	FailureCorrectable
	FailureRelationalConflict
	FailureStructuralInsufficiency
)

// DimensionAssessment is a contextual, evidence-bearing assessment.
// Zyrion Indeterminate is preserved; missing evidence is never guessed.
type DimensionAssessment struct {
	Dimension    ValidationDimension `json:"dimension"`
	Value        per.ZyrionValue      `json:"value"`
	Context      string               `json:"context"`
	Rationale    string               `json:"rationale"`
	EvidenceCIDs []string             `json:"evidence_cids,omitempty"`
	Failure      FailureMode          `json:"failure,omitempty"`
}

// ValidationDecision is a recommendation, not permission to mutate a PER entity.
type ValidationDecision uint8

const (
	DecisionAccept ValidationDecision = iota + 1
	DecisionGatherEvidence
	DecisionCorrect
	DecisionReorganize
	DecisionGenerateAbstraction
)

// ValidationReport retains every dimension and the evidence used by the unifier.
type ValidationReport struct {
	Value        per.ZyrionValue       `json:"value"`
	Decision     ValidationDecision    `json:"decision"`
	Assessments  []DimensionAssessment `json:"assessments"`
	EvidenceCIDs []string              `json:"evidence_cids"`
	Explanation  string                `json:"explanation"`
}

// UnifyValidation integrates all three permanent dimensions without majority voting.
// A contradiction cannot be outvoted. Context changes interpretation, not membership.
func UnifyValidation(assessments []DimensionAssessment) (ValidationReport, error) {
	if len(assessments) != 3 {
		return ValidationReport{}, fmt.Errorf("arkea: validation requires all three permanent dimensions")
	}
	expected := map[ValidationDimension]bool{
		DimensionInternal:   false,
		DimensionRelational: false,
		DimensionExternal:   false,
	}
	report := ValidationReport{Value: per.ZyrionTrue}
	hasIndeterminate := false
	highestFailure := FailureNone
	evidence := make(map[string]struct{})

	for _, assessment := range assessments {
		if _, exists := expected[assessment.Dimension]; !exists {
			return ValidationReport{}, fmt.Errorf("arkea: unknown validation dimension %q", assessment.Dimension)
		}
		if expected[assessment.Dimension] {
			return ValidationReport{}, fmt.Errorf("arkea: duplicate validation dimension %q", assessment.Dimension)
		}
		expected[assessment.Dimension] = true
		if !assessment.Value.Valid() {
			return ValidationReport{}, fmt.Errorf("arkea: invalid Zyrion value for %q", assessment.Dimension)
		}
		if strings.TrimSpace(assessment.Context) == "" || strings.TrimSpace(assessment.Rationale) == "" {
			return ValidationReport{}, fmt.Errorf("arkea: dimension %q requires context and rationale", assessment.Dimension)
		}
		if assessment.Failure > FailureStructuralInsufficiency {
			return ValidationReport{}, fmt.Errorf("arkea: invalid failure mode")
		}
		if assessment.Value == per.ZyrionTrue && assessment.Failure != FailureNone {
			return ValidationReport{}, fmt.Errorf("arkea: successful assessment cannot declare a failure mode")
		}
		if assessment.Value == per.ZyrionFalse {
			report.Value = per.ZyrionFalse
			if assessment.Failure > highestFailure {
				highestFailure = assessment.Failure
			}
		}
		if assessment.Value == per.ZyrionIndeterminate {
			hasIndeterminate = true
		}
		for _, cid := range assessment.EvidenceCIDs {
			if strings.TrimSpace(cid) == "" {
				return ValidationReport{}, fmt.Errorf("arkea: empty evidence CID")
			}
			evidence[cid] = struct{}{}
		}
		copyAssessment := assessment
		copyAssessment.EvidenceCIDs = append([]string(nil), assessment.EvidenceCIDs...)
		report.Assessments = append(report.Assessments, copyAssessment)
	}
	for dimension, present := range expected {
		if !present {
			return ValidationReport{}, fmt.Errorf("arkea: missing validation dimension %q", dimension)
		}
	}
	sort.Slice(report.Assessments, func(i, j int) bool {
		return report.Assessments[i].Dimension < report.Assessments[j].Dimension
	})
	for cid := range evidence {
		report.EvidenceCIDs = append(report.EvidenceCIDs, cid)
	}
	sort.Strings(report.EvidenceCIDs)

	switch {
	case report.Value == per.ZyrionFalse:
		switch highestFailure {
		case FailureStructuralInsufficiency:
			report.Decision = DecisionGenerateAbstraction
			report.Explanation = "A structural insufficiency was identified; generate a candidate abstraction and validate it again."
		case FailureRelationalConflict:
			report.Decision = DecisionReorganize
			report.Explanation = "A relational conflict was identified; reorganize the relevant relationships and validate again."
		default:
			report.Decision = DecisionCorrect
			report.Explanation = "At least one dimension contradicted the creation; correct the identified defect before acceptance."
		}
	case hasIndeterminate:
		report.Value = per.ZyrionIndeterminate
		report.Decision = DecisionGatherEvidence
		report.Explanation = "At least one dimension remains indeterminate; gather evidence or perform a bounded further evaluation."
	default:
		report.Value = per.ZyrionTrue
		report.Decision = DecisionAccept
		report.Explanation = "All three dimensions support the creation within their declared contexts."
	}
	return report, nil
}
