package arkea

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const (
	intellectualStateKey        = "arkea.intellectual.memory.v1"
	intellectualSchema          = 1
	maxIntellectualEvents       = 8192
	maxIntellectualEventBytes   = 8 << 20
)

// IntellectualRevision is an immutable, replayable change to one abstraction's
// learned composition hypothesis. EventCID is assigned by the content store.
type IntellectualRevision struct {
	EventID             string                  `json:"event_id"`
	EventCID            string                  `json:"-"`
	PreviousEventID     string                  `json:"previous_event_id,omitempty"`
	PreviousEventCID    string                  `json:"previous_event_cid,omitempty"`
	PreviousRevisionCID string                  `json:"previous_revision_cid,omitempty"`
	RootCID             per.RootCID             `json:"root_cid"`
	HypothesisID        string                  `json:"hypothesis_id"`
	Revision            uint64                  `json:"revision"`
	Kind                string                  `json:"kind"`
	OccurredAt          time.Time               `json:"occurred_at"`
	Hypothesis          CompositionHypothesis   `json:"hypothesis"`
	Reassessment        *HypothesisReassessment `json:"reassessment,omitempty"`
}

type intellectualMemoryState struct {
	SchemaVersion int    `json:"schema_version"`
	HeadCID       string `json:"head_cid,omitempty"`
	EventCount    int    `json:"event_count"`
}

// PERIntellectualMemory persists the intellectual history of one abstraction.
// Its head becomes visible only through an authorized PER transition.
type PERIntellectualMemory struct {
	mu         sync.Mutex
	entity     *per.Entity
	store      *per.IPFSStore
	actorID    string
	capability string
}

type intellectualMemoryOperation struct{ payload string }

func (o intellectualMemoryOperation) Apply(state *per.MutableState) error {
	state.Set(intellectualStateKey, o.payload)
	return nil
}

func NewPERIntellectualMemory(entity *per.Entity, store *per.IPFSStore, actorID, capability string) (*PERIntellectualMemory, error) {
	if entity == nil || entity.Identity().RootCID == "" || store == nil || actorID == "" || capability == "" {
		return nil, fmt.Errorf("arkea: intellectual memory requires a PER entity, content store, actor, and capability")
	}
	return &PERIntellectualMemory{entity: entity, store: store, actorID: actorID, capability: capability}, nil
}

func intellectualEventID(event IntellectualRevision) (string, error) {
	event.EventID = ""
	event.EventCID = ""
	payload, err := json.Marshal(event)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(payload)
	return "arkea-intellectual:sha256:" + hex.EncodeToString(digest[:]), nil
}

func cloneIntellectualRevision(event IntellectualRevision) (IntellectualRevision, error) {
	payload, err := json.Marshal(event)
	if err != nil {
		return IntellectualRevision{}, err
	}
	var cloned IntellectualRevision
	if err := json.Unmarshal(payload, &cloned); err != nil {
		return IntellectualRevision{}, err
	}
	cloned.EventCID = event.EventCID
	return cloned, nil
}

func sameJSON(left, right any) (bool, error) {
	a, err := json.Marshal(left)
	if err != nil {
		return false, err
	}
	b, err := json.Marshal(right)
	if err != nil {
		return false, err
	}
	return bytes.Equal(a, b), nil
}

