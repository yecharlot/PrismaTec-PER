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

// ACIPEvent is an append-only semantic event. PER's committed entity history
// provides the durable, versioned envelope; this event chain makes ACIP's
// contribution lifecycle independently inspectable.
type ACIPEvent struct {
	EventID        string             `json:"event_id"`
	PreviousEvent  string             `json:"previous_event,omitempty"`
	Kind           string             `json:"kind"`
	ContributionID string             `json:"contribution_id"`
	OccurredAt     time.Time          `json:"occurred_at"`
	Contribution   Contribution       `json:"contribution"`
}

type acipRegistryState struct {
	SchemaVersion int                      `json:"schema_version"`
	Contributions map[string]Contribution `json:"contributions"`
	Events        []ACIPEvent              `json:"events"`
}

// PERCooperativeProtocol stores ACIP's authoritative registry inside a PER
// entity. It never writes IPFS blocks or entity state directly: every change
// crosses Entity.RequestTransition and its configured authority/persistence gates.
type PERCooperativeProtocol struct {
	mu         sync.Mutex
	entity     *per.Entity
	actorID    string
	capability string
}

type acipRegistryOperation struct {
	payload string
}

func (o acipRegistryOperation) Apply(state *per.MutableState) error {
	state.Set(acipRegistryStateKey, o.payload)
	return nil
}

// NewPERCooperativeProtocol binds ACIP to an already-authorized PER entity.
// The entity's RootCID is the registry identity; the caller must configure
// its Authenticator, Authority, IPFSStore, and outbox before constructing this.
func NewPERCooperativeProtocol(entity *per.Entity, actorID, capability string) (*PERCooperativeProtocol, error) {
	if entity == nil || entity.Identity().RootCID == "" || actorID == "" || capability == "" {
		return nil, fmt.Errorf("arkea: PER registry requires an entity, actor, and capability")
	}
	return &PERCooperativeProtocol{entity: entity, actorID: actorID, capability: capability}, nil
}

func (p *PERCooperativeProtocol) readState() (acipRegistryState, uint64, error) {
	snapshot := p.entity.Snapshot()
	raw, exists := snapshot.Value(acipRegistryStateKey)
	if !exists {
		return acipRegistryState{SchemaVersion: acipRegistrySchema, Contributions: map[string]Contribution{}}, snapshot.Version, nil
	}
	var state acipRegistryState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return acipRegistryState{}, 0, fmt.Errorf("arkea: decode persisted ACIP registry: %w", err)
	}
	if state.SchemaVersion != acipRegistrySchema || state.Contributions == nil {
		return acipRegistryState{}, 0, fmt.Errorf("arkea: unsupported or corrupt ACIP registry state")
	}
	if err := verifyACIPEventChain(state.Events); err != nil {
		return acipRegistryState{}, 0, err
	}
	for id, item := range state.Contributions {
		if id == "" || item.ID != id {
			return acipRegistryState{}, 0, fmt.Errorf("arkea: corrupt ACIP contribution index")
		}
	}
	return state, snapshot.Version, nil
}

func verifyACIPEventChain(events []ACIPEvent) error {
	previous := ""
	for index, event := range events {
		if event.EventID == "" || event.ContributionID == "" || event.Kind == "" ||
			event.Contribution.ID != event.ContributionID || event.OccurredAt.IsZero() ||
			event.PreviousEvent != previous {
			return fmt.Errorf("arkea: corrupt ACIP event chain at index %d", index)
		}
		expected := acipEventID(event.Kind, event.ContributionID, event.OccurredAt, event.Contribution)
		if expected != event.EventID {
			return fmt.Errorf("arkea: ACIP event digest mismatch at index %d", index)
		}
		previous = event.EventID
	}
	return nil
}

func acipEventID(kind, contributionID string, at time.Time, item Contribution) string {
	payload, _ := json.Marshal(struct {
		Kind string `json:"kind"`
		ID string `json:"id"`
		At time.Time `json:"at"`
		Item Contribution `json:"item"`
	}{kind, contributionID, at.UTC(), item})
	sum := sha256.Sum256(payload)
	return "arkea-acip-event:sha256:" + hex.EncodeToString(sum[:])
}

func appendACIPEvent(state *acipRegistryState, kind string, item Contribution, at time.Time) error {
	if at.IsZero() {
		return fmt.Errorf("arkea: ACIP event time is required")
	}
	previous := ""
	if len(state.Events) > 0 {
		previous = state.Events[len(state.Events)-1].EventID
	}
	item = cloneContribution(item)
	event := ACIPEvent{
		Kind: kind, ContributionID: item.ID, OccurredAt: at.UTC(),
		Contribution: item, PreviousEvent: previous,
	}
	event.EventID = acipEventID(event.Kind, event.ContributionID, event.OccurredAt, event.Contribution)
	state.Events = append(state.Events, event)
	return nil
}

func (p *PERCooperativeProtocol) commitState(ctx context.Context, state acipRegistryState, expected uint64, transitionID string) error {
	payload, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = p.entity.RequestTransition(ctx, per.TransitionRequest{
		ID: transitionID, ActorID: p.actorID, Capability: p.capability,
		ExpectedVersion: expected, Operation: acipRegistryOperation{payload: string(payload)},
	})
	if err != nil {
		return fmt.Errorf("arkea: PER rejected ACIP registry transition: %w", err)
	}
	return nil
}

