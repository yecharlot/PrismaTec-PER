package arkea

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const (
	intellectualGraphStateKey      = "arkea.intellectual.graph.v1"
	intellectualGraphSchema        = 1
	maxIntellectualGraphEvents     = 8192
	maxIntellectualGraphEventBytes = 16 << 20
)

// GraphDelta appends immutable object, relation, and derivation versions.
// Existing graph content is never overwritten or silently removed.
type GraphDelta struct {
	Objects     []GraphObject     `json:"objects,omitempty"`
	Relations   []GraphRelation   `json:"relations,omitempty"`
	Derivations []GraphDerivation `json:"derivations,omitempty"`
}

// IntellectualGraphEvent is an immutable append-only graph change.
// EventCID is assigned by the content-addressed store and is not part of its payload.
type IntellectualGraphEvent struct {
	EventID          string      `json:"event_id"`
	EventCID         string      `json:"-"`
	PreviousEventID  string      `json:"previous_event_id,omitempty"`
	PreviousEventCID string      `json:"previous_event_cid,omitempty"`
	RootCID          per.RootCID `json:"root_cid"`
	Sequence         uint64      `json:"sequence"`
	Kind             string      `json:"kind"`
	OccurredAt       time.Time   `json:"occurred_at"`
	Delta            GraphDelta  `json:"delta"`
}

type intellectualGraphManifest struct {
	SchemaVersion int    `json:"schema_version"`
	HeadCID       string `json:"head_cid,omitempty"`
	EventCount    int    `json:"event_count"`
}

// PERIntellectualGraph stores graph changes as immutable CID blocks. Its
// committed head exists only in PER entity state after RequestTransition.
type PERIntellectualGraph struct {
	mu         sync.Mutex
	entity     *per.Entity
	store      *per.IPFSStore
	actorID    string
	capability string
}

type intellectualGraphOperation struct{ payload string }

func (o intellectualGraphOperation) Apply(state *per.MutableState) error {
	state.Set(intellectualGraphStateKey, o.payload)
	return nil
}

func NewPERIntellectualGraph(entity *per.Entity, store *per.IPFSStore, actorID, capability string) (*PERIntellectualGraph, error) {
	if entity == nil || entity.Identity().RootCID == "" || store == nil ||
		strings.TrimSpace(actorID) == "" || strings.TrimSpace(capability) == "" {
		return nil, fmt.Errorf("arkea: intellectual graph requires PER entity, content store, actor, and capability")
	}
	return &PERIntellectualGraph{entity: entity, store: store, actorID: actorID, capability: capability}, nil
}

func canonicalGraphDelta(delta GraphDelta) GraphDelta {
	out := GraphDelta{
		Objects:     append([]GraphObject(nil), delta.Objects...),
		Relations:   append([]GraphRelation(nil), delta.Relations...),
		Derivations: append([]GraphDerivation(nil), delta.Derivations...),
	}
	for i := range out.Objects {
		out.Objects[i].Provenance = canonicalRefs(out.Objects[i].Provenance)
		out.Objects[i].EvidenceCIDs = canonicalStrings(out.Objects[i].EvidenceCIDs)
	}
	sort.Slice(out.Objects, func(i, j int) bool {
		if out.Objects[i].ID != out.Objects[j].ID {
			return out.Objects[i].ID < out.Objects[j].ID
		}
		return out.Objects[i].Version < out.Objects[j].Version
	})
	for i := range out.Relations {
		out.Relations[i].Scope = canonicalStrings(out.Relations[i].Scope)
		out.Relations[i].Provenance = canonicalRefs(out.Relations[i].Provenance)
		out.Relations[i].EvidenceCIDs = canonicalStrings(out.Relations[i].EvidenceCIDs)
	}
	sort.Slice(out.Relations, func(i, j int) bool {
		if out.Relations[i].ID != out.Relations[j].ID {
			return out.Relations[i].ID < out.Relations[j].ID
		}
		return out.Relations[i].Version < out.Relations[j].Version
	})
	for i := range out.Derivations {
		out.Derivations[i].EvidenceCIDs = canonicalStrings(out.Derivations[i].EvidenceCIDs)
		out.Derivations[i].Participants = append([]DerivationParticipant(nil), out.Derivations[i].Participants...)
		sort.Slice(out.Derivations[i].Participants, func(a, b int) bool {
			left, right := out.Derivations[i].Participants[a], out.Derivations[i].Participants[b]
			if left.Role != right.Role {
				return left.Role < right.Role
			}
			if left.Ref.RootCID != right.Ref.RootCID {
				return left.Ref.RootCID < right.Ref.RootCID
			}
			if left.Ref.ObjectID != right.Ref.ObjectID {
				return left.Ref.ObjectID < right.Ref.ObjectID
			}
			if left.Ref.Version != right.Ref.Version {
				return left.Ref.Version < right.Ref.Version
			}
			return !left.Ref.External && right.Ref.External
		})
	}
	sort.Slice(out.Derivations, func(i, j int) bool {
		if out.Derivations[i].ID != out.Derivations[j].ID {
			return out.Derivations[i].ID < out.Derivations[j].ID
		}
		return out.Derivations[i].Version < out.Derivations[j].Version
	})
	return out
}

