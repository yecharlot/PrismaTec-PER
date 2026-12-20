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

// GraphSchemaVersion identifies the first executable semantic graph contract.
const GraphSchemaVersion uint8 = 1

type GraphObjectKind string

const (
	GraphObjectAbstraction        GraphObjectKind = "abstraction"
	GraphObjectObservation        GraphObjectKind = "observation"
	GraphObjectEvidence           GraphObjectKind = "evidence-reference"
	GraphObjectHypothesis         GraphObjectKind = "hypothesis"
	GraphObjectRule               GraphObjectKind = "rule"
	GraphObjectDerivation         GraphObjectKind = "derivation"
	GraphObjectInquiry            GraphObjectKind = "inquiry"
	GraphObjectExperiment         GraphObjectKind = "experiment"
	GraphObjectValidation         GraphObjectKind = "validation-assessment"
	GraphObjectEngine             GraphObjectKind = "intellectual-engine"
	GraphObjectCandidate          GraphObjectKind = "abstraction-candidate"
	GraphObjectContribution       GraphObjectKind = "contribution"
	GraphObjectDecision           GraphObjectKind = "decision-record"
	GraphObjectInquiryConsumption GraphObjectKind = "inquiry-consumption"
	GraphObjectComputationalModel GraphObjectKind = "computational-model"
)

// GraphObjectRef identifies one immutable version, not merely a logical object.
// External must be explicit when RootCID differs from the graph's owner.
type GraphObjectRef struct {
	RootCID  per.RootCID `json:"root_cid"`
	ObjectID string      `json:"object_id"`
	Version  uint64      `json:"version"`
	External bool        `json:"external,omitempty"`
}

// GraphObject separates stable logical identity from immutable content versions.
// Payload is opaque to the graph model; kind-specific interpreters own its schema.
type GraphObject struct {
	RootCID       per.RootCID      `json:"root_cid"`
	ID            string           `json:"id"`
	Kind          GraphObjectKind  `json:"kind"`
	Version       uint64           `json:"version"`
	Payload       json.RawMessage  `json:"payload"`
	Provenance    []GraphObjectRef `json:"provenance,omitempty"`
	EvidenceCIDs  []string         `json:"evidence_cids,omitempty"`
	ContentDigest string           `json:"content_digest"`
}

type GraphRelationKind string

const (
	GraphSupports             GraphRelationKind = "supports"
	GraphContradicts          GraphRelationKind = "contradicts"
	GraphObservedIn           GraphRelationKind = "observed-in"
	GraphDerivedFrom          GraphRelationKind = "derived-from"
	GraphUsesRule             GraphRelationKind = "uses-rule"
	GraphExecutedByEngine     GraphRelationKind = "executed-by-engine"
	GraphGeneratedInResponse  GraphRelationKind = "generated-in-response-to"
	GraphTestsHypothesis      GraphRelationKind = "tests-hypothesis"
	GraphAnswersInquiry       GraphRelationKind = "answers-inquiry"
	GraphComposedFrom         GraphRelationKind = "composed-from"
	GraphRequiresCapability   GraphRelationKind = "requires-capability"
	GraphConstrainedBy        GraphRelationKind = "constrained-by"
	GraphAssessedBy           GraphRelationKind = "assessed-by"
	GraphSupersedes           GraphRelationKind = "supersedes"
	GraphCommittedBy          GraphRelationKind = "committed-by"
	GraphReferencesEvidence   GraphRelationKind = "references-evidence"
	GraphBelongsToAbstraction GraphRelationKind = "belongs-to-abstraction"
	GraphDecomposesInto       GraphRelationKind = "decomposes-into"
)

// GraphRelation is a versioned assertion. NonPropositional distinguishes
// structural links from propositions; otherwise Value must be a valid Zyrion value.
type GraphRelation struct {
	RootCID          per.RootCID       `json:"root_cid"`
	ID               string            `json:"id"`
	Kind             GraphRelationKind `json:"kind"`
	Version          uint64            `json:"version"`
	Source           GraphObjectRef    `json:"source"`
	Target           GraphObjectRef    `json:"target"`
	Value            *per.ZyrionValue  `json:"value,omitempty"`
	NonPropositional bool              `json:"non_propositional,omitempty"`
	Scope            []string          `json:"scope,omitempty"`
	Provenance       []GraphObjectRef  `json:"provenance,omitempty"`
	EvidenceCIDs     []string          `json:"evidence_cids,omitempty"`
}

