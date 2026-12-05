package per

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

type contentTestJournal struct {
	mu sync.Mutex
	records []Record
}

func (j *contentTestJournal) Persist(_ context.Context, record Record) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.records = append(j.records, record)
	return nil
}

func (j *contentTestJournal) Load(_ context.Context, root RootCID) ([]Record, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	var records []Record
	for _, record := range j.records {
		if record.Identity.RootCID == root {
			records = append(records, record)
		}
	}
	return records, nil
}

func TestContentManifestIsCommittedAndRecoveredWithEntityVersion(t *testing.T) {
	ctx := context.Background()
	const root RootCID = "root:content-lifecycle"
	store, err := OpenFileContentStore(filepath.Join(t.TempDir(), "content"))
	if err != nil { t.Fatal(err) }
	journal := &contentTestJournal{}
	replicator := &testReplicator{}
	config := Config{
		Identity: Identity{RootCID:root, NodeID:"node:content", PeerID:"peer:content"},
		Authority: NewAuthority("owner", map[string][]string{"worker":{"write"}}),
		Initial: map[string]string{"status":"created"},
		Authenticator: &testAuthenticator{},
		Persister: journal,
		Replicator: replicator,
		ContentStore: store,
	}
	entity, err := NewEntity(config)
	if err != nil { t.Fatal(err) }
	genesis := journal.records[0]
	if genesis.Snapshot.ContentManifestCID == "" || genesis.Evidence.ContentManifestCID != genesis.Snapshot.ContentManifestCID {
		t.Fatalf("genesis did not bind manifest CID in snapshot and evidence: %+v", genesis)
	}
	if _, err := loadVerifiedContentManifest(ctx, store, root, 0, genesis.Evidence.ContentManifestCID); err != nil {
		t.Fatalf("verify genesis manifest: %v", err)
	}

	entry, err := StoreContentEntry(ctx, store, "programs/decision.lisp", "text/plain", []byte("(propose-set \"status\" \"active\")"))
	if err != nil { t.Fatal(err) }
	manifest, err := NewContentManifest(root, 1, []ContentEntry{entry})
	if err != nil { t.Fatal(err) }
	evidence, err := entity.RequestTransition(ctx, TransitionRequest{
		ID:"content-v1", ActorID:"worker", Capability:"write", ExpectedVersion:0,
		Operation:ContentManifestTransition{Manifest:manifest, Operation:setValue("status","active")},
	})
	if err != nil { t.Fatal(err) }
	snapshot := entity.Snapshot()
	if snapshot.Version != 1 || snapshot.ContentManifestCID == "" || snapshot.ContentManifestCID != evidence.ContentManifestCID {
		t.Fatalf("versioned manifest not committed consistently: snapshot=%+v evidence=%+v", snapshot, evidence)
	}
	if snapshot.ContentManifestCID == genesis.Evidence.ContentManifestCID {
		t.Fatal("content evolution reused the genesis manifest CID")
	}
	if _, err := loadVerifiedContentManifest(ctx, store, root, 1, snapshot.ContentManifestCID); err != nil {
		t.Fatalf("verify committed manifest: %v", err)
	}

	encoded, err := json.Marshal(snapshot)
	if err != nil { t.Fatal(err) }
	var decoded Snapshot
	if err := json.Unmarshal(encoded, &decoded); err != nil { t.Fatal(err) }
	if decoded.ContentManifestCID != snapshot.ContentManifestCID || decoded.Version != snapshot.Version {
		t.Fatalf("snapshot JSON lost versioned manifest reference: encoded=%s decoded=%+v", encoded, decoded)
	}

	recoveredConfig := config
	recoveredConfig.Identity.PeerID = "peer:recovered"
	recovered, err := RecoverEntity(ctx, recoveredConfig, journal)
	if err != nil { t.Fatal(err) }
	recoveredSnapshot := recovered.Snapshot()
	if recovered.Identity().RootCID != root || recovered.Identity().PeerID != "peer:recovered" ||
		recoveredSnapshot.Version != 1 || recoveredSnapshot.ContentManifestCID != snapshot.ContentManifestCID {
		t.Fatalf("recovered entity lost stable identity or manifest version: identity=%+v snapshot=%+v", recovered.Identity(), recoveredSnapshot)
	}
	if got, _ := recoveredSnapshot.Value("status"); got != "active" { t.Fatalf("recovered state = %q, want active", got) }
}

func TestContentManifestTransitionRejectsWrongVersionAndMissingBlocks(t *testing.T) {
	ctx := context.Background()
	store, err := OpenFileContentStore(filepath.Join(t.TempDir(), "content"))
	if err != nil { t.Fatal(err) }
	journal := &contentTestJournal{}
	entity, err := NewEntity(Config{
		Identity: Identity{RootCID:"root:content-reject", NodeID:"node:content", PeerID:"peer:content"},
		Authority: NewAuthority("owner", map[string][]string{"worker":{"write"}}),
		Authenticator: &testAuthenticator{}, Persister:journal, Replicator:&testReplicator{}, ContentStore:store,
	})
	if err != nil { t.Fatal(err) }

	wrongVersion, err := NewContentManifest("root:content-reject", 2, nil)
	if err != nil { t.Fatal(err) }
	_, err = entity.RequestTransition(ctx, TransitionRequest{ID:"wrong-version", ActorID:"worker", Capability:"write", ExpectedVersion:0, Operation:ContentManifestTransition{Manifest:wrongVersion}})
	if !errors.Is(err, ErrInvalidContentManifest) { t.Fatalf("wrong manifest version error = %v", err) }
	if entity.Snapshot().Version != 0 || len(journal.records) != 1 { t.Fatal("wrong-version manifest changed committed entity") }

	missingCID := ContentManifestCID(rawSHA256CID([]byte("not stored")))
	missing, err := NewContentManifest("root:content-reject", 1, []ContentEntry{{Path:"missing.bin",MediaType:"application/octet-stream",CID:missingCID,Size:10}})
	if err != nil { t.Fatal(err) }
	_, err = entity.RequestTransition(ctx, TransitionRequest{ID:"missing-block", ActorID:"worker", Capability:"write", ExpectedVersion:0, Operation:ContentManifestTransition{Manifest:missing}})
	if !errors.Is(err, ErrInvalidContentManifest) { t.Fatalf("missing block error = %v", err) }
	if entity.Snapshot().Version != 0 || len(journal.records) != 1 { t.Fatal("manifest with missing block changed committed entity") }
}
