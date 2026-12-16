package arkea

import (
	"context"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type testAuth struct{}

func (testAuth) Authenticate(context.Context, string) error { return nil }

type testPersister struct{}

func (testPersister) PersistWithOutbox(context.Context, per.Record, per.OutboxMessage) error {
	return nil
}

type testOutbox struct{}

func (testOutbox) Claim(context.Context, string, int, time.Duration) ([]per.OutboxMessage, error) {
	return nil, nil
}

func (testOutbox) Ack(context.Context, string, string) error { return nil }

func (testOutbox) Retry(context.Context, string, string, time.Time, string) error {
	return nil
}

type testOperation struct{}

func (testOperation) Apply(state *per.MutableState) error {
	state.Set("revision", "next")
	return nil
}

func testEntity(t *testing.T) *per.Entity {
	t.Helper()
	entity, err := per.NewEntity(per.Config{
		Identity:      per.Identity{RootCID: "root:arkea-test", NodeID: "node:test", PeerID: "peer:test"},
		Authority:     per.NewAuthority("owner", nil),
		Initial:       map[string]string{"revision": "initial"},
		Authenticator: testAuth{},
		Persister:     testPersister{},
		Outbox:        testOutbox{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return entity
}

func TestNewAbstractionBindsToPERIdentityAndVersion(t *testing.T) {
	entity := testEntity(t)
	abstraction, err := NewAbstraction(entity, AbstractionSpec{
		Label:        "relation recognizer",
		Relations:    []Relation{{ID: "r1", Predicate: "recognizes", Target: "relation"}},
		Capabilities: []Capability{{ID: "c1", Description: "recognize relations", Contract: "returns typed relation candidates"}},
		Constraints:  []Constraint{{ID: "k1", Statement: "does not authenticate evidence sources"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if abstraction.RootCID != entity.Identity().RootCID || abstraction.EntityVersion != entity.Snapshot().Version {
		t.Fatalf("abstraction is not bound to current PER entity: %+v", abstraction)
	}
	if err := abstraction.ValidateBinding(entity); err != nil {
		t.Fatal(err)
	}
}

func TestAbstractionRejectsDuplicateAndSelfProvenance(t *testing.T) {
	entity := testEntity(t)
	_, err := NewAbstraction(entity, AbstractionSpec{
		Label: "invalid",
		Relations: []Relation{
			{ID: "same", Predicate: "p", Target: "x"},
			{ID: "same", Predicate: "q", Target: "y"},
		},
	})
	if err == nil {
		t.Fatal("duplicate relation IDs were accepted")
	}

	_, err = NewAbstraction(entity, AbstractionSpec{
		Label:      "self-origin",
		Provenance: []Provenance{{ParentRootCID: entity.Identity().RootCID, Relation: "derived-from"}},
	})
	if err == nil {
		t.Fatal("self-referential provenance was accepted")
	}
}

func TestAbstractionBindingRejectsStalePERVersion(t *testing.T) {
	entity := testEntity(t)
	abstraction, err := NewAbstraction(entity, AbstractionSpec{Label: "version zero"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = entity.RequestTransition(context.Background(), per.TransitionRequest{
		ID:              "advance",
		ActorID:         "owner",
		Capability:      "any",
		ExpectedVersion: 0,
		Operation:       testOperation{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := abstraction.ValidateBinding(entity); err == nil {
		t.Fatal("stale abstraction binding was accepted after PER evolution")
	}
}