// DerivationParticipant preserves the role of each participant in an n-ary
// inference. Multiple premises remain jointly represented by one derivation.
type DerivationParticipant struct {
	Role string         `json:"role"`
	Ref  GraphObjectRef `json:"ref"`
}

type GraphDerivation struct {
	RootCID      per.RootCID             `json:"root_cid"`
	ID           string                  `json:"id"`
	Version      uint64                  `json:"version"`
	Participants []DerivationParticipant `json:"participants"`
	Value        per.ZyrionValue         `json:"value"`
	EvidenceCIDs []string                `json:"evidence_cids,omitempty"`
}

// IntellectualGraph is an in-memory, owner-scoped semantic projection.
// PERIntellectualGraph persists its committed deltas; this value is only the materialized view.
type IntellectualGraph struct {
	SchemaVersion uint8             `json:"schema_version"`
	RootCID       per.RootCID       `json:"root_cid"`
	Objects       []GraphObject     `json:"objects"`
	Relations     []GraphRelation   `json:"relations"`
	Derivations   []GraphDerivation `json:"derivations"`
}

// NewGraphObject calculates a stable SHA-256 content digest over the immutable
// semantic content. It does not authenticate the author or establish truth.
func NewGraphObject(root per.RootCID, id string, kind GraphObjectKind, version uint64, payload json.RawMessage, provenance []GraphObjectRef, evidence []string) (GraphObject, error) {
	object := GraphObject{
		RootCID: root, ID: strings.TrimSpace(id), Kind: kind, Version: version,
		Payload:      append(json.RawMessage(nil), payload...),
		Provenance:   append([]GraphObjectRef(nil), provenance...),
		EvidenceCIDs: canonicalStrings(evidence),
	}
	object.Provenance = canonicalRefs(object.Provenance)
	if err := validateGraphObject(object, false); err != nil {
		return GraphObject{}, err
	}
	digest, err := graphObjectDigest(object)
	if err != nil {
		return GraphObject{}, err
	}
	object.ContentDigest = digest
	return object, nil
}

