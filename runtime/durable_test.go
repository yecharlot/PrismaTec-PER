package per

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestFileStoreRecoversEntityAcrossProcessInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "entity.journal")
	store, err := OpenFileStore(path)
	if err != nil { t.Fatal(err) }
	auth := &testAuthenticator{}
	replica := &testReplicator{}
	config := Config{
		Identity: Identity{RootCID:"root:durable", NodeID:"node:a", PeerID:"peer:process-a"},
		Authority: NewAuthority("owner", map[string][]string{"worker":{"inventory.write"}}),
		Initial: map[string]string{"quantity":"10"},
		Authenticator: auth, Persister:store, Replicator:replica,
	}
	firstProcess, err := NewEntity(config)
	if err != nil { t.Fatal(err) }
	first, err := firstProcess.RequestTransition(context.Background(), TransitionRequest{
		ID:"receive-1", ActorID:"worker", Capability:"inventory.write", ExpectedVersion:0,
		Operation:testOperation(func(state *MutableState) error { state.Set("quantity","15"); return nil }),
	})
	if err != nil { t.Fatal(err) }
	if first.ToVersion != 1 { t.Fatalf("first transition version = %d", first.ToVersion) }
	if err := store.Close(); err != nil { t.Fatal(err) }

	// A new process opens the same durable journal with no memory from process A.
	storeB, err := OpenFileStore(path)
	if err != nil { t.Fatal(err) }
	defer storeB.Close()
	config.Persister, config.Replicator = storeB, &testReplicator{}
	config.Identity.PeerID = "peer:process-b"
	secondProcess, err := RecoverEntity(context.Background(), config, storeB)
	if err != nil { t.Fatal(err) }
	if got := secondProcess.Snapshot(); got.Version != 1 {
		t.Fatalf("recovered version = %d, want 1", got.Version)
	} else if value, _ := got.Value("quantity"); value != "15" {
		t.Fatalf("recovered quantity = %q, want 15", value)
	}
	if got := secondProcess.History(); len(got) != 1 || got[0].Hash != first.Hash {
		t.Fatalf("recovered history = %#v, want first transition", got)
	}
	if _, err := secondProcess.RequestTransition(context.Background(), TransitionRequest{
		ID:"receive-1", ActorID:"worker", Capability:"inventory.write", ExpectedVersion:1,
		Operation:testOperation(func(state *MutableState) error { state.Set("quantity","999"); return nil }),
	}); !errors.Is(err,ErrDuplicateTransition) {
		t.Fatalf("replayed transition ID error = %v, want ErrDuplicateTransition",err)
	}
	if _, err := secondProcess.RequestTransition(context.Background(), TransitionRequest{
		ID:"takeover", ActorID:"intruder", Capability:"inventory.write", ExpectedVersion:1,
		Operation:testOperation(func(state *MutableState) error { state.Set("quantity","999"); return nil }),
	}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("unauthorized recovery transition error = %v, want ErrUnauthorized", err)
	}
	if got := secondProcess.Snapshot(); got.Version != 1 {
		t.Fatalf("unauthorized proposal advanced version to %d", got.Version)
	}
	if _, err := secondProcess.RequestTransition(context.Background(), TransitionRequest{
		ID:"receive-2", ActorID:"worker", Capability:"inventory.write", ExpectedVersion:1,
		Operation:testOperation(func(state *MutableState) error { state.Set("quantity","20"); return nil }),
	}); err != nil { t.Fatalf("legitimate recovered transition: %v", err) }
	if err := storeB.Close(); err != nil { t.Fatal(err) }

	storeC, err := OpenFileStore(path)
	if err != nil { t.Fatal(err) }
	defer storeC.Close()
	config.Persister, config.Replicator = storeC, &testReplicator{}
	thirdProcess, err := RecoverEntity(context.Background(), config, storeC)
	if err != nil { t.Fatal(err) }
	if got := thirdProcess.Snapshot(); got.Version != 2 {
		t.Fatalf("second recovery version = %d, want 2", got.Version)
	} else if value, _ := got.Value("quantity"); value != "20" {
		t.Fatalf("second recovery quantity = %q, want 20", value)
	}
}

func TestTransitionIDCannotBeReused(t *testing.T) {
	fixture := newTestFixture(t, map[string]string{"value":"before"})
	request := validRequest("one-id", 0, setValue("value","after"))
	if _, err := fixture.entity.RequestTransition(context.Background(), request); err != nil { t.Fatal(err) }
	request.ExpectedVersion = 1
	request.Operation = setValue("value","different")
	if _, err := fixture.entity.RequestTransition(context.Background(), request); !errors.Is(err, ErrDuplicateTransition) {
		t.Fatalf("reused transition ID error = %v, want ErrDuplicateTransition", err)
	}
	if got := fixture.entity.Snapshot(); got.Version != 1 {
		t.Fatalf("reused transition ID advanced version to %d", got.Version)
	}
}

func TestRecoveryRejectsTamperedJournalRecord(t *testing.T) {
	store, err := OpenFileStore(filepath.Join(t.TempDir(),"tampered.journal"))
	if err != nil { t.Fatal(err) }
	defer store.Close()
	config := Config{
		Identity:Identity{RootCID:"root:tampered",NodeID:"node:a",PeerID:"peer:a"},
		Authority:NewAuthority("owner",map[string][]string{"worker":{"write"}}),
		Initial:map[string]string{"value":"initial"},
		Authenticator:&testAuthenticator{},Persister:store,Replicator:&testReplicator{},
	}
	entity, err := NewEntity(config)
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(context.Background(),validRequest("t1",0,setValue("value","valid"))); err != nil { t.Fatal(err) }
	records, err := store.Load(context.Background(),config.Identity.RootCID)
	if err != nil { t.Fatal(err) }
	records[1].Snapshot.values["value"] = "tampered"
	reader := recordReaderFunc(func(context.Context,RootCID)([]Record,error){ return records,nil })
	if _, err := RecoverEntity(context.Background(),config,reader); !errors.Is(err,ErrInvalidJournal) {
		t.Fatalf("tampered recovery error = %v, want ErrInvalidJournal",err)
	}
}

type recordReaderFunc func(context.Context,RootCID)([]Record,error)
func (fn recordReaderFunc) Load(ctx context.Context, root RootCID)([]Record,error){ return fn(ctx,root) }

func TestOwnerDoesNotReceiveImplicitWildcardCapability(t *testing.T) {
	fixture := newTestFixture(t, map[string]string{"value":"before"})
	request := validRequest("owner-no-bypass",0,setValue("value","after"))
	request.ActorID = "owner"
	request.Capability = "unlisted.capability"
	if _, err := fixture.entity.RequestTransition(context.Background(),request); !errors.Is(err,ErrUnauthorized) {
		t.Fatalf("owner wildcard request error = %v, want ErrUnauthorized",err)
	}
	if got := fixture.entity.Snapshot(); got.Version != 0 {
		t.Fatalf("unauthorized owner request advanced version to %d",got.Version)
	}
}
