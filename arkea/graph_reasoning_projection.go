package arkea

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// GraphReasoningObservation is the explicit, versioned payload contract used
// when an intellectual graph observation becomes an input to symbolic reasoning.
// Free-form text is deliberately not interpreted as a fact by this projection.
type GraphReasoningObservation struct {
	ObservationID string          `json:"observation_id"`
	Statement     Statement       `json:"statement"`
	Value         per.ZyrionValue `json:"value"`
	SourceID      string          `json:"source_id"`
}

// ReasoningFactsFromGraph projects only the latest committed version of each
// observation object. Every projected fact must carry evidence CIDs already
// represented by graph evidence objects. Missing observations remain missing;
// they are never converted into False.
func ReasoningFactsFromGraph(graph IntellectualGraph) ([]ReasoningFact, error) {
	if err := graph.Validate(); err != nil {
		return nil, fmt.Errorf("arkea: cannot project facts from invalid graph: %w", err)
	}

	evidence := make(map[string]struct{})
	for _, object := range graph.Objects {
		if object.Kind != GraphObjectEvidence {
			continue
		}
		for _, cid := range object.EvidenceCIDs {
			evidence[cid] = struct{}{}
		}
	}

	latest := make(map[string]GraphObject)
	for _, object := range graph.Objects {
		if object.Kind != GraphObjectObservation {
			continue
		}
		prior, ok := latest[object.ID]
		if !ok || object.Version > prior.Version {
			latest[object.ID] = object
		}
	}

	ids := make([]string, 0, len(latest))
	for id := range latest {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	facts := make([]ReasoningFact, 0, len(ids))
	for _, id := range ids {
		object := latest[id]
		var observation GraphReasoningObservation
		if err := json.Unmarshal(object.Payload, &observation); err != nil {
			return nil, fmt.Errorf("arkea: observation %q has an invalid reasoning payload: %w", id, err)
		}
		if strings.TrimSpace(observation.SourceID) == "" || !observation.Value.Valid() {
			return nil, fmt.Errorf("arkea: observation %q lacks a source or valid Zyrion value", id)
		}
		if len(object.EvidenceCIDs) == 0 {
			return nil, fmt.Errorf("arkea: observation %q has no evidence reference", id)
		}
		for _, cid := range object.EvidenceCIDs {
			if _, ok := evidence[cid]; !ok {
				return nil, fmt.Errorf("arkea: observation %q references evidence %q absent from the graph", id, cid)
			}
		}
		fact := ReasoningFact{
			Statement:    observation.Statement,
			Value:        observation.Value,
			EvidenceCIDs: append([]string(nil), object.EvidenceCIDs...),
		}
		if err := validateFact(fact); err != nil {
			return nil, fmt.Errorf("arkea: observation %q: %w", id, err)
		}
		facts = append(facts, fact)
	}
	return facts, nil
}

// GraphReasoningEvidence is the immutable content block that backs an observation.
type GraphReasoningEvidence struct {
	ObservationID string          `json:"observation_id"`
	Statement     Statement       `json:"statement"`
	Value         per.ZyrionValue `json:"value"`
	SourceID      string          `json:"source_id"`
	Description   string          `json:"description,omitempty"`
}

// GraphEvidenceReference binds a graph evidence object to the exact content CID.
type GraphEvidenceReference struct {
	ObservationID string `json:"observation_id"`
	SourceID      string `json:"source_id"`
	ContentCID    string `json:"content_cid"`
}

// ReasoningFactsFromGraphWithEvidence verifies both the graph projection and the
// bytes addressed by every CID before allowing observations to enter reasoning.
// A matching string reference alone is not treated as proof that the block
// contains the statement attributed to it.
func ReasoningFactsFromGraphWithEvidence(ctx context.Context, graph IntellectualGraph, store per.ContentBlockStore) ([]ReasoningFact, error) {
	if ctx == nil || store == nil {
		return nil, fmt.Errorf("arkea: evidence-verified projection requires context and content block store")
	}
	facts, err := ReasoningFactsFromGraph(graph)
	if err != nil {
		return nil, err
	}
	latest := make(map[string]GraphObject)
	for _, object := range graph.Objects {
		if object.Kind != GraphObjectObservation {
			continue
		}
		prior, ok := latest[object.ID]
		if !ok || object.Version > prior.Version {
			latest[object.ID] = object
		}
	}
	evidenceRefs := make(map[string]GraphEvidenceReference)
	for _, object := range graph.Objects {
		if object.Kind != GraphObjectEvidence {
			continue
		}
		var reference GraphEvidenceReference
		if err := json.Unmarshal(object.Payload, &reference); err != nil {
			return nil, fmt.Errorf("arkea: evidence object %q has an invalid reference payload", object.ID)
		}
		if reference.ContentCID == "" || reference.SourceID == "" || reference.ObservationID == "" {
			return nil, fmt.Errorf("arkea: evidence object %q has incomplete content binding", object.ID)
		}
		for _, cid := range object.EvidenceCIDs {
			if cid != reference.ContentCID {
				return nil, fmt.Errorf("arkea: evidence object %q CID does not match its payload", object.ID)
			}
			evidenceRefs[cid] = reference
		}
	}
	for id, object := range latest {
		var observation GraphReasoningObservation
		if err := json.Unmarshal(object.Payload, &observation); err != nil {
			return nil, err
		}
		if observation.ObservationID == "" {
			return nil, fmt.Errorf("arkea: observation %q has no stable observation ID", id)
		}
		for _, cid := range object.EvidenceCIDs {
			reference, ok := evidenceRefs[cid]
			if !ok || reference.ObservationID != observation.ObservationID || reference.SourceID != observation.SourceID || reference.ContentCID != cid {
				return nil, fmt.Errorf("arkea: observation %q is not bound to matching evidence metadata", id)
			}
			content, err := store.GetBlock(ctx, cid)
			if err != nil {
				return nil, fmt.Errorf("arkea: read observation evidence %q: %w", cid, err)
			}
			var evidence GraphReasoningEvidence
			if err := json.Unmarshal(content, &evidence); err != nil {
				return nil, fmt.Errorf("arkea: evidence block %q is not a reasoning observation", cid)
			}
			if evidence.ObservationID != observation.ObservationID || evidence.SourceID != observation.SourceID ||
				evidence.Statement != observation.Statement || evidence.Value != observation.Value {
				return nil, fmt.Errorf("arkea: evidence block %q does not attest the projected observation", cid)
			}
		}
	}
	return facts, nil
}