func intellectualGraphEventID(event IntellectualGraphEvent) (string, error) {
	event.EventID, event.EventCID = "", ""
	event.Delta = canonicalGraphDelta(event.Delta)
	payload, err := json.Marshal(event)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(payload)
	return "arkea-graph:sha256:" + hex.EncodeToString(digest[:]), nil
}

// validateGraphDeltaProgression prevents skipped or rewritten immutable versions.
// New logical objects start at version 1; each later version must be contiguous.
func validateGraphDeltaProgression(graph IntellectualGraph, delta GraphDelta) error {
	objectVersions := make(map[string]uint64, len(graph.Objects))
	for _, object := range graph.Objects {
		if object.Version > objectVersions[object.ID] {
			objectVersions[object.ID] = object.Version
		}
	}
	for _, object := range delta.Objects {
		expected := uint64(1)
		if latest := objectVersions[object.ID]; latest > 0 {
			if latest == ^uint64(0) {
				return fmt.Errorf("arkea: object %q version exhausted", object.ID)
			}
			expected = latest + 1
		}
		if object.Version != expected {
			return fmt.Errorf("arkea: object %q version must be %d, got %d", object.ID, expected, object.Version)
		}
		objectVersions[object.ID] = object.Version
	}

	relationVersions := make(map[string]uint64, len(graph.Relations))
	for _, relation := range graph.Relations {
		if relation.Version > relationVersions[relation.ID] {
			relationVersions[relation.ID] = relation.Version
		}
	}
	for _, relation := range delta.Relations {
		expected := uint64(1)
		if latest := relationVersions[relation.ID]; latest > 0 {
			if latest == ^uint64(0) {
				return fmt.Errorf("arkea: relation %q version exhausted", relation.ID)
			}
			expected = latest + 1
		}
		if relation.Version != expected {
			return fmt.Errorf("arkea: relation %q version must be %d, got %d", relation.ID, expected, relation.Version)
		}
		relationVersions[relation.ID] = relation.Version
	}

	derivationVersions := make(map[string]uint64, len(graph.Derivations))
	for _, derivation := range graph.Derivations {
		if derivation.Version > derivationVersions[derivation.ID] {
			derivationVersions[derivation.ID] = derivation.Version
		}
	}
	for _, derivation := range delta.Derivations {
		expected := uint64(1)
		if latest := derivationVersions[derivation.ID]; latest > 0 {
			if latest == ^uint64(0) {
				return fmt.Errorf("arkea: derivation %q version exhausted", derivation.ID)
			}
			expected = latest + 1
		}
		if derivation.Version != expected {
			return fmt.Errorf("arkea: derivation %q version must be %d, got %d", derivation.ID, expected, derivation.Version)
		}
		derivationVersions[derivation.ID] = derivation.Version
	}
	return nil
}

func appendGraphDelta(graph IntellectualGraph, delta GraphDelta) IntellectualGraph {
	graph.Objects = append(graph.Objects, delta.Objects...)
	graph.Relations = append(graph.Relations, delta.Relations...)
	graph.Derivations = append(graph.Derivations, delta.Derivations...)
	return graph
}

