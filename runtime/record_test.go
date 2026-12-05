package per

import (
	"context"
	"encoding/json"
	"testing"
)

// TestRecordJSONContainsTransitionMemory ensures adapters can actually serialize the
// candidate state as well as its version and evidence.
// ES: Record es la frontera hacia persistencia/replicación; su JSON debe contener la
// memoria, no solo su versión. EN: Record crosses persistence/replication boundaries;
// its JSON must include memory, not only the version.
func TestRecordJSONContainsTransitionMemory(t *testing.T) {
	entity, err := NewEntity(Config{
		Identity:      Identity{RootCID: "root:json-test", NodeID:"node:json-test", PeerID:"peer:json-test"},
		Authority:     NewAuthority("owner", map[string][]string{"owner":{"write"}}),
		Initial:       map[string]string{"key": "before"},
		Authenticator: allowAllAuthenticator{},
		Persister:     discardPersister{},
		Replicator:    discardReplicator{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(context.Background(), TransitionRequest{
		ID: "json-transition", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: jsonTestOperation{},
	}); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(Record{Identity: entity.Identity(), Snapshot: entity.Snapshot(), Evidence: entity.History()[0]})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	snapshot, ok := decoded["snapshot"].(map[string]any)
	if !ok {
		t.Fatalf("snapshot missing in serialized record: %s", encoded)
	}
	values, ok := snapshot["values"].(map[string]any)
	if !ok || values["key"] != "after" {
		t.Fatalf("serialized snapshot values = %#v, want key=after; JSON: %s", snapshot["values"], encoded)
	}
}

type allowAllAuthenticator struct{}

func (allowAllAuthenticator) Authenticate(context.Context, string) error { return nil }
type discardPersister struct{}

func (discardPersister) Persist(context.Context, Record) error { return nil }
type discardReplicator struct{}

func (discardReplicator) Replicate(context.Context, Record) error { return nil }
type jsonTestOperation struct{}

func (jsonTestOperation) Apply(state *MutableState) error { state.Set("key", "after"); return nil }
