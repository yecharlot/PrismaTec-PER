package arkea

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// IntellectualNeed is a structured description of a demonstrated capability
// gap. It is not free-form intent and does not itself authorize generation.
type IntellectualNeed struct {
	ID                   string   `json:"id"`
	Problem              string   `json:"problem"`
	RequiredOutcome      string   `json:"required_outcome"`
	RequiredCapabilityID string   `json:"required_capability_id"`
	Context              string   `json:"context"`
	EvidenceCIDs         []string `json:"evidence_cids"`
}

// CapabilitySource identifies one capability exposed by a versioned abstraction.
type CapabilitySource struct {
	RootCID       per.RootCID `json:"root_cid"`
	EntityVersion uint64      `json:"entity_version"`
	CapabilityID  string      `json:"capability_id"`
}

// CandidateRequest asks ARKEA to compose a proposed capability from at least
// two declared source capabilities. All assessments are supplied explicitly;
// this first generator does not pretend to be an autonomous evaluator.
type CandidateRequest struct {
	ParentRootCID        per.RootCID           `json:"parent_root_cid"`
	ParentVersion        uint64                `json:"parent_version"`
	Need                 IntellectualNeed      `json:"need"`
	SourceAbstractions   []Abstraction         `json:"source_abstractions"`
	Sources              []CapabilitySource    `json:"sources"`
	ProposedCapability   Capability            `json:"proposed_capability"`
	Relations            []Relation            `json:"relations"`
	Constraints          []Constraint          `json:"constraints"`
	NeedAssessments      []DimensionAssessment `json:"need_assessments"`
	CandidateAssessments []DimensionAssessment `json:"candidate_assessments"`
}

// AbstractionCandidate is provisional. CandidateID is a content fingerprint,
// not a PER RootCID, entity identity, custody token, or authorization.
type AbstractionCandidate struct {
	CandidateID    string             `json:"candidate_id"`
	ParentRootCID  per.RootCID        `json:"parent_root_cid"`
	ParentVersion  uint64             `json:"parent_version"`
	Need           IntellectualNeed   `json:"need"`
	Descriptor     AbstractionSpec    `json:"descriptor"`
	Sources        []CapabilitySource `json:"sources"`
	NeedValidation ValidationReport   `json:"need_validation"`
	Validation     ValidationReport   `json:"validation"`
	Eligible       bool               `json:"eligible"`
}

// GenerateCandidate creates a proposal only after the existing structure has
// been validated as structurally insufficient. It then independently validates
// the candidate across all three permanent dimensions. It never creates or
// mutates a PER entity; persistence and authority remain with PER.
func GenerateCandidate(request CandidateRequest) (AbstractionCandidate, error) {
	if request.ParentRootCID == "" || strings.TrimSpace(string(request.ParentRootCID)) == "" {
		return AbstractionCandidate{}, fmt.Errorf("arkea: parent RootCID is required")
	}
	if err := validateIntellectualNeed(request.Need); err != nil {
		return AbstractionCandidate{}, err
	}

	needReport, err := UnifyValidation(request.NeedAssessments)
	if err != nil {
		return AbstractionCandidate{}, fmt.Errorf("arkea: validate existing structure: %w", err)
	}
	if needReport.Decision != DecisionGenerateAbstraction {
		return AbstractionCandidate{}, fmt.Errorf("arkea: generation requires a validated structural insufficiency")
	}
	if err := requireAssessmentEvidence(needReport.Assessments); err != nil {
		return AbstractionCandidate{}, fmt.Errorf("arkea: existing-structure assessment: %w", err)
	}

	sources, provenance, err := validateCapabilitySources(request)
	if err != nil {
		return AbstractionCandidate{}, err
	}
	if strings.TrimSpace(request.ProposedCapability.ID) == "" ||
		request.ProposedCapability.ID != request.Need.RequiredCapabilityID ||
		strings.TrimSpace(request.ProposedCapability.Description) == "" ||
		strings.TrimSpace(request.ProposedCapability.Contract) == "" {
		return AbstractionCandidate{}, fmt.Errorf("arkea: proposed capability must satisfy the structured need and declare its contract")
	}
	if err := validateCandidateParts(request.Relations, request.Constraints); err != nil {
		return AbstractionCandidate{}, err
	}

	candidateReport, err := UnifyValidation(request.CandidateAssessments)
	if err != nil {
		return AbstractionCandidate{}, fmt.Errorf("arkea: validate candidate: %w", err)
	}
	if err := requireAssessmentEvidence(candidateReport.Assessments); err != nil {
		return AbstractionCandidate{}, fmt.Errorf("arkea: candidate assessment: %w", err)
	}

	descriptor := AbstractionSpec{
		Label:        request.ProposedCapability.Description,
		Relations:    cloneRelations(request.Relations),
		Capabilities: []Capability{request.ProposedCapability},
		Constraints:  cloneConstraints(request.Constraints),
		Provenance:   provenance,
	}
	candidate := AbstractionCandidate{
		ParentRootCID:  request.ParentRootCID,
		ParentVersion:  request.ParentVersion,
		Need:           cloneNeed(request.Need),
		Descriptor:     descriptor,
		Sources:        sources,
		NeedValidation: needReport,
		Validation:     candidateReport,
		Eligible:       candidateReport.Value == per.ZyrionTrue && candidateReport.Decision == DecisionAccept,
	}
	fingerprint, err := candidateFingerprint(candidate)
	if err != nil {
		return AbstractionCandidate{}, fmt.Errorf("arkea: fingerprint candidate: %w", err)
	}
	candidate.CandidateID = "arkea-candidate:sha256:" + fingerprint
	return candidate, nil
}

