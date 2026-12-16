package arkea

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const (
	maxGraphDecompositionCandidates = 64
	maxGraphDecompositionTokens     = 128
)

// GraphDecompositionOptions bounds deterministic graph search.
type GraphDecompositionOptions struct {
	MaxCandidates int `json:"max_candidates"`
}

// GraphCapabilityMatch is a graph-backed capability reference that overlaps
// the structured need lexically. The score is a retrieval signal, not proof.
type GraphCapabilityMatch struct {
	AbstractionRef    GraphObjectRef `json:"abstraction_ref"`
	Capability        Capability     `json:"capability"`
	SourceAbstraction Abstraction    `json:"source_abstraction"`
	MatchedTerms      []string       `json:"matched_terms"`
	EvidenceCIDs      []string       `json:"evidence_cids"`
	Score             int            `json:"score"`
}

// GraphDecompositionProposal proposes combining two existing capabilities.
// The proposal is deliberately not a generated or validated abstraction.
type GraphDecompositionProposal struct {
	NeedID             string                 `json:"need_id"`
	Need               IntellectualNeed       `json:"need"`
	ParentRootCID      per.RootCID            `json:"parent_root_cid"`
	ParentVersion      uint64                 `json:"parent_version"`
	Components         []GraphCapabilityMatch `json:"components"`
	ChildNeeds         []IntellectualNeed     `json:"child_needs"`
	ProposedCapability Capability             `json:"proposed_capability"`
	UncoveredTerms     []string               `json:"uncovered_terms,omitempty"`
	Score              int                    `json:"score"`
	RequiresAssessment bool                   `json:"requires_assessment"`
}

// DiscoverGraphDecompositions searches versioned abstraction objects in the
// intellectual graph for capability pairs relevant to a structured need.
// Matching is intentionally lexical and explainable: it proposes candidates,
// never infers truth, structural insufficiency, or semantic completeness.
func DiscoverGraphDecompositions(graph IntellectualGraph, need IntellectualNeed, parentRootCID per.RootCID, parentVersion uint64, options GraphDecompositionOptions) ([]GraphDecompositionProposal, error) {
	if err := graph.Validate(); err != nil {
		return nil, fmt.Errorf("arkea: invalid intellectual graph: %w", err)
	}
	if err := validateIntellectualNeed(need); err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(parentRootCID)) == "" {
		return nil, fmt.Errorf("arkea: parent RootCID is required")
	}
	if options.MaxCandidates < 1 || options.MaxCandidates > maxGraphDecompositionCandidates {
		return nil, fmt.Errorf("arkea: graph decomposition candidate budget must be between 1 and %d", maxGraphDecompositionCandidates)
	}
	queryTerms := graphNeedTerms(need)
	if len(queryTerms) == 0 {
		return nil, fmt.Errorf("arkea: need contains no searchable terms")
	}
	if len(queryTerms) > maxGraphDecompositionTokens {
		return nil, fmt.Errorf("arkea: need exceeds the %d-term graph search bound", maxGraphDecompositionTokens)
	}

	matches := make([]GraphCapabilityMatch, 0)
	for _, object := range graph.Objects {
		if object.Kind != GraphObjectAbstraction || len(object.EvidenceCIDs) == 0 {
			continue
		}
		var abstraction Abstraction
		if err := json.Unmarshal(object.Payload, &abstraction); err != nil {
			return nil, fmt.Errorf("arkea: decode abstraction object %q: %w", object.ID, err)
		}
		if err := abstraction.Validate(); err != nil {
			return nil, fmt.Errorf("arkea: invalid abstraction object %q: %w", object.ID, err)
		}
		ref := GraphObjectRef{RootCID: graph.RootCID, ObjectID: object.ID, Version: object.Version}
		for _, capability := range abstraction.Capabilities {
			capabilityTerms := graphCapabilityTerms(capability)
			overlap := intersectTerms(queryTerms, capabilityTerms)
			if len(overlap) == 0 {
				continue
			}
			matches = append(matches, GraphCapabilityMatch{
				AbstractionRef: ref, Capability: capability, SourceAbstraction: abstraction, MatchedTerms: overlap,
				EvidenceCIDs: append([]string(nil), object.EvidenceCIDs...), Score: len(overlap),
			})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Score != matches[j].Score {
			return matches[i].Score > matches[j].Score
		}
		if matches[i].AbstractionRef.ObjectID != matches[j].AbstractionRef.ObjectID {
			return matches[i].AbstractionRef.ObjectID < matches[j].AbstractionRef.ObjectID
		}
		if matches[i].AbstractionRef.Version != matches[j].AbstractionRef.Version {
			return matches[i].AbstractionRef.Version < matches[j].AbstractionRef.Version
		}
		return matches[i].Capability.ID < matches[j].Capability.ID
	})

	proposals := make([]GraphDecompositionProposal, 0)
	for i := 0; i < len(matches); i++ {
		for j := i + 1; j < len(matches); j++ {
			if matches[i].AbstractionRef == matches[j].AbstractionRef &&
				matches[i].Capability.ID == matches[j].Capability.ID {
				continue
			}
			covered := unionTerms(matches[i].MatchedTerms, matches[j].MatchedTerms)
			if len(covered) < 2 {
				continue
			}
			uncovered := differenceTerms(queryTerms, covered)
			first, second := matches[i], matches[j]
			childNeeds := []IntellectualNeed{
				graphComponentNeed(need, first),
				graphComponentNeed(need, second),
			}
			sort.Slice(childNeeds, func(a, b int) bool { return childNeeds[a].ID < childNeeds[b].ID })
			proposal := GraphDecompositionProposal{
				NeedID: need.ID, Need: cloneNeed(need), ParentRootCID: parentRootCID, ParentVersion: parentVersion,
				Components: []GraphCapabilityMatch{first, second}, ChildNeeds: childNeeds,
				ProposedCapability: Capability{
					ID:          need.RequiredCapabilityID,
					Description: "Proposed composition of " + first.Capability.Description + " and " + second.Capability.Description,
					Contract:    "Unvalidated composition proposal for outcome: " + need.RequiredOutcome,
				},
				UncoveredTerms:     uncovered,
				Score:              first.Score + second.Score,
				RequiresAssessment: true,
			}
			proposals = append(proposals, proposal)
		}
	}
	sort.Slice(proposals, func(i, j int) bool {
		if proposals[i].Score != proposals[j].Score {
			return proposals[i].Score > proposals[j].Score
		}
		left := graphProposalKey(proposals[i])
		right := graphProposalKey(proposals[j])
		return left < right
	})
	if len(proposals) > options.MaxCandidates {
		proposals = proposals[:options.MaxCandidates]
	}
	return proposals, nil
}