func (m *PERIntellectualMemory) read(ctx context.Context) (intellectualMemoryState, []IntellectualRevision, map[string][]IntellectualRevision, uint64, error) {
	snapshot := m.entity.Snapshot()
	raw, exists := snapshot.Value(intellectualStateKey)
	if !exists {
		return intellectualMemoryState{SchemaVersion: intellectualSchema}, nil, map[string][]IntellectualRevision{}, snapshot.Version, nil
	}
	var state intellectualMemoryState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return state, nil, nil, 0, fmt.Errorf("arkea: decode intellectual manifest: %w", err)
	}
	if state.SchemaVersion != intellectualSchema || state.EventCount < 0 || state.EventCount > maxIntellectualEvents ||
		(state.EventCount == 0) != (state.HeadCID == "") {
		return state, nil, nil, 0, fmt.Errorf("arkea: corrupt intellectual manifest")
	}
	reversed := make([]IntellectualRevision, 0, state.EventCount)
	seen := make(map[string]struct{}, state.EventCount)
	for current := state.HeadCID; current != ""; {
		if len(reversed) >= state.EventCount {
			return state, nil, nil, 0, fmt.Errorf("arkea: intellectual chain exceeds manifest count")
		}
		if _, ok := seen[current]; ok {
			return state, nil, nil, 0, fmt.Errorf("arkea: intellectual chain contains a cycle")
		}
		seen[current] = struct{}{}
		payload, err := m.store.GetBlock(ctx, current)
		if err != nil {
			return state, nil, nil, 0, fmt.Errorf("arkea: read intellectual revision block: %w", err)
		}
		if len(payload) > maxIntellectualEventBytes {
			return state, nil, nil, 0, fmt.Errorf("arkea: intellectual revision exceeds size limit")
		}
		actualCID, err := per.ContentCID(payload)
		if err != nil || actualCID != current {
			return state, nil, nil, 0, fmt.Errorf("arkea: intellectual revision CID mismatch")
		}
		var event IntellectualRevision
		if err := json.Unmarshal(payload, &event); err != nil {
			return state, nil, nil, 0, fmt.Errorf("arkea: decode intellectual revision: %w", err)
		}
		event.EventCID = current
		expectedID, err := intellectualEventID(event)
		if err != nil || event.EventID != expectedID || event.RootCID != m.entity.Identity().RootCID ||
			event.HypothesisID == "" || event.Hypothesis.Candidate.ID != event.HypothesisID ||
			event.Revision == 0 || event.OccurredAt.IsZero() {
			return state, nil, nil, 0, fmt.Errorf("arkea: invalid intellectual revision at %s", current)
		}
		if err := validateCompositionHypothesis(event.Hypothesis); err != nil {
			return state, nil, nil, 0, fmt.Errorf("arkea: invalid persisted hypothesis: %w", err)
		}
		reversed = append(reversed, event)
		current = event.PreviousEventCID
	}
	if len(reversed) != state.EventCount {
		return state, nil, nil, 0, fmt.Errorf("arkea: intellectual event count mismatch")
	}
	events := make([]IntellectualRevision, len(reversed))
	for i := range reversed {
		events[len(reversed)-1-i] = reversed[i]
	}
	byHypothesis := make(map[string][]IntellectualRevision)
	previousGlobalCID, previousGlobalID := "", ""
	for index := range events {
		event := &events[index]
		if event.PreviousEventCID != previousGlobalCID || event.PreviousEventID != previousGlobalID {
			return state, nil, nil, 0, fmt.Errorf("arkea: broken intellectual event linkage at %d", index)
		}
		history := byHypothesis[event.HypothesisID]
		switch event.Kind {
		case "hypothesis.created":
			if len(history) != 0 || event.Revision != 1 || event.PreviousRevisionCID != "" || event.Reassessment != nil {
				return state, nil, nil, 0, fmt.Errorf("arkea: invalid hypothesis creation event")
			}
		case "hypothesis.revised":
			if len(history) == 0 {
				return state, nil, nil, 0, fmt.Errorf("arkea: revision has no registered hypothesis")
			}
			previous := history[len(history)-1]
			if event.Revision != previous.Revision+1 || event.PreviousRevisionCID != previous.EventCID || event.Reassessment == nil {
				return state, nil, nil, 0, fmt.Errorf("arkea: broken hypothesis revision chain")
			}
			recomputed, err := ReassessCompositionHypothesis(previous.Hypothesis, event.Reassessment.Observations)
			if err != nil {
				return state, nil, nil, 0, fmt.Errorf("arkea: replay hypothesis revision: %w", err)
			}
			equal, err := sameJSON(recomputed, *event.Reassessment)
			if err != nil || !equal {
				return state, nil, nil, 0, fmt.Errorf("arkea: persisted reassessment does not replay deterministically")
			}
			equal, err = sameJSON(recomputed.Hypothesis, event.Hypothesis)
			if err != nil || !equal {
				return state, nil, nil, 0, fmt.Errorf("arkea: persisted hypothesis differs from its reassessment")
			}
		default:
			return state, nil, nil, 0, fmt.Errorf("arkea: unknown intellectual event kind %q", event.Kind)
		}
		byHypothesis[event.HypothesisID] = append(history, *event)
		previousGlobalCID, previousGlobalID = event.EventCID, event.EventID
	}
	return state, events, byHypothesis, snapshot.Version, nil
}