// Validate checks the complete graph deterministically without changing it.
// Missing local endpoints are errors; absent relations are never interpreted as False.
func (g IntellectualGraph) Validate() error {
	if g.SchemaVersion != GraphSchemaVersion || strings.TrimSpace(string(g.RootCID)) == "" {
		return fmt.Errorf("arkea: invalid graph schema or owner RootCID")
	}
	objects := make(map[string]GraphObject, len(g.Objects))
	objectKinds := make(map[string]GraphObjectKind, len(g.Objects))
	for i, object := range g.Objects {
		if err := validateGraphObject(object, true); err != nil {
			return fmt.Errorf("arkea: object %d: %w", i, err)
		}
		if object.RootCID != g.RootCID {
			return fmt.Errorf("arkea: object %q belongs to another RootCID", object.ID)
		}
		if priorKind, exists := objectKinds[object.ID]; exists && priorKind != object.Kind {
			return fmt.Errorf("arkea: logical object %q changed kind from %q to %q", object.ID, priorKind, object.Kind)
		}
		objectKinds[object.ID] = object.Kind
		key := graphObjectKey(object.ID, object.Version)
		if _, exists := objects[key]; exists {
			return fmt.Errorf("arkea: duplicate object identity/version %q", key)
		}
		objects[key] = object
	}
	resolve := func(ref GraphObjectRef) error {
		if strings.TrimSpace(string(ref.RootCID)) == "" || strings.TrimSpace(ref.ObjectID) == "" || ref.Version == 0 {
			return fmt.Errorf("arkea: incomplete object reference")
		}
		if ref.RootCID != g.RootCID {
			if !ref.External {
				return fmt.Errorf("arkea: cross-abstraction reference must be explicitly external")
			}
			return nil
		}
		if ref.External {
			return fmt.Errorf("arkea: local reference cannot be marked external")
		}
		if _, ok := objects[graphObjectKey(ref.ObjectID, ref.Version)]; !ok {
			return fmt.Errorf("arkea: unresolved local endpoint %q version %d", ref.ObjectID, ref.Version)
		}
		return nil
	}
	for _, object := range g.Objects {
		for _, ref := range object.Provenance {
			if err := resolve(ref); err != nil {
				return fmt.Errorf("arkea: object %q provenance: %w", object.ID, err)
			}
		}
	}
	seenRelations := make(map[string]struct{}, len(g.Relations))
	relationKinds := make(map[string]GraphRelationKind, len(g.Relations))
	for i, relation := range g.Relations {
		if relation.RootCID != g.RootCID || strings.TrimSpace(relation.ID) == "" || !validGraphRelationKind(relation.Kind) || relation.Version == 0 {
			return fmt.Errorf("arkea: relation %d has invalid identity, kind, or owner", i)
		}
		if relation.NonPropositional {
			if relation.Value != nil {
				return fmt.Errorf("arkea: non-propositional relation cannot carry a truth value")
			}
		} else if relation.Value == nil || !relation.Value.Valid() {
			return fmt.Errorf("arkea: relation %q requires a valid Zyrion value", relation.ID)
		}
		if err := validateNormalizedSet(relation.Scope, "relation scope"); err != nil {
			return fmt.Errorf("arkea: relation %q: %w", relation.ID, err)
		}
		if err := resolve(relation.Source); err != nil {
			return fmt.Errorf("arkea: relation %q source: %w", relation.ID, err)
		}
		if err := resolve(relation.Target); err != nil {
			return fmt.Errorf("arkea: relation %q target: %w", relation.ID, err)
		}
		if !relation.Source.External && !relation.Target.External {
			source := objects[graphObjectKey(relation.Source.ObjectID, relation.Source.Version)]
			target := objects[graphObjectKey(relation.Target.ObjectID, relation.Target.Version)]
			if err := validateRelationEndpointKinds(relation, source, target); err != nil {
				return fmt.Errorf("arkea: relation %q: %w", relation.ID, err)
			}
		}
		for _, ref := range relation.Provenance {
			if err := resolve(ref); err != nil {
				return fmt.Errorf("arkea: relation %q provenance: %w", relation.ID, err)
			}
		}
		if priorKind, exists := relationKinds[relation.ID]; exists && priorKind != relation.Kind {
			return fmt.Errorf("arkea: logical relation %q changed kind from %q to %q", relation.ID, priorKind, relation.Kind)
		}
		relationKinds[relation.ID] = relation.Kind
		key := graphObjectKey(relation.ID, relation.Version)
		if _, exists := seenRelations[key]; exists {
			return fmt.Errorf("arkea: duplicate relation identity/version %q", key)
		}
		seenRelations[key] = struct{}{}
		if err := validateEvidence(relation.EvidenceCIDs); err != nil {
			return fmt.Errorf("arkea: relation %q: %w", relation.ID, err)
		}
	}
	seenDerivations := make(map[string]struct{}, len(g.Derivations))
	for i, derivation := range g.Derivations {
		if derivation.RootCID != g.RootCID || strings.TrimSpace(derivation.ID) == "" || derivation.Version == 0 || !derivation.Value.Valid() {
			return fmt.Errorf("arkea: derivation %d has invalid identity, owner, or Zyrion value", i)
		}
		premises, rules, engines, conclusions := 0, 0, 0, 0
		participants := make(map[string]struct{}, len(derivation.Participants))
		for _, participant := range derivation.Participants {
			if strings.TrimSpace(participant.Role) == "" || participant.Role != strings.TrimSpace(participant.Role) {
				return fmt.Errorf("arkea: derivation %q has participant without a normalized role", derivation.ID)
			}
			refKey := fmt.Sprintf("%s|%s|%d|%s", participant.Ref.RootCID, participant.Ref.ObjectID, participant.Ref.Version, participant.Role)
			if _, exists := participants[refKey]; exists {
				return fmt.Errorf("arkea: derivation %q has duplicate participant %q", derivation.ID, refKey)
			}
			participants[refKey] = struct{}{}
			if err := resolve(participant.Ref); err != nil {
				return fmt.Errorf("arkea: derivation %q participant: %w", derivation.ID, err)
			}
			if participant.Ref.External {
				if participant.Role != "premise" {
					return fmt.Errorf("arkea: derivation %q cannot assign role %q to an external participant", derivation.ID, participant.Role)
				}
				premises++
				continue
			}
			object := objects[graphObjectKey(participant.Ref.ObjectID, participant.Ref.Version)]
			switch participant.Role {
			case "premise":
				premises++
				if object.Kind != GraphObjectObservation && object.Kind != GraphObjectEvidence && object.Kind != GraphObjectHypothesis {
					return fmt.Errorf("arkea: derivation %q premise has incompatible object kind %q", derivation.ID, object.Kind)
				}
			case "rule":
				rules++
				if object.Kind != GraphObjectRule {
					return fmt.Errorf("arkea: derivation %q rule participant is not a rule", derivation.ID)
				}
			case "engine":
				engines++
				if object.Kind != GraphObjectEngine {
					return fmt.Errorf("arkea: derivation %q engine participant is not an intellectual engine", derivation.ID)
				}
			case "conclusion":
				conclusions++
				if object.Kind != GraphObjectHypothesis && object.Kind != GraphObjectCandidate && object.Kind != GraphObjectDecision {
					return fmt.Errorf("arkea: derivation %q conclusion has incompatible object kind %q", derivation.ID, object.Kind)
				}
			default:
				return fmt.Errorf("arkea: derivation %q has unknown participant role %q", derivation.ID, participant.Role)
			}
		}
		if premises < 2 || rules != 1 || engines > 1 || conclusions > 1 {
			return fmt.Errorf("arkea: derivation %q requires at least two premises, exactly one rule, and at most one engine and conclusion", derivation.ID)
		}
		key := graphObjectKey(derivation.ID, derivation.Version)
		if _, exists := seenDerivations[key]; exists {
			return fmt.Errorf("arkea: duplicate derivation identity/version %q", key)
		}
		seenDerivations[key] = struct{}{}
		if err := validateEvidence(derivation.EvidenceCIDs); err != nil {
			return fmt.Errorf("arkea: derivation %q: %w", derivation.ID, err)
		}
	}
	return nil
}