func graphComponentNeed(parent IntellectualNeed, match GraphCapabilityMatch) IntellectualNeed {
	return IntellectualNeed{
		ID:                   parent.ID + "/component/" + string(match.AbstractionRef.RootCID) + "/" + match.AbstractionRef.ObjectID + "/" + fmt.Sprint(match.AbstractionRef.Version) + "/" + match.Capability.ID,
		Problem:              "Determine whether capability " + match.Capability.ID + " contributes to the parent problem: " + parent.Problem + " and outcome: " + parent.RequiredOutcome + ".",
		RequiredOutcome:      match.Capability.Contract,
		RequiredCapabilityID: match.Capability.ID,
		Context:              parent.Context + " / recursive component of " + parent.ID,
		EvidenceCIDs:         append([]string(nil), match.EvidenceCIDs...),
	}
}

func graphProposalKey(proposal GraphDecompositionProposal) string {
	parts := make([]string, 0, len(proposal.Components))
	for _, component := range proposal.Components {
		parts = append(parts, component.abstractionKey())
	}
	sort.Strings(parts)
	return strings.Join(parts, "|")
}

// abstractionKey returns a stable identity for the matched capability source.
func (m GraphCapabilityMatch) abstractionKey() string {
	return fmt.Sprintf("%s|%s|%d|%s", m.AbstractionRef.RootCID, m.AbstractionRef.ObjectID, m.AbstractionRef.Version, m.Capability.ID)
}

func graphNeedTerms(need IntellectualNeed) []string {
	terms := append(graphTokens(need.Problem), graphTokens(need.RequiredOutcome)...)
	terms = append(terms, graphTokens(need.Context)...)
	return uniqueSorted(terms)
}

func graphCapabilityTerms(capability Capability) []string {
	return uniqueSorted(append(graphTokens(capability.Description), graphTokens(capability.Contract)...))
}