func (m *PERIntellectualGraph) read(ctx context.Context) (intellectualGraphManifest, IntellectualGraph, []IntellectualGraphEvent, uint64, error) {
	snapshot := m.entity.Snapshot()
	graph := IntellectualGraph{SchemaVersion: GraphSchemaVersion, RootCID: m.entity.Identity().RootCID}
	raw, exists := snapshot.Value(intellectualGraphStateKey)
	if !exists {
		return intellectualGraphManifest{SchemaVersion: intellectualGraphSchema}, graph, nil, snapshot.Version, nil
	}
	var manifest intellectualGraphManifest
	if err := json.Unmarshal([]byte(raw), &manifest); err != nil {
		return manifest, graph, nil, 0, fmt.Errorf("arkea: decode graph manifest: %w", err)
	}
	if manifest.SchemaVersion != intellectualGraphSchema || manifest.EventCount < 0 ||
		manifest.EventCount > maxIntellectualGraphEvents || (manifest.EventCount == 0) != (manifest.HeadCID == "") {
		return manifest, graph, nil, 0, fmt.Errorf("arkea: corrupt intellectual graph manifest")
	}

	reversed := make([]IntellectualGraphEvent, 0, manifest.EventCount)
	seen := make(map[string]struct{}, manifest.EventCount)
	for current := manifest.HeadCID; current != ""; {
		if len(reversed) >= manifest.EventCount {
			return manifest, graph, nil, 0, fmt.Errorf("arkea: graph event chain exceeds manifest count")
		}
		if _, exists := seen[current]; exists {
			return manifest, graph, nil, 0, fmt.Errorf("arkea: graph event chain contains a cycle")
		}
		seen[current] = struct{}{}
		payload, err := m.store.GetBlock(ctx, current)
		if err != nil {
			return manifest, graph, nil, 0, fmt.Errorf("arkea: read graph event: %w", err)
		}
		if len(payload) > maxIntellectualGraphEventBytes {
			return manifest, graph, nil, 0, fmt.Errorf("arkea: graph event exceeds size limit")
		}
		actualCID, err := per.ContentCID(payload)
		if err != nil || actualCID != current {
			return manifest, graph, nil, 0, fmt.Errorf("arkea: graph event CID mismatch")
		}
		var event IntellectualGraphEvent
		if err := json.Unmarshal(payload, &event); err != nil {
			return manifest, graph, nil, 0, fmt.Errorf("arkea: decode graph event: %w", err)
		}
		event.EventCID = current
		expectedID, err := intellectualGraphEventID(event)
		if err != nil || event.EventID != expectedID || event.RootCID != graph.RootCID ||
			event.Sequence == 0 || event.Kind != "graph.delta.appended" || event.OccurredAt.IsZero() {
			return manifest, graph, nil, 0, fmt.Errorf("arkea: invalid graph event %s", current)
		}
		reversed = append(reversed, event)
		current = event.PreviousEventCID
	}
	if len(reversed) != manifest.EventCount {
		return manifest, graph, nil, 0, fmt.Errorf("arkea: graph event count mismatch")
	}
	events := make([]IntellectualGraphEvent, len(reversed))
	for i := range reversed {
		events[len(reversed)-1-i] = reversed[i]
	}
	previousCID, previousID := "", ""
	for index := range events {
		event := &events[index]
		if event.Sequence != uint64(index+1) || event.PreviousEventCID != previousCID || event.PreviousEventID != previousID {
			return manifest, graph, nil, 0, fmt.Errorf("arkea: broken graph event linkage at sequence %d", index+1)
		}
		if err := validateGraphDeltaProgression(graph, event.Delta); err != nil {
			return manifest, graph, nil, 0, fmt.Errorf("arkea: invalid graph version progression at sequence %d: %w", index+1, err)
		}
		graph = appendGraphDelta(graph, event.Delta)
		if err := graph.Validate(); err != nil {
			return manifest, graph, nil, 0, fmt.Errorf("arkea: invalid graph projection at sequence %d: %w", index+1, err)
		}
		previousCID, previousID = event.EventCID, event.EventID
	}
	return manifest, graph, events, snapshot.Version, nil
}

