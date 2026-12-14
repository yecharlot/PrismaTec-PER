package arkea

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type acipTestAuthenticator struct{}

func (acipTestAuthenticator) Authenticate(context.Context, string) error { return nil }

func acipPERConfig(store *per.IPFSStore) per.Config {
	return per.Config{
		Identity:      per.Identity{RootCID: "root:arkea-acip-registry", NodeID: "node:test", PeerID: "peer:test"},
		Authority:     per.NewAuthority("arkea-owner", nil),
		Authenticator: acipTestAuthenticator{},
		Persister:     store,
		Outbox:        store,
		Initial:       map[string]string{},
	}
}

func TestPERCooperativeProtocolSurvivesRestartAndPreservesEventChain(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "acip-per-store")
	store, err := per.OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	config := acipPERConfig(store)
	entity, err := per.NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	protocol, err := NewPERCooperativeProtocol(entity, store, "arkea-owner", "acip:append")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	input := ContributionInput{
		Origin:        ExternalOrigin{Provider: "declared-provider", Model: "external-model", Session: "session-7"},
		ParentRootCID: "root:knowledge", ParentVersion: 4,
		Claims: []ReasoningFact{{Statement: Statement{"entity", "has-property", "value"}, Value: per.ZyrionTrue}},
	}
	received, err := protocol.SubmitContributionContext(ctx, input, now)
	if err != nil {
		t.Fatal(err)
	}
	if received.Status != ContributionReceived || entity.Snapshot().Version != 1 {
		t.Fatalf("receipt status/version = %s/%d", received.Status, entity.Snapshot().Version)
	}
	duplicate, err := protocol.SubmitContributionContext(ctx, input, now.Add(time.Minute))
	if err != nil || duplicate.ID != received.ID {
		t.Fatalf("duplicate submit = %q, %v; want original %q", duplicate.ID, err, received.ID)
	}
	if entity.Snapshot().Version != 1 {
		t.Fatal("idempotent duplicate created another PER transition")
	}

	evaluated, err := protocol.EvaluateContributionContext(ctx, received.ID, 4, contributionAssessments(), now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if evaluated.Status != ContributionAccepted || entity.Snapshot().Version != 2 {
		t.Fatalf("evaluation status/version = %s/%d", evaluated.Status, entity.Snapshot().Version)
	}
	if _, err := protocol.ProposeIntegration(received.ID); err != nil {
		t.Fatalf("accepted contribution did not produce a review proposal: %v", err)
	}
	events, err := protocol.Events()
	if err != nil || len(events) != 2 {
		t.Fatalf("events=%d err=%v, want two committed lifecycle events", len(events), err)
	}
	if events[0].Kind != "contribution.received" || events[1].Kind != "contribution.evaluated" ||
		events[0].EventCID == "" || events[1].EventCID == "" ||
		events[1].PreviousEventID != events[0].EventID || events[1].PreviousEventCID != events[0].EventCID {
		t.Fatalf("event chain is not append-only and linked: %+v", events)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := per.OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	recovered, err := per.RecoverEntity(ctx, acipPERConfig(reopened))
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := NewPERCooperativeProtocol(recovered, reopened, "arkea-owner", "acip:append")
	if err != nil {
		t.Fatal(err)
	}
	restored, ok := restarted.GetContribution(received.ID)
	if !ok || restored.Status != ContributionAccepted {
		t.Fatalf("recovered contribution = %+v, exists=%t", restored, ok)
	}
	recoveredEvents, err := restarted.Events()
	if err != nil || len(recoveredEvents) != 2 {
		t.Fatalf("recovered events=%d err=%v", len(recoveredEvents), err)
	}
	if recovered.Snapshot().Version != 2 || len(recovered.History()) != 2 {
		t.Fatalf("PER history version/count = %d/%d, want 2/2", recovered.Snapshot().Version, len(recovered.History()))
	}
	if _, err := restarted.ProposeIntegration(received.ID); err != nil {
		t.Fatalf("recovered accepted contribution lost its proposal capability: %v", err)
	}

	// Replaying the original contribution after restart must not append a third event.
	if _, err := restarted.SubmitContributionContext(ctx, input, now.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if recovered.Snapshot().Version != 2 {
		t.Fatal("duplicate replay after restart advanced the PER entity")
	}
}

func TestPERCooperativeProtocolRequiresAuthorizedPERTransition(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "unauthorized-store"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	config := acipPERConfig(store)
	config.Authority = per.NewAuthority("different-owner", nil)
	entity, err := per.NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	protocol, err := NewPERCooperativeProtocol(entity, store, "untrusted-model", "acip:append")
	if err != nil {
		t.Fatal(err)
	}
	_, err = protocol.SubmitContributionContext(ctx, ContributionInput{
		Origin:        ExternalOrigin{Provider: "p", Model: "m"},
		ParentRootCID: "root:knowledge", ParentVersion: 1,
		Claims: []ReasoningFact{{Statement: Statement{"s", "p", "o"}, Value: per.ZyrionTrue}},
	}, time.Now().UTC())
	if err == nil {
		t.Fatal("unauthorized actor changed the persistent ACIP registry")
	}
	if entity.Snapshot().Version != 0 || len(entity.History()) != 0 {
		t.Fatal("unauthorized contribution changed PER committed state")
	}
}