func graphTokens(value string) []string {
	words := strings.FieldsFunc(strings.ToLower(value), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	stop := map[string]struct{}{
		"a": {}, "an": {}, "and": {}, "as": {}, "at": {}, "by": {}, "for": {},
		"from": {}, "in": {}, "into": {}, "is": {}, "of": {}, "on": {}, "or": {},
		"the": {}, "to": {}, "under": {}, "with": {}, "whether": {}, "declared": {},
		"capability": {}, "current": {}, "produce": {}, "proposed": {}, "validated": {},
	}
	terms := make([]string, 0, len(words))
	for _, word := range words {
		if len([]rune(word)) < 3 {
			continue
		}
		if _, ignored := stop[word]; ignored {
			continue
		}
		terms = append(terms, word)
	}
	return uniqueSorted(terms)
}

func intersectTerms(left, right []string) []string {
	rightSet := make(map[string]struct{}, len(right))
	for _, term := range right {
		rightSet[term] = struct{}{}
	}
	out := make([]string, 0)
	for _, term := range left {
		if _, ok := rightSet[term]; ok {
			out = append(out, term)
		}
	}
	return out
}

func unionTerms(left, right []string) []string {
	return uniqueSorted(append(append([]string(nil), left...), right...))
}

func differenceTerms(left, right []string) []string {
	rightSet := make(map[string]struct{}, len(right))
	for _, term := range right {
		rightSet[term] = struct{}{}
	}
	out := make([]string, 0)
	for _, term := range left {
		if _, ok := rightSet[term]; !ok {
			out = append(out, term)
		}
	}
	return out
}

// BuildCandidateRequest converts a graph proposal into the existing candidate
// generator contract. Assessments are supplied by an independent evaluator;
// this adapter never manufactures validation or evidence.
func BuildCandidateRequest(proposal GraphDecompositionProposal, needAssessments, candidateAssessments []DimensionAssessment) (CandidateRequest, error) {
	if !proposal.RequiresAssessment || len(proposal.Components) != 2 || proposal.Need.ID == "" || proposal.NeedID != proposal.Need.ID || strings.TrimSpace(string(proposal.ParentRootCID)) == "" {
		return CandidateRequest{}, fmt.Errorf("arkea: incomplete graph decomposition proposal")
	}
	abstractions := make(map[string]Abstraction)
	sources := make([]CapabilitySource, 0, len(proposal.Components))
	for _, component := range proposal.Components {
		abstraction := component.SourceAbstraction
		if err := abstraction.Validate(); err != nil {
			return CandidateRequest{}, fmt.Errorf("arkea: invalid proposed source abstraction: %w", err)
		}
		capabilityFound := false
		for _, declared := range abstraction.Capabilities {
			if declared == component.Capability {
				capabilityFound = true
				break
			}
		}
		if !capabilityFound {
			return CandidateRequest{}, fmt.Errorf("arkea: graph proposal capability does not match its source abstraction")
		}
		if strings.TrimSpace(string(component.AbstractionRef.RootCID)) == "" || strings.TrimSpace(component.AbstractionRef.ObjectID) == "" || component.AbstractionRef.Version == 0 {
			return CandidateRequest{}, fmt.Errorf("arkea: incomplete graph abstraction reference")
		}
		key := sourceAbstractionKey(abstraction.RootCID, abstraction.EntityVersion)
		if previous, exists := abstractions[key]; exists {
			previousJSON, previousErr := json.Marshal(previous)
			currentJSON, currentErr := json.Marshal(abstraction)
			if previousErr != nil || currentErr != nil || !bytes.Equal(previousJSON, currentJSON) {
				return CandidateRequest{}, fmt.Errorf("arkea: conflicting descriptors for source abstraction %q", key)
			}
		} else {
			abstractions[key] = abstraction
		}
		sources = append(sources, CapabilitySource{
			RootCID: abstraction.RootCID, EntityVersion: abstraction.EntityVersion,
			CapabilityID: component.Capability.ID,
		})
	}
	sourceAbstractions := make([]Abstraction, 0, len(abstractions))
	for _, abstraction := range abstractions {
		sourceAbstractions = append(sourceAbstractions, abstraction)
	}
	sort.Slice(sourceAbstractions, func(i, j int) bool {
		if sourceAbstractions[i].RootCID != sourceAbstractions[j].RootCID {
			return sourceAbstractions[i].RootCID < sourceAbstractions[j].RootCID
		}
		return sourceAbstractions[i].EntityVersion < sourceAbstractions[j].EntityVersion
	})
	return CandidateRequest{
		ParentRootCID: proposal.ParentRootCID, ParentVersion: proposal.ParentVersion,
		Need: cloneNeed(proposal.Need), SourceAbstractions: sourceAbstractions,
		Sources: sources, ProposedCapability: proposal.ProposedCapability,
		NeedAssessments:      append([]DimensionAssessment(nil), needAssessments...),
		CandidateAssessments: append([]DimensionAssessment(nil), candidateAssessments...),
	}, nil
}