// SubmitContribution durably receives a contribution. Repeated submissions
// return the existing record without adding a second event.
func (p *PERCooperativeProtocol) SubmitContribution(input ContributionInput, now time.Time) (Contribution, error) {
	return p.SubmitContributionContext(context.Background(), input, now)
}

func (p *PERCooperativeProtocol) SubmitContributionContext(ctx context.Context, input ContributionInput, now time.Time) (Contribution, error) {
	if p == nil || p.entity == nil {
		return Contribution{}, fmt.Errorf("arkea: PER registry is unavailable")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	helper, _ := NewCooperativeProtocol(1)
	candidate, err := helper.SubmitContribution(input, now)
	if err != nil {
		return Contribution{}, err
	}
	state, version, err := p.readState()
	if err != nil {
		return Contribution{}, err
	}
	if existing, ok := state.Contributions[candidate.ID]; ok {
		return cloneContribution(existing), nil
	}
	state.Contributions[candidate.ID] = candidate
	if err := appendACIPEvent(&state, "contribution.received", candidate, now); err != nil {
		return Contribution{}, err
	}
	transitionID := "acip-receive-" + candidate.ID
	if err := p.commitState(ctx, state, version, transitionID); err != nil {
		return Contribution{}, err
	}
	return cloneContribution(candidate), nil
}

// EvaluateContribution persists the trusted assessment as a new PER version.
// The caller must obtain currentParentVersion and assessments from its local,
// trusted assessor; neither is accepted from an external MCP request.
func (p *PERCooperativeProtocol) EvaluateContribution(id string, currentParentVersion uint64, assessments []DimensionAssessment, now time.Time) (Contribution, error) {
	return p.EvaluateContributionContext(context.Background(), id, currentParentVersion, assessments, now)
}

func (p *PERCooperativeProtocol) EvaluateContributionContext(ctx context.Context, id string, currentParentVersion uint64, assessments []DimensionAssessment, now time.Time) (Contribution, error) {
	if p == nil || p.entity == nil {
		return Contribution{}, fmt.Errorf("arkea: PER registry is unavailable")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	state, version, err := p.readState()
	if err != nil {
		return Contribution{}, err
	}
	item, ok := state.Contributions[id]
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
	state.Contributions[id] = updated
	if err := appendACIPEvent(&state, "contribution.evaluated", updated, now); err != nil {
		return Contribution{}, err
	}
	digest := acipEventID("contribution.evaluated", id, now, updated)
	if err := p.commitState(ctx, state, version, "acip-evaluate-"+digest); err != nil {
		return Contribution{}, err
	}
	return cloneContribution(updated), nil
}

func (p *PERCooperativeProtocol) GetContribution(id string) (Contribution, bool) {
	if p == nil || p.entity == nil {
		return Contribution{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	state, _, err := p.readState()
	if err != nil {
		return Contribution{}, false
	}
	item, ok := state.Contributions[id]
	return cloneContribution(item), ok
}

func (p *PERCooperativeProtocol) ProposeIntegration(id string) (IntegrationProposal, error) {
	if p == nil || p.entity == nil {
		return IntegrationProposal{}, fmt.Errorf("arkea: PER registry is unavailable")
	}
	item, ok := p.GetContribution(id)
	if !ok {
		return IntegrationProposal{}, fmt.Errorf("arkea: contribution not found")
	}
	helper, _ := NewCooperativeProtocol(1)
	input := ContributionInput{
		Origin: item.Origin, ParentRootCID: item.ParentRootCID,
		ParentVersion: item.ParentVersion, Claims: item.Claims,
		EvidenceCIDs: item.EvidenceCIDs, ExpiresAt: item.ExpiresAt,
	}
	recreated, err := helper.SubmitContribution(input, item.ReceivedAt)
	if err != nil || recreated.ID != id {
		return IntegrationProposal{}, fmt.Errorf("arkea: persisted contribution failed canonical verification")
	}
	if item.Validation != nil {
		// Reconstruct the accepted projection only through the same validation gate.
		updated, evalErr := helper.EvaluateContribution(id, item.ParentVersion, item.Validation.Assessments, item.Validation.AssessedAt)
		if evalErr != nil || updated.Status != item.Status {
			return IntegrationProposal{}, fmt.Errorf("arkea: persisted validation failed canonical verification")
		}
	}
	return helper.ProposeIntegration(id)
}

// Events returns a defensive copy of the validated append-only ACIP event chain.
func (p *PERCooperativeProtocol) Events() ([]ACIPEvent, error) {
	if p == nil || p.entity == nil {
		return nil, fmt.Errorf("arkea: PER registry is unavailable")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	state, _, err := p.readState()
	if err != nil {
		return nil, err
	}
	events := append([]ACIPEvent(nil), state.Events...)
	for i := range events {
		events[i].Contribution = cloneContribution(events[i].Contribution)
	}
	return events, nil
}