func validateIntellectualNeed(need IntellectualNeed) error {
	if strings.TrimSpace(need.ID) == "" || strings.TrimSpace(need.Problem) == "" ||
		strings.TrimSpace(need.RequiredOutcome) == "" || strings.TrimSpace(need.RequiredCapabilityID) == "" ||
		strings.TrimSpace(need.Context) == "" {
		return fmt.Errorf("arkea: intellectual need requires ID, problem, outcome, capability ID, and context")
	}
	if len(uniqueSorted(need.EvidenceCIDs)) == 0 || len(uniqueSorted(need.EvidenceCIDs)) != len(need.EvidenceCIDs) {
		return fmt.Errorf("arkea: intellectual need requires unique evidence references")
	}
	for _, cid := range need.EvidenceCIDs {
		if strings.TrimSpace(cid) == "" {
			return fmt.Errorf("arkea: intellectual need contains empty evidence reference")
		}
	}
	return nil
}

func validateCapabilitySources(request CandidateRequest) ([]CapabilitySource, []Provenance, error) {
	if len(request.Sources) < 2 {
		return nil, nil, fmt.Errorf("arkea: candidate generation requires at least two underlying capability sources")
	}
	abstractions := make(map[string]Abstraction, len(request.SourceAbstractions))
	for _, abstraction := range request.SourceAbstractions {
		if err := abstraction.Validate(); err != nil {
			return nil, nil, fmt.Errorf("arkea: invalid source abstraction: %w", err)
		}
		key := sourceAbstractionKey(abstraction.RootCID, abstraction.EntityVersion)
		if _, exists := abstractions[key]; exists {
			return nil, nil, fmt.Errorf("arkea: duplicate source abstraction %q", key)
		}
		abstractions[key] = abstraction
	}

	sources := append([]CapabilitySource(nil), request.Sources...)
	sort.Slice(sources, func(i, j int) bool {
		if sources[i].RootCID != sources[j].RootCID {
			return sources[i].RootCID < sources[j].RootCID
		}
		if sources[i].EntityVersion != sources[j].EntityVersion {
			return sources[i].EntityVersion < sources[j].EntityVersion
		}
		return sources[i].CapabilityID < sources[j].CapabilityID
	})
	seen := make(map[string]struct{}, len(sources))
	provenanceByRoot := make(map[per.RootCID]Provenance)
	for _, source := range sources {
		if source.RootCID == "" || strings.TrimSpace(source.CapabilityID) == "" {
			return nil, nil, fmt.Errorf("arkea: capability source requires RootCID and capability ID")
		}
		key := sourceAbstractionKey(source.RootCID, source.EntityVersion)
		abstraction, exists := abstractions[key]
		if !exists {
			return nil, nil, fmt.Errorf("arkea: capability source has no matching abstraction %q", key)
		}
		sourceKey := key + "\x00" + source.CapabilityID
		if _, exists := seen[sourceKey]; exists {
			return nil, nil, fmt.Errorf("arkea: duplicate capability source %q", sourceKey)
		}
		seen[sourceKey] = struct{}{}
		found := false
		for _, capability := range abstraction.Capabilities {
			if capability.ID == source.CapabilityID {
				found = true
				break
			}
		}
		if !found {
			return nil, nil, fmt.Errorf("arkea: source abstraction does not expose capability %q", source.CapabilityID)
		}
		if _, exists := provenanceByRoot[source.RootCID]; !exists {
			provenanceByRoot[source.RootCID] = Provenance{
				ParentRootCID: source.RootCID,
				ParentVersion: source.EntityVersion,
				Relation:      "composed-from-capability",
			}
		}
	}
	if len(seen) < 2 {
		return nil, nil, fmt.Errorf("arkea: candidate requires two distinct underlying capabilities")
	}
	provenance := make([]Provenance, 0, len(provenanceByRoot))
	for _, item := range provenanceByRoot {
		provenance = append(provenance, item)
	}
	sort.Slice(provenance, func(i, j int) bool { return provenance[i].ParentRootCID < provenance[j].ParentRootCID })
	return sources, provenance, nil
}

func validateCandidateParts(relations []Relation, constraints []Constraint) error {
	if err := uniqueIDs("candidate relation", relationIDs(relations)); err != nil {
		return err
	}
	for _, relation := range relations {
		if strings.TrimSpace(relation.Predicate) == "" || strings.TrimSpace(relation.Target) == "" {
			return fmt.Errorf("arkea: candidate relation requires predicate and target")
		}
	}
	if err := uniqueIDs("candidate constraint", constraintIDs(constraints)); err != nil {
		return err
	}
	for _, constraint := range constraints {
		if strings.TrimSpace(constraint.Statement) == "" {
			return fmt.Errorf("arkea: candidate constraint requires a statement")
		}
	}
	return nil
}

func requireAssessmentEvidence(assessments []DimensionAssessment) error {
	for _, assessment := range assessments {
		if len(assessment.EvidenceCIDs) == 0 {
			return fmt.Errorf("dimension %q has no evidence reference", assessment.Dimension)
		}
	}
	return nil
}

func sourceAbstractionKey(root per.RootCID, version uint64) string {
	return fmt.Sprintf("%s\x00%d", root, version)
}

func cloneNeed(need IntellectualNeed) IntellectualNeed {
	need.EvidenceCIDs = append([]string(nil), need.EvidenceCIDs...)
	return need
}

func cloneRelations(items []Relation) []Relation {
	out := append([]Relation(nil), items...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func cloneConstraints(items []Constraint) []Constraint {
	out := append([]Constraint(nil), items...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func candidateFingerprint(candidate AbstractionCandidate) (string, error) {
	candidate.CandidateID = ""
	payload, err := json.Marshal(candidate)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}