func (m *PERIntellectualMemory) append(ctx context.Context, state intellectualMemoryState, events []IntellectualRevision, version uint64, event IntellectualRevision) (IntellectualRevision, error) {
	if len(events) >= maxIntellectualEvents {
		return IntellectualRevision{}, fmt.Errorf("arkea: intellectual memory capacity reached")
	}
	if len(events) > 0 {
		last := events[len(events)-1]
		event.PreviousEventCID, event.PreviousEventID = last.EventCID, last.EventID
	}
	id, err := intellectualEventID(event)
	if err != nil {
		return IntellectualRevision{}, err
	}
	event.EventID = id
	payload, err := json.Marshal(event)
	if err != nil {
		return IntellectualRevision{}, err
	}
	if len(payload) > maxIntellectualEventBytes {
		return IntellectualRevision{}, fmt.Errorf("arkea: intellectual revision exceeds size limit")
	}
	cid, err := m.store.PutBlock(ctx, payload)
	if err != nil {
		return IntellectualRevision{}, fmt.Errorf("arkea: persist immutable intellectual revision: %w", err)
	}
	event.EventCID = cid
	state.HeadCID = cid
	state.EventCount++
	manifest, err := json.Marshal(state)
	if err != nil {
		return IntellectualRevision{}, err
	}
	_, err = m.entity.RequestTransition(ctx, per.TransitionRequest{
		ID: "arkea-intellectual-" + event.EventID, ActorID: m.actorID, Capability: m.capability,
		ExpectedVersion: version, Operation: intellectualMemoryOperation{payload: string(manifest)},
	})
	if err != nil {
		return IntellectualRevision{}, fmt.Errorf("arkea: PER rejected intellectual-state transition (revision block remains unreferenced): %w", err)
	}
	return cloneIntellectualRevision(event)
}