func validateGraphObject(object GraphObject, verifyDigest bool) error {
	if strings.TrimSpace(string(object.RootCID)) == "" || strings.TrimSpace(object.ID) == "" ||
		object.ID != strings.TrimSpace(object.ID) || !validGraphObjectKind(object.Kind) || object.Version == 0 ||
		len(object.Payload) == 0 || !json.Valid(object.Payload) {
		return fmt.Errorf("invalid object identity, version, or JSON payload")
	}
	for _, ref := range object.Provenance {
		if strings.TrimSpace(string(ref.RootCID)) == "" || strings.TrimSpace(ref.ObjectID) == "" || ref.Version == 0 {
			return fmt.Errorf("invalid provenance reference")
		}
	}
	if err := validateEvidence(object.EvidenceCIDs); err != nil {
		return err
	}
	if verifyDigest {
		digest, err := graphObjectDigest(object)
		if err != nil {
			return err
		}
		if object.ContentDigest == "" || object.ContentDigest != digest {
			return fmt.Errorf("content digest mismatch")
		}
	}
	return nil
}

func graphObjectDigest(object GraphObject) (string, error) {
	canonical := struct {
		RootCID      per.RootCID      `json:"root_cid"`
		ID           string           `json:"id"`
		Kind         GraphObjectKind  `json:"kind"`
		Version      uint64           `json:"version"`
		Payload      json.RawMessage  `json:"payload"`
		Provenance   []GraphObjectRef `json:"provenance,omitempty"`
		EvidenceCIDs []string         `json:"evidence_cids,omitempty"`
	}{object.RootCID, object.ID, object.Kind, object.Version, object.Payload, canonicalRefs(object.Provenance), canonicalStrings(object.EvidenceCIDs)}
	data, err := json.Marshal(canonical)
	if err != nil {
		return "", fmt.Errorf("arkea: encode graph object: %w", err)
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func validateEvidence(values []string) error {
	return validateNormalizedSet(values, "evidence reference")
}

func validateNormalizedSet(values []string, label string) error {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) == "" || value != strings.TrimSpace(value) {
			return fmt.Errorf("empty or non-normalized %s", label)
		}
		if _, exists := seen[value]; exists {
			return fmt.Errorf("duplicate %s %q", label, value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

// validateRelationEndpointKinds enforces only relation contracts whose endpoint
// semantics are explicit in schema v1. Generic relations remain type-flexible.
func validateRelationEndpointKinds(relation GraphRelation, source, target GraphObject) error {
	allows := func(kind GraphObjectKind, accepted ...GraphObjectKind) bool {
		for _, candidate := range accepted {
			if kind == candidate {
				return true
			}
		}
		return false
	}
	switch relation.Kind {
	case GraphUsesRule:
		if source.Kind != GraphObjectDerivation || target.Kind != GraphObjectRule {
			return fmt.Errorf("uses-rule requires derivation -> rule, got %q -> %q", source.Kind, target.Kind)
		}
	case GraphExecutedByEngine:
		if source.Kind != GraphObjectDerivation || target.Kind != GraphObjectEngine {
			return fmt.Errorf("executed-by-engine requires derivation -> intellectual-engine, got %q -> %q", source.Kind, target.Kind)
		}
	case GraphTestsHypothesis:
		if !allows(source.Kind, GraphObjectInquiry, GraphObjectExperiment) || target.Kind != GraphObjectHypothesis {
			return fmt.Errorf("tests-hypothesis requires inquiry/experiment -> hypothesis, got %q -> %q", source.Kind, target.Kind)
		}
	case GraphAnswersInquiry:
		if !allows(source.Kind, GraphObjectObservation, GraphObjectExperiment) || target.Kind != GraphObjectInquiry {
			return fmt.Errorf("answers-inquiry requires observation/experiment -> inquiry, got %q -> %q", source.Kind, target.Kind)
		}
	case GraphAssessedBy:
		if target.Kind != GraphObjectValidation {
			return fmt.Errorf("assessed-by target must be validation-assessment, got %q", target.Kind)
		}
	case GraphReferencesEvidence:
		if target.Kind != GraphObjectEvidence {
			return fmt.Errorf("references-evidence target must be evidence-reference, got %q", target.Kind)
		}
	case GraphBelongsToAbstraction:
		if target.Kind != GraphObjectAbstraction {
			return fmt.Errorf("belongs-to-abstraction target must be abstraction, got %q", target.Kind)
		}
	case GraphObservedIn:
		if source.Kind != GraphObjectObservation || !allows(target.Kind, GraphObjectExperiment, GraphObjectAbstraction) {
			return fmt.Errorf("observed-in requires observation -> experiment/abstraction, got %q -> %q", source.Kind, target.Kind)
		}
	case GraphComposedFrom:
		if source.Kind != GraphObjectCandidate || !allows(target.Kind, GraphObjectAbstraction, GraphObjectCandidate) {
			return fmt.Errorf("composed-from requires abstraction-candidate -> abstraction/candidate, got %q -> %q", source.Kind, target.Kind)
		}
	case GraphGeneratedInResponse:
		if !allows(source.Kind, GraphObjectCandidate, GraphObjectHypothesis) || target.Kind != GraphObjectInquiry {
			return fmt.Errorf("generated-in-response-to requires candidate/hypothesis -> inquiry, got %q -> %q", source.Kind, target.Kind)
		}
	case GraphCommittedBy:
		if target.Kind != GraphObjectDecision {
			return fmt.Errorf("committed-by target must be decision-record, got %q", target.Kind)
		}
	case GraphDecomposesInto:
		if source.Kind != GraphObjectCandidate || target.Kind != GraphObjectCandidate ||
			(source.ID == target.ID && source.Version == target.Version) {
			return fmt.Errorf("decomposes-into requires distinct candidate proposal endpoints")
		}
	case GraphSupersedes:
		if source.ID != target.ID || source.Kind != target.Kind || source.Version <= target.Version {
			return fmt.Errorf("supersedes requires a newer version of the same logical object")
		}
	}
	return nil
}

func validGraphObjectKind(kind GraphObjectKind) bool {
	switch kind {
	case GraphObjectAbstraction, GraphObjectObservation, GraphObjectEvidence,
		GraphObjectHypothesis, GraphObjectRule, GraphObjectDerivation,
		GraphObjectInquiry, GraphObjectExperiment, GraphObjectValidation,
		GraphObjectEngine, GraphObjectCandidate, GraphObjectContribution,
		GraphObjectDecision, GraphObjectInquiryConsumption, GraphObjectComputationalModel:
		return true
	default:
		return false
	}
}

func canonicalStrings(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func canonicalRefs(values []GraphObjectRef) []GraphObjectRef {
	out := append([]GraphObjectRef(nil), values...)
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.RootCID != b.RootCID {
			return a.RootCID < b.RootCID
		}
		if a.ObjectID != b.ObjectID {
			return a.ObjectID < b.ObjectID
		}
		if a.Version != b.Version {
			return a.Version < b.Version
		}
		return !a.External && b.External
	})
	return out
}

// equalGraphRelations compares the complete immutable relation payload.
// Set-like fields are canonicalized so ordering alone does not break retries.
func equalGraphRelations(left, right GraphRelation) bool {
	canonicalize := func(relation GraphRelation) GraphRelation {
		relation.Scope = canonicalStrings(relation.Scope)
		relation.Provenance = canonicalRefs(relation.Provenance)
		relation.EvidenceCIDs = canonicalStrings(relation.EvidenceCIDs)
		return relation
	}
	leftJSON, leftErr := json.Marshal(canonicalize(left))
	rightJSON, rightErr := json.Marshal(canonicalize(right))
	return leftErr == nil && rightErr == nil && string(leftJSON) == string(rightJSON)
}

func graphObjectKey(id string, version uint64) string {
	return fmt.Sprintf("%s\x00%d", id, version)
}

func validGraphRelationKind(kind GraphRelationKind) bool {
	switch kind {
	case GraphSupports, GraphContradicts, GraphObservedIn, GraphDerivedFrom, GraphUsesRule, GraphExecutedByEngine, GraphGeneratedInResponse, GraphTestsHypothesis, GraphAnswersInquiry, GraphComposedFrom, GraphRequiresCapability, GraphConstrainedBy, GraphAssessedBy, GraphSupersedes, GraphCommittedBy, GraphReferencesEvidence, GraphBelongsToAbstraction, GraphDecomposesInto:
		return true
	default:
		return false
	}
}

// CanonicalJSON returns a deterministic representation after semantic validation.
// It sorts set-like collections but does not rewrite payload bytes or infer missing links.
func (g IntellectualGraph) CanonicalJSON() ([]byte, error) {
	if err := g.Validate(); err != nil {
		return nil, err
	}
	canonical := g
	canonical.Objects = append([]GraphObject(nil), g.Objects...)
	sort.Slice(canonical.Objects, func(i, j int) bool {
		if canonical.Objects[i].ID != canonical.Objects[j].ID {
			return canonical.Objects[i].ID < canonical.Objects[j].ID
		}
		return canonical.Objects[i].Version < canonical.Objects[j].Version
	})
	for i := range canonical.Objects {
		canonical.Objects[i].Provenance = canonicalRefs(canonical.Objects[i].Provenance)
		canonical.Objects[i].EvidenceCIDs = canonicalStrings(canonical.Objects[i].EvidenceCIDs)
	}
	canonical.Relations = append([]GraphRelation(nil), g.Relations...)
	sort.Slice(canonical.Relations, func(i, j int) bool {
		if canonical.Relations[i].ID != canonical.Relations[j].ID {
			return canonical.Relations[i].ID < canonical.Relations[j].ID
		}
		return canonical.Relations[i].Version < canonical.Relations[j].Version
	})
	for i := range canonical.Relations {
		canonical.Relations[i].Scope = canonicalStrings(canonical.Relations[i].Scope)
		canonical.Relations[i].Provenance = canonicalRefs(canonical.Relations[i].Provenance)
		canonical.Relations[i].EvidenceCIDs = canonicalStrings(canonical.Relations[i].EvidenceCIDs)
	}
	canonical.Derivations = append([]GraphDerivation(nil), g.Derivations...)
	sort.Slice(canonical.Derivations, func(i, j int) bool {
		if canonical.Derivations[i].ID != canonical.Derivations[j].ID {
			return canonical.Derivations[i].ID < canonical.Derivations[j].ID
		}
		return canonical.Derivations[i].Version < canonical.Derivations[j].Version
	})
	for i := range canonical.Derivations {
		canonical.Derivations[i].Participants = append([]DerivationParticipant(nil), canonical.Derivations[i].Participants...)
		sort.Slice(canonical.Derivations[i].Participants, func(a, b int) bool {
			left, right := canonical.Derivations[i].Participants[a], canonical.Derivations[i].Participants[b]
			if left.Role != right.Role {
				return left.Role < right.Role
			}
			if left.Ref.RootCID != right.Ref.RootCID {
				return left.Ref.RootCID < right.Ref.RootCID
			}
			if left.Ref.ObjectID != right.Ref.ObjectID {
				return left.Ref.ObjectID < right.Ref.ObjectID
			}
			return left.Ref.Version < right.Ref.Version
		})
		canonical.Derivations[i].EvidenceCIDs = canonicalStrings(canonical.Derivations[i].EvidenceCIDs)
	}
	return json.Marshal(canonical)
}
