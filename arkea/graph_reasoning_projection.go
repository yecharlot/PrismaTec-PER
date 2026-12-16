package arkea

import (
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
	Statement Statement        `json:"statement"`
	Value     per.ZyrionValue  `json:"value"`
	SourceID  string           `json:"source_id"`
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
			Statement: observation.Statement,
			Value: observation.Value,
			EvidenceCIDs: append([]string(nil), object.EvidenceCIDs...),
		}
		if err := validateFact(fact); err != nil {
			return nil, fmt.Errorf("arkea: observation %q: %w", id, err)
		}
		facts = append(facts, fact)
	}
	return facts, nil
}
