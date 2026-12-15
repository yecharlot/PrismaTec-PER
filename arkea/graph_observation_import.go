package arkea

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type committedObservationPayload struct {
	Statement      Statement       `json:"statement"`
	Value          per.ZyrionValue `json:"value"`
	HypothesisID   string          `json:"hypothesis_id"`
	Revision       uint64          `json:"hypothesis_revision"`
	SourceEventID  string          `json:"source_event_id"`
	SourceEventCID string          `json:"source_event_cid"`
	Observation    int             `json:"observation_index"`
}

// ImportCommittedObservations projects only observations embedded in committed
// intellectual-memory reassessment events. Each observation remains a separate
// immutable graph object linked to its source event; transient facts and inquiry
// plans are deliberately excluded.
func (m *PERIntellectualGraph) ImportCommittedObservations(
	ctx context.Context,
	memory *PERIntellectualMemory,
	expectedVersion uint64,
	now time.Time,
) (GraphImportResult, error) {
	if m == nil || m.entity == nil || m.store == nil || memory == nil ||
		memory.entity == nil || ctx == nil || now.IsZero() {
		return GraphImportResult{}, fmt.Errorf("arkea: invalid committed-observation graph import")
	}
	if memory.entity.Identity().RootCID != m.entity.Identity().RootCID {
		return GraphImportResult{}, fmt.Errorf("arkea: intellectual memory and graph must share the owning RootCID")
	}

	events, err := memory.Events(ctx)
	if err != nil {
		return GraphImportResult{}, err
	}
	graph, err := m.Load(ctx)
	if err != nil {
		return GraphImportResult{}, err
	}

	existing := make(map[string]struct{}, len(graph.Objects))
	for _, object := range graph.Objects {
		existing[object.ID] = struct{}{}
	}
	delta := GraphDelta{}
	for _, sourceEvent := range events {
		if sourceEvent.Reassessment == nil {
			continue
		}
		if sourceEvent.EventCID == "" || sourceEvent.RootCID != graph.RootCID {
			return GraphImportResult{}, fmt.Errorf("arkea: committed observation source has mismatched owner or missing CID")
		}

		evidence, err := graphSourceEventObject(
			graph.RootCID, sourceEvent.RootCID, "intellectual-memory",
			sourceEvent.EventID, sourceEvent.EventCID, sourceEvent.Kind, sourceEvent.OccurredAt,
		)
		if err != nil {
			return GraphImportResult{}, err
		}
		if _, ok := existing[evidence.ID]; !ok {
			delta.Objects = append(delta.Objects, evidence)
			existing[evidence.ID] = struct{}{}
		}
		evidenceRef := GraphObjectRef{
			RootCID: graph.RootCID, ObjectID: evidence.ID, Version: evidence.Version,
		}

		for index, observation := range sourceEvent.Reassessment.Observations {
			id := fmt.Sprintf("memory-observation:%s:%06d", sourceEvent.EventID, index)
			if _, ok := existing[id]; ok {
				continue
			}
			payload, err := json.Marshal(committedObservationPayload{
				Statement: observation.Statement, Value: observation.Value,
				HypothesisID: sourceEvent.HypothesisID, Revision: sourceEvent.Revision,
				SourceEventID: sourceEvent.EventID, SourceEventCID: sourceEvent.EventCID,
				Observation: index,
			})
			if err != nil {
				return GraphImportResult{}, err
			}
			object, err := NewGraphObject(
				graph.RootCID, id, GraphObjectObservation, 1, payload,
				[]GraphObjectRef{evidenceRef}, observation.EvidenceCIDs,
			)
			if err != nil {
				return GraphImportResult{}, fmt.Errorf("arkea: committed observation %d: %w", index, err)
			}
			delta.Objects = append(delta.Objects, object)
			existing[id] = struct{}{}
		}
	}
	if len(delta.Objects) == 0 {
		return GraphImportResult{}, nil
	}
	event, err := m.Commit(ctx, delta, expectedVersion, now)
	if err != nil {
		return GraphImportResult{}, err
	}
	return GraphImportResult{Event: &event, ImportedObjects: len(delta.Objects)}, nil
}