// RegisterHypothesis establishes the first committed version of a discovered hypothesis.
func (m *PERIntellectualMemory) RegisterHypothesis(ctx context.Context, hypothesis CompositionHypothesis, expectedVersion uint64, now time.Time) (IntellectualRevision, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil {
		return IntellectualRevision{}, fmt.Errorf("arkea: intellectual memory unavailable")
	}
	if err := validateCompositionHypothesis(hypothesis); err != nil {
		return IntellectualRevision{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state, events, byHypothesis, version, err := m.read(ctx)
	if err != nil {
		return IntellectualRevision{}, err
	}
	if version != expectedVersion {
		return IntellectualRevision{}, per.ErrStaleVersion
	}
	if len(byHypothesis[hypothesis.Candidate.ID]) != 0 {
		return IntellectualRevision{}, fmt.Errorf("arkea: hypothesis is already registered")
	}
	if now.IsZero() {
		return IntellectualRevision{}, fmt.Errorf("arkea: intellectual revision timestamp is required")
	}
	return m.append(ctx, state, events, version, IntellectualRevision{
		RootCID: m.entity.Identity().RootCID, HypothesisID: hypothesis.Candidate.ID,
		Revision: 1, Kind: "hypothesis.created", OccurredAt: now.UTC(), Hypothesis: hypothesis,
	})
}

// CommitReassessment accepts only a deterministic reassessment of the latest committed hypothesis.
func (m *PERIntellectualMemory) CommitReassessment(ctx context.Context, previous CompositionHypothesis, reassessment HypothesisReassessment, expectedVersion uint64, now time.Time) (IntellectualRevision, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil {
		return IntellectualRevision{}, fmt.Errorf("arkea: intellectual memory unavailable")
	}
	if err := validateCompositionHypothesis(previous); err != nil {
		return IntellectualRevision{}, err
	}
	if err := validateCompositionHypothesis(reassessment.Hypothesis); err != nil {
		return IntellectualRevision{}, err
	}
	if now.IsZero() {
		return IntellectualRevision{}, fmt.Errorf("arkea: intellectual revision timestamp is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state, events, byHypothesis, version, err := m.read(ctx)
	if err != nil {
		return IntellectualRevision{}, err
	}
	if version != expectedVersion {
		return IntellectualRevision{}, per.ErrStaleVersion
	}
	history := byHypothesis[previous.Candidate.ID]
	if len(history) == 0 {
		return IntellectualRevision{}, fmt.Errorf("arkea: hypothesis is not registered")
	}
	latest := history[len(history)-1]
	equal, err := sameJSON(previous, latest.Hypothesis)
	if err != nil || !equal {
		return IntellectualRevision{}, fmt.Errorf("arkea: supplied hypothesis is not the latest committed revision")
	}
	if reassessment.PreviousStatus != previous.Status || reassessment.PreviousValue != previous.Value ||
		reassessment.Hypothesis.Candidate.ID != previous.Candidate.ID || !reassessment.Changed ||
		reassessment.ObservationsConsidered != len(reassessment.Observations) {
		return IntellectualRevision{}, fmt.Errorf("arkea: reassessment does not describe a valid changed revision")
	}
	recomputed, err := ReassessCompositionHypothesis(previous, reassessment.Observations)
	if err != nil {
		return IntellectualRevision{}, err
	}
	equal, err = sameJSON(recomputed, reassessment)
	if err != nil || !equal {
		return IntellectualRevision{}, fmt.Errorf("arkea: reassessment failed deterministic verification")
	}
	return m.append(ctx, state, events, version, IntellectualRevision{
		PreviousRevisionCID: latest.EventCID, RootCID: m.entity.Identity().RootCID,
		HypothesisID: previous.Candidate.ID, Revision: latest.Revision + 1,
		Kind: "hypothesis.revised", OccurredAt: now.UTC(), Hypothesis: reassessment.Hypothesis,
		Reassessment: &reassessment,
	})
}

// History returns the validated committed revisions for one hypothesis in order.
func (m *PERIntellectualMemory) History(ctx context.Context, hypothesisID string) ([]IntellectualRevision, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil || hypothesisID == "" {
		return nil, fmt.Errorf("arkea: invalid intellectual history request")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, _, byHypothesis, _, err := m.read(ctx)
	if err != nil {
		return nil, err
	}
	history := byHypothesis[hypothesisID]
	result := make([]IntellectualRevision, len(history))
	for i := range history {
		result[i], err = cloneIntellectualRevision(history[i])
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

// Latest returns the most recent committed hypothesis and its revision metadata.
func (m *PERIntellectualMemory) Latest(ctx context.Context, hypothesisID string) (IntellectualRevision, bool, error) {
	history, err := m.History(ctx, hypothesisID)
	if err != nil || len(history) == 0 {
		return IntellectualRevision{}, false, err
	}
	return history[len(history)-1], true, nil
}

// Events returns the complete validated event chain in chronological order.
func (m *PERIntellectualMemory) Events(ctx context.Context) ([]IntellectualRevision, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil {
		return nil, fmt.Errorf("arkea: intellectual memory unavailable")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, events, _, _, err := m.read(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]IntellectualRevision, len(events))
	for i := range events {
		result[i], err = cloneIntellectualRevision(events[i])
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}