// Commit appends a validated graph delta. It writes the immutable block first;
// only the authorized PER transition makes its CID part of committed state.
func (m *PERIntellectualGraph) Commit(ctx context.Context, delta GraphDelta, expectedVersion uint64, occurredAt time.Time) (IntellectualGraphEvent, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil || occurredAt.IsZero() {
		return IntellectualGraphEvent{}, fmt.Errorf("arkea: invalid graph commit request")
	}
	delta = canonicalGraphDelta(delta)
	if len(delta.Objects)+len(delta.Relations)+len(delta.Derivations) == 0 {
		return IntellectualGraphEvent{}, fmt.Errorf("arkea: empty graph delta")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	manifest, graph, events, version, err := m.read(ctx)
	if err != nil {
		return IntellectualGraphEvent{}, err
	}
	if version != expectedVersion {
		return IntellectualGraphEvent{}, per.ErrStaleVersion
	}
	if len(events) >= maxIntellectualGraphEvents {
		return IntellectualGraphEvent{}, fmt.Errorf("arkea: graph event capacity reached")
	}
	if err := validateGraphDeltaProgression(graph, delta); err != nil {
		return IntellectualGraphEvent{}, fmt.Errorf("arkea: graph delta version progression rejected: %w", err)
	}
	graph = appendGraphDelta(graph, delta)
	if err := graph.Validate(); err != nil {
		return IntellectualGraphEvent{}, fmt.Errorf("arkea: graph delta rejected: %w", err)
	}

	event := IntellectualGraphEvent{
		RootCID: m.entity.Identity().RootCID, Sequence: uint64(len(events) + 1),
		Kind: "graph.delta.appended", OccurredAt: occurredAt.UTC(), Delta: delta,
	}
	if len(events) > 0 {
		last := events[len(events)-1]
		event.PreviousEventCID, event.PreviousEventID = last.EventCID, last.EventID
	}
	event.EventID, err = intellectualGraphEventID(event)
	if err != nil {
		return IntellectualGraphEvent{}, err
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return IntellectualGraphEvent{}, err
	}
	if len(payload) > maxIntellectualGraphEventBytes {
		return IntellectualGraphEvent{}, fmt.Errorf("arkea: graph event exceeds size limit")
	}
	cid, err := m.store.PutBlock(ctx, payload)
	if err != nil {
		return IntellectualGraphEvent{}, fmt.Errorf("arkea: persist immutable graph event: %w", err)
	}
	event.EventCID = cid
	manifest.HeadCID, manifest.EventCount = cid, manifest.EventCount+1
	manifestPayload, err := json.Marshal(manifest)
	if err != nil {
		return IntellectualGraphEvent{}, err
	}
	_, err = m.entity.RequestTransition(ctx, per.TransitionRequest{
		ID: "arkea-graph-" + event.EventID, ActorID: m.actorID, Capability: m.capability,
		ExpectedVersion: version, Operation: intellectualGraphOperation{payload: string(manifestPayload)},
	})
	if err != nil {
		return IntellectualGraphEvent{}, fmt.Errorf("arkea: PER rejected graph transition (event block remains unreferenced): %w", err)
	}
	return event, nil
}

// Load reconstructs and validates the complete graph from the committed PER head.
func (m *PERIntellectualGraph) Load(ctx context.Context) (IntellectualGraph, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil {
		return IntellectualGraph{}, fmt.Errorf("arkea: intellectual graph unavailable")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, graph, _, _, err := m.read(ctx)
	return graph, err
}

// Events returns the validated append-only event history in chronological order.
func (m *PERIntellectualGraph) Events(ctx context.Context) ([]IntellectualGraphEvent, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil {
		return nil, fmt.Errorf("arkea: intellectual graph unavailable")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, _, events, _, err := m.read(ctx)
	return events, err
}

// CurrentVersion returns the PER entity version observed while reading the graph.
func (m *PERIntellectualGraph) CurrentVersion() uint64 { return m.entity.Snapshot().Version }
