package arkea

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const acipRegistryStateKey = "arkea.acip.registry.v1"
const acipRegistrySchema = 1
const maxACIPContributions = 4096
const maxACIPEvents = maxACIPContributions * 2

// ACIPEvent is an immutable lifecycle event stored as a content-addressed
// block. Its previous CID and event digest form an independently verifiable
// append-only chain.
type ACIPEvent struct {
	EventID          string       `json:"event_id"`
	EventCID         string       `json:"-"`
	PreviousEventID  string       `json:"previous_event_id,omitempty"`
	PreviousEventCID string       `json:"previous_event_cid,omitempty"`
	Kind             string       `json:"kind"`
	ContributionID   string       `json:"contribution_id"`
	OccurredAt       time.Time    `json:"occurred_at"`
	Contribution     Contribution `json:"contribution"`
}

type acipRegistryState struct {
	SchemaVersion int    `json:"schema_version"`
	HeadCID       string `json:"head_cid,omitempty"`
	EventCount    int    `json:"event_count"`
}

// PERCooperativeProtocol stores ACIP events as immutable IPFSStore blocks.
// The current event-chain head is visible only after a PER transition commits
// its CID. Failed transitions may leave harmless, unreachable blocks.
type PERCooperativeProtocol struct {
	mu         sync.Mutex
	entity     *per.Entity
	store      *per.IPFSStore
	actorID    string
	capability string
}

type acipRegistryOperation struct{ payload string }

func (o acipRegistryOperation) Apply(state *per.MutableState) error {
	state.Set(acipRegistryStateKey, o.payload)
	return nil
}

// NewPERCooperativeProtocol binds ACIP to an authorized PER entity and its
// local content-addressed store. The entity's transition boundary remains the
// sole authority for making an event-chain head visible.
func NewPERCooperativeProtocol(entity *per.Entity, store *per.IPFSStore, actorID, capability string) (*PERCooperativeProtocol, error) {
	if entity == nil || entity.Identity().RootCID == "" || store == nil || actorID == "" || capability == "" {
		return nil, fmt.Errorf("arkea: PER registry requires an entity, IPFS store, actor, and capability")
	}
	return &PERCooperativeProtocol{entity: entity, store: store, actorID: actorID, capability: capability}, nil
}

func (p *PERCooperativeProtocol) readState(ctx context.Context) (acipRegistryState, []ACIPEvent, map[string]Contribution, uint64, error) {
	snapshot := p.entity.Snapshot()
	raw, exists := snapshot.Value(acipRegistryStateKey)
	if !exists {
		return acipRegistryState{SchemaVersion: acipRegistrySchema}, nil, map[string]Contribution{}, snapshot.Version, nil
	}
	var state acipRegistryState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return acipRegistryState{}, nil, nil, 0, fmt.Errorf("arkea: decode persisted ACIP manifest: %w", err)
	}
	if state.SchemaVersion != acipRegistrySchema || state.EventCount < 0 ||
		state.EventCount > maxACIPEvents || (state.EventCount == 0) != (state.HeadCID == "") {
		return acipRegistryState{}, nil, nil, 0, fmt.Errorf("arkea: corrupt or unsupported ACIP manifest")
	}
	reversed := make([]ACIPEvent, 0, state.EventCount)
	seen := make(map[string]struct{}, state.EventCount)
	for current := state.HeadCID; current != ""; {
		if len(reversed) >= state.EventCount {
			return acipRegistryState{}, nil, nil, 0, fmt.Errorf("arkea: ACIP event chain exceeds manifest count")
		}
		if _, ok := seen[current]; ok {
			return acipRegistryState{}, nil, nil, 0, fmt.Errorf("arkea: ACIP event chain contains a cycle")
		}
		seen[current] = struct{}{}
		payload, err := p.store.GetBlock(ctx, current)
		if err != nil {
			return acipRegistryState{}, nil, nil, 0, fmt.Errorf("arkea: read ACIP event block: %w", err)
		}
		var event ACIPEvent
		if err := json.Unmarshal(payload, &event); err != nil {
			return acipRegistryState{}, nil, nil, 0, fmt.Errorf("arkea: decode ACIP event block: %w", err)
		}
		event.EventCID = current
		if event.EventID == "" || event.ContributionID == "" || event.Kind == "" ||
			event.OccurredAt.IsZero() || event.Contribution.ID != event.ContributionID ||
			event.EventID != acipEventID(event.Kind, event.ContributionID, event.OccurredAt, event.Contribution, event.PreviousEventID, event.PreviousEventCID) {
			return acipRegistryState{}, nil, nil, 0, fmt.Errorf("arkea: invalid ACIP event at CID %s", current)
		}
		reversed = append(reversed, event)
		current = event.PreviousEventCID
	}
	if len(reversed) != state.EventCount {
		return acipRegistryState{}, nil, nil, 0, fmt.Errorf("arkea: ACIP manifest event count does not match reachable chain")
	}
	events := make([]ACIPEvent, len(reversed))
	for i := range reversed {
		events[len(reversed)-1-i] = reversed[i]
	}
	projection := make(map[string]Contribution)
	previousCID, previousID := "", ""
	for index, event := range events {
		if event.PreviousEventCID != previousCID || event.PreviousEventID != previousID {
			return acipRegistryState{}, nil, nil, 0, fmt.Errorf("arkea: broken ACIP event linkage at index %d", index)
		}
		projection[event.ContributionID] = cloneContribution(event.Contribution)
		previousCID, previousID = event.EventCID, event.EventID
	}
	if len(projection) > maxACIPContributions || previousCID != state.HeadCID {
		return acipRegistryState{}, nil, nil, 0, fmt.Errorf("arkea: ACIP projection or head is invalid")
	}
	return state, events, projection, snapshot.Version, nil
}

