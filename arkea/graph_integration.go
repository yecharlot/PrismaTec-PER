package arkea

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// GraphImportResult reports an append-only import. A zero Event means that all
// source events were already represented in the graph.
type GraphImportResult struct {
	Event           *IntellectualGraphEvent
	ImportedObjects int
}

type graphSourceEventPayload struct {
	Source        string      `json:"source"`
	EventID       string      `json:"event_id"`
	EventCID      string      `json:"event_cid"`
	SourceKind    string      `json:"source_kind"`
	OccurredAt    time.Time   `json:"occurred_at"`
	SourceRootCID per.RootCID `json:"source_root_cid"`
}

func graphSourceEventObject(root, sourceRoot per.RootCID, source, eventID, eventCID, sourceKind string, occurredAt time.Time) (GraphObject, error) {
	payload, err := json.Marshal(graphSourceEventPayload{
		Source: source, EventID: eventID, EventCID: eventCID,
		SourceKind: sourceKind, OccurredAt: occurredAt.UTC(), SourceRootCID: sourceRoot,
	})
	if err != nil {
		return GraphObject{}, err
	}
	return NewGraphObject(root, "source-event:"+source+":"+eventID, GraphObjectEvidence, 1, payload, nil, []string{eventCID})
}

// ImportIntellectualMemory projects committed hypothesis revisions into the
// graph as references. It never rewrites or takes authority over memory events.
func (m *PERIntellectualGraph) ImportIntellectualMemory(ctx context.Context, memory *PERIntellectualMemory, expectedVersion uint64, now time.Time) (GraphImportResult, error) {
	if m == nil || m.entity == nil || m.store == nil || memory == nil || memory.entity == nil || ctx == nil || now.IsZero() {
		return GraphImportResult{}, fmt.Errorf("arkea: invalid intellectual-memory graph import")
	}
	if memory.entity == nil || memory.entity.Identity().RootCID != m.entity.Identity().RootCID {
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
	latest := make(map[string]GraphObjectRef)
	for _, object := range graph.Objects {
		existing[object.ID] = struct{}{}
		if object.Kind == GraphObjectHypothesis {
			ref := GraphObjectRef{RootCID: object.RootCID, ObjectID: object.ID, Version: object.Version}
			if previous, ok := latest[object.ID]; !ok || previous.Version < ref.Version {
				latest[object.ID] = ref
			}
		}
	}
	delta := GraphDelta{}
	for _, sourceEvent := range events {
		if sourceEvent.RootCID != m.entity.Identity().RootCID || sourceEvent.EventCID == "" {
			return GraphImportResult{}, fmt.Errorf("arkea: intellectual-memory event has mismatched owner or missing CID")
		}
		evidence, err := graphSourceEventObject(graph.RootCID, sourceEvent.RootCID, "intellectual-memory", sourceEvent.EventID, sourceEvent.EventCID, sourceEvent.Kind, sourceEvent.OccurredAt)
		if err != nil {
			return GraphImportResult{}, err
		}
		// Use the canonical projected ID for both persisted and in-flight
		// deduplication; the source namespace must match graphSourceEventObject.
		if _, ok := existing[evidence.ID]; ok {
			continue
		}
		delta.Objects = append(delta.Objects, evidence)
		existing[evidence.ID] = struct{}{}
		evidenceRef := GraphObjectRef{RootCID: graph.RootCID, ObjectID: evidence.ID, Version: evidence.Version}
		hypothesisID := "memory-hypothesis:" + sourceEvent.HypothesisID
		payload, err := json.Marshal(struct {
			Hypothesis  CompositionHypothesis `json:"hypothesis"`
			SourceEvent string                `json:"source_event_id"`
			SourceCID   string                `json:"source_event_cid"`
			Revision    uint64                `json:"source_revision"`
			Kind        string                `json:"source_kind"`
		}{sourceEvent.Hypothesis, sourceEvent.EventID, sourceEvent.EventCID, sourceEvent.Revision, sourceEvent.Kind})
		if err != nil {
			return GraphImportResult{}, err
		}
		provenance := []GraphObjectRef{evidenceRef}
		graphVersion := uint64(1)
		if previous, ok := latest[hypothesisID]; ok {
			provenance = append(provenance, previous)
			if previous.Version == ^uint64(0) {
				return GraphImportResult{}, fmt.Errorf("arkea: graph hypothesis version exhausted")
			}
			graphVersion = previous.Version + 1
		}
		// Graph versions are local projection versions. The source revision is
		// retained in the payload and must not be used as the graph's sequence.
		object, err := NewGraphObject(graph.RootCID, hypothesisID, GraphObjectHypothesis, graphVersion, payload, provenance, []string{sourceEvent.EventCID})
		if err != nil {
			return GraphImportResult{}, err
		}
		delta.Objects = append(delta.Objects, object)
		existing[sourceID] = struct{}{}
		latest[hypothesisID] = GraphObjectRef{RootCID: graph.RootCID, ObjectID: hypothesisID, Version: graphVersion}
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

// ImportACIP projects committed contribution lifecycle events into the graph.
// Claims remain claims; the source event CID is provenance, not proof of truth.
func (m *PERIntellectualGraph) ImportACIP(ctx context.Context, protocol *PERCooperativeProtocol, expectedVersion uint64, now time.Time) (GraphImportResult, error) {
	if m == nil || m.entity == nil || m.store == nil || protocol == nil || ctx == nil || now.IsZero() {
		return GraphImportResult{}, fmt.Errorf("arkea: invalid ACIP graph import")
	}
	if protocol.entity == nil {
		return GraphImportResult{}, fmt.Errorf("arkea: ACIP registry is unavailable")
	}
	events, err := protocol.Events()
	if err != nil {
		return GraphImportResult{}, err
	}
	graph, err := m.Load(ctx)
	if err != nil {
		return GraphImportResult{}, err
	}
	existing := make(map[string]struct{}, len(graph.Objects))
	versions := make(map[string]uint64)
	for _, object := range graph.Objects {
		existing[object.ID] = struct{}{}
		if object.Kind == GraphObjectContribution && object.Version > versions[object.ID] {
			versions[object.ID] = object.Version
		}
	}
	delta := GraphDelta{}
	for _, sourceEvent := range events {
		sourceID := "source-event:acip:" + sourceEvent.EventID
		if _, ok := existing[sourceID]; ok {
			continue
		}
		if sourceEvent.Contribution.ParentRootCID != graph.RootCID || sourceEvent.EventCID == "" {
			return GraphImportResult{}, fmt.Errorf("arkea: ACIP event has mismatched parent or missing CID")
		}
		evidence, err := graphSourceEventObject(graph.RootCID, protocol.entity.Identity().RootCID, "acip", sourceEvent.EventID, sourceEvent.EventCID, sourceEvent.Kind, sourceEvent.OccurredAt)
		if err != nil {
			return GraphImportResult{}, err
		}
		delta.Objects = append(delta.Objects, evidence)
		evidenceRef := GraphObjectRef{RootCID: graph.RootCID, ObjectID: evidence.ID, Version: evidence.Version}
		contributionID := "acip-contribution:" + sourceEvent.ContributionID
		payload, err := json.Marshal(struct {
			Contribution Contribution `json:"contribution"`
			SourceEvent  string       `json:"source_event_id"`
			SourceCID    string       `json:"source_event_cid"`
			SourceKind   string       `json:"source_kind"`
		}{sourceEvent.Contribution, sourceEvent.EventID, sourceEvent.EventCID, sourceEvent.Kind})
		if err != nil {
			return GraphImportResult{}, err
		}
		version := versions[contributionID] + 1
		object, err := NewGraphObject(graph.RootCID, contributionID, GraphObjectContribution, version, payload, []GraphObjectRef{evidenceRef}, []string{sourceEvent.EventCID})
		if err != nil {
			return GraphImportResult{}, err
		}
		delta.Objects = append(delta.Objects, object)
		existing[sourceID] = struct{}{}
		versions[contributionID] = version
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