func acipEventID(kind, contributionID string, at time.Time, item Contribution, previousID, previousCID string) string {
	payload, _ := json.Marshal(struct {
		Kind        string       `json:"kind"`
		ID          string       `json:"id"`
		At          time.Time    `json:"at"`
		Item        Contribution `json:"item"`
		PreviousID  string       `json:"previous_event_id,omitempty"`
		PreviousCID string       `json:"previous_event_cid,omitempty"`
	}{kind, contributionID, at.UTC(), item, previousID, previousCID})
	sum := sha256.Sum256(payload)
	return "arkea-acip-event:sha256:" + hex.EncodeToString(sum[:])
}

func (p *PERCooperativeProtocol) commitEvent(ctx context.Context, state acipRegistryState, events []ACIPEvent, version uint64, kind string, item Contribution, at time.Time) error {
	if len(events) >= maxACIPEvents {
		return fmt.Errorf("arkea: persistent ACIP event capacity reached")
	}
	previousID, previousCID := "", ""
	if len(events) > 0 {
		previousID = events[len(events)-1].EventID
		previousCID = events[len(events)-1].EventCID
	}
	event := ACIPEvent{
		Kind: kind, ContributionID: item.ID, OccurredAt: at.UTC(),
		Contribution:    cloneContribution(item),
		PreviousEventID: previousID, PreviousEventCID: previousCID,
	}
	event.EventID = acipEventID(event.Kind, event.ContributionID, event.OccurredAt, event.Contribution, previousID, previousCID)
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	eventCID, err := p.store.PutBlock(ctx, payload)
	if err != nil {
		return fmt.Errorf("arkea: persist immutable ACIP event: %w", err)
	}
	state.HeadCID = eventCID
	state.EventCount++
	manifest, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = p.entity.RequestTransition(ctx, per.TransitionRequest{
		ID: "acip-" + event.EventID, ActorID: p.actorID, Capability: p.capability,
		ExpectedVersion: version, Operation: acipRegistryOperation{payload: string(manifest)},
	})
	if err != nil {
		return fmt.Errorf("arkea: PER rejected ACIP manifest transition (event block remains unreferenced): %w", err)
	}
	return nil
}

// SubmitContribution durably receives a contribution. Repeated submissions
// return the existing record without adding a second event.
func (p *PERCooperativeProtocol) SubmitContribution(input ContributionInput, now time.Time) (Contribution, error) {
	return p.SubmitContributionContext(context.Background(), input, now)
}

func (p *PERCooperativeProtocol) SubmitContributionContext(ctx context.Context, input ContributionInput, now time.Time) (Contribution, error) {
	if p == nil || p.entity == nil || p.store == nil {
		return Contribution{}, fmt.Errorf("arkea: PER registry is unavailable")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	helper, _ := NewCooperativeProtocol(1)
	candidate, err := helper.SubmitContribution(input, now)
	if err != nil {
		return Contribution{}, err
	}
	state, events, projection, version, err := p.readState(ctx)
	if err != nil {
		return Contribution{}, err
	}
	if existing, ok := projection[candidate.ID]; ok {
		return cloneContribution(existing), nil
	}
	if len(projection) >= maxACIPContributions {
		return Contribution{}, fmt.Errorf("arkea: persistent contribution capacity reached")
	}
	if err := p.commitEvent(ctx, state, events, version, "contribution.received", candidate, now); err != nil {
		return Contribution{}, err
	}
	return cloneContribution(candidate), nil
}

// EvaluateContribution persists a trusted assessment as a new PER version.
// External MCP callers cannot supply assessments or parent versions.
func (p *PERCooperativeProtocol) EvaluateContribution(id string, currentParentVersion uint64, assessments []DimensionAssessment, now time.Time) (Contribution, error) {
	return p.EvaluateContributionContext(context.Background(), id, currentParentVersion, assessments, now)
}

func (p *PERCooperativeProtocol) EvaluateContributionContext(ctx context.Context, id string, currentParentVersion uint64, assessments []DimensionAssessment, now time.Time) (Contribution, error) {
	if p == nil || p.entity == nil || p.store == nil {
		return Contribution{}, fmt.Errorf("arkea: PER registry is unavailable")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	state, events, projection, version, err := p.readState(ctx)
	if err != nil {
		return Contribution{}, err
	}
	item, ok := projection[id]
	if !ok {
		return Contribution{}, fmt.Errorf("arkea: contribution not found")
	}
	helper, _ := NewCooperativeProtocol(1)
	input := ContributionInput{
		Origin: item.Origin, ParentRootCID: item.ParentRootCID,
		ParentVersion: item.ParentVersion, Claims: item.Claims,
		EvidenceCIDs: item.EvidenceCIDs, ExpiresAt: item.ExpiresAt,
	}
	recreated, err := helper.SubmitContribution(input, item.ReceivedAt)
	if err != nil || recreated.ID != id {
		return Contribution{}, fmt.Errorf("arkea: persisted contribution failed canonical verification")
	}
	if item.Status != ContributionReceived {
		return cloneContribution(item), fmt.Errorf("arkea: contribution is not awaiting evaluation")
	}
	updated, err := helper.EvaluateContribution(id, currentParentVersion, assessments, now)
	if err != nil {
		return Contribution{}, err
	}
	if err := p.commitEvent(ctx, state, events, version, "contribution.evaluated", updated, now); err != nil {
		return Contribution{}, err
	}
	return cloneContribution(updated), nil
}

func (p *PERCooperativeProtocol) GetContribution(id string) (Contribution, bool) {
	if p == nil || p.entity == nil || p.store == nil {
		return Contribution{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, _, projection, _, err := p.readState(context.Background())
	if err != nil {
		return Contribution{}, false
	}
	item, ok := projection[id]
	return cloneContribution(item), ok
}

func (p *PERCooperativeProtocol) ProposeIntegration(id string) (IntegrationProposal, error) {
	if p == nil || p.entity == nil || p.store == nil {
		return IntegrationProposal{}, fmt.Errorf("arkea: PER registry is unavailable")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, _, projection, _, err := p.readState(context.Background())
	if err != nil {
		return IntegrationProposal{}, err
	}
	item, ok := projection[id]
	if !ok {
		return IntegrationProposal{}, fmt.Errorf("arkea: contribution not found")
	}
	helper, _ := NewCooperativeProtocol(1)
	helper.items[id] = cloneContribution(item)
	return helper.ProposeIntegration(id)
}

// Events returns the validated append-only event chain in chronological order.
func (p *PERCooperativeProtocol) Events() ([]ACIPEvent, error) {
	if p == nil || p.entity == nil || p.store == nil {
		return nil, fmt.Errorf("arkea: PER registry is unavailable")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, events, _, _, err := p.readState(context.Background())
	if err != nil {
		return nil, err
	}
	result := append([]ACIPEvent(nil), events...)
	for i := range result {
		result[i].Contribution = cloneContribution(result[i].Contribution)
	}
	return result, nil
}
