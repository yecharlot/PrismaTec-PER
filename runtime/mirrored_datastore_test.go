package per

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	datastore "github.com/ipfs/go-datastore"
	dsq "github.com/ipfs/go-datastore/query"
	dssync "github.com/ipfs/go-datastore/sync"
)

type nonComparableBatching struct {
	datastore.Batching
	marker map[string]struct{}
}

func TestNewMirroredDatastoreAcceptsNonComparableImplementations(t *testing.T) {
	authority := nonComparableBatching{
		Batching: datastore.NewMapDatastore(),
		marker:   map[string]struct{}{"authority": {}},
	}
	replica := nonComparableBatching{
		Batching: datastore.NewMapDatastore(),
		marker:   map[string]struct{}{"replica": {}},
	}

	mirror, err := NewMirroredDatastore(authority, replica)
	if err != nil {
		t.Fatalf("constructor rejected valid datastore implementations: %v", err)
	}
	if err := mirror.Close(); err != nil {
		t.Fatalf("close mirrored datastore: %v", err)
	}

	shared := dssync.MutexWrap(datastore.NewMapDatastore())
	if _, err := NewMirroredDatastore(shared, shared); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("constructor accepted the same datastore instance twice: %v", err)
	}
}

func TestMirroredDatastoreWritesBothAndPrefersAuthority(t *testing.T) {
	server := newCloudflareTestServer()
	defer server.Close()
	ctx := context.Background()
	authority, err := NewCloudflareDatastore(server.URL, "test-token", "mirror")
	if err != nil {
		t.Fatal(err)
	}
	replica := dssync.MutexWrap(datastore.NewMapDatastore())
	mirror, err := NewMirroredDatastore(authority, replica)
	if err != nil {
		t.Fatal(err)
	}
	defer mirror.Close()

	key := datastore.NewKey("/per/mirror/value")
	if err := mirror.Put(ctx, key, []byte("committed")); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]datastore.Datastore{"authority": authority, "replica": replica} {
		got, err := target.Get(ctx, key)
		if err != nil || string(got) != "committed" {
			t.Fatalf("%s value=%q err=%v", name, got, err)
		}
	}

	// A stale local value must not override the authoritative Cloudflare value.
	if err := replica.Put(ctx, key, []byte("stale-local")); err != nil {
		t.Fatal(err)
	}
	got, err := mirror.Get(ctx, key)
	if err != nil || string(got) != "committed" {
		t.Fatalf("authoritative read=%q err=%v", got, err)
	}

	results, err := mirror.Query(ctx, dsq.Query{Prefix: "/per/mirror"})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := results.Rest()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || string(entries[0].Value) != "committed" {
		t.Fatalf("merged query=%v; want one authoritative value", entries)
	}
}

func TestMirroredDatastoreConditionalConflictDoesNotWriteReplica(t *testing.T) {
	server := newCloudflareTestServer()
	defer server.Close()
	ctx := context.Background()
	authority, err := NewCloudflareDatastore(server.URL, "test-token", "mirror-cas")
	if err != nil {
		t.Fatal(err)
	}
	replica := dssync.MutexWrap(datastore.NewMapDatastore())
	mirror, err := NewMirroredDatastore(authority, replica)
	if err != nil {
		t.Fatal(err)
	}
	defer mirror.Close()

	key := datastore.NewKey("/per/value")
	if err := authority.Put(ctx, key, []byte("head-1")); err != nil {
		t.Fatal(err)
	}
	if err := replica.Put(ctx, key, []byte("head-1")); err != nil {
		t.Fatal(err)
	}
	batch, err := mirror.Batch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := batch.Put(ctx, datastore.NewKey("/per/should-not-exist"), []byte("bad")); err != nil {
		t.Fatal(err)
	}
	conditional := batch.(interface {
		CommitIf(context.Context, []cloudflareKVCondition) error
	})
	err = conditional.CommitIf(ctx, []cloudflareKVCondition{{Key: key.String(), Exists: true, Value: []byte("stale-head")}})
	if !errors.Is(err, ErrStaleVersion) {
		t.Fatalf("conditional commit error=%v, want stale version", err)
	}
	if _, err := replica.Get(ctx, datastore.NewKey("/per/should-not-exist")); !errors.Is(err, datastore.ErrNotFound) {
		t.Fatalf("conditional failure leaked into local replica: %v", err)
	}
}

func TestMirroredDatastoreFallsBackToPebbleReplicaWhenAuthorityUnavailable(t *testing.T) {
	server := newCloudflareTestServer()
	ctx := context.Background()
	authority, err := NewCloudflareDatastore(server.URL, "test-token", "mirror-fallback")
	if err != nil {
		t.Fatal(err)
	}
	replica := dssync.MutexWrap(datastore.NewMapDatastore())
	mirror, err := NewMirroredDatastore(authority, replica)
	if err != nil {
		t.Fatal(err)
	}
	key := datastore.NewKey("/per/cached")
	if err := replica.Put(ctx, key, []byte("local-copy")); err != nil {
		t.Fatal(err)
	}
	server.Close()
	got, err := mirror.Get(ctx, key)
	if err != nil || string(got) != "local-copy" {
		t.Fatalf("fallback value=%q err=%v", got, err)
	}
	_ = mirror.Close()
}

func TestMigrateMissingDatastoreKeysNeverOverwritesCloudflare(t *testing.T) {
	server := newCloudflareTestServer()
	defer server.Close()
	ctx := context.Background()
	local := dssync.MutexWrap(datastore.NewMapDatastore())
	remote, err := NewCloudflareDatastore(server.URL, "test-token", "migration")
	if err != nil {
		t.Fatal(err)
	}

	newKey := datastore.NewKey("/per/new")
	existingKey := datastore.NewKey("/per/existing")
	if err := local.Put(ctx, newKey, []byte("local-new")); err != nil {
		t.Fatal(err)
	}
	if err := local.Put(ctx, existingKey, []byte("stale-local")); err != nil {
		t.Fatal(err)
	}
	if err := remote.Put(ctx, existingKey, []byte("authoritative")); err != nil {
		t.Fatal(err)
	}

	report, err := MigrateMissingDatastoreKeys(ctx, local, remote)
	if err != nil {
		t.Fatal(err)
	}
	if report.Copied != 1 || report.Present != 1 {
		t.Fatalf("migration report=%+v, want copied=1 present=1", report)
	}
	got, err := remote.Get(ctx, newKey)
	if err != nil || string(got) != "local-new" {
		t.Fatalf("migrated value=%q err=%v", got, err)
	}
	got, err = remote.Get(ctx, existingKey)
	if err != nil || string(got) != "authoritative" {
		t.Fatalf("overwritten remote value=%q err=%v", got, err)
	}
}

func TestMirroredIPFSStoreRecoversEntityOnFreshPebbleReplica(t *testing.T) {
	server := newCloudflareTestServer()
	defer server.Close()
	ctx := context.Background()
	namespace := "entity-recovery"
	firstRemote, err := NewCloudflareDatastore(server.URL, "test-token", namespace)
	if err != nil {
		t.Fatal(err)
	}
	firstStore, err := OpenMirroredIPFSStore(ctx, filepath.Join(t.TempDir(), "node-a"), firstRemote)
	if err != nil {
		t.Fatal(err)
	}
	entity, err := NewEntity(ipfsConfig(firstStore))
	if err != nil {
		t.Fatal(err)
	}
	_, err = entity.RequestTransition(ctx, TransitionRequest{
		ID: "mirror-recovery-transition", ActorID: "owner", Capability: "write",
		ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}

	secondRemote, err := NewCloudflareDatastore(server.URL, "test-token", namespace)
	if err != nil {
		t.Fatal(err)
	}
	secondStore, err := OpenMirroredIPFSStore(ctx, filepath.Join(t.TempDir(), "node-b"), secondRemote)
	if err != nil {
		t.Fatal(err)
	}
	defer secondStore.Close()
	recovered, err := RecoverEntity(ctx, ipfsConfig(secondStore))
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Snapshot().Version != 1 {
		t.Fatalf("recovered version=%d, want 1", recovered.Snapshot().Version)
	}
	if value, _ := recovered.Snapshot().Value("counter"); value != "1" {
		t.Fatalf("recovered counter=%q, want 1", value)
	}
}

func TestMirroredPublicBlockNeverFallsBackAcrossPrivacyAuthorityFailure(t *testing.T) {
	server := newCloudflareTestServer()
	ctx := context.Background()
	remote, err := NewCloudflareDatastore(server.URL, "test-token", "privacy-mirror")
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("private-ciphertext")
	contentCID, err := ContentCID(payload)
	if err != nil {
		t.Fatal(err)
	}
	privateStore, err := OpenIPFSStoreWithDatastore(ctx, remote)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := privateStore.PutPrivateBlock(ctx, "root:private", "secret", payload); err != nil {
		t.Fatal(err)
	}
	// Simulate a stale Pebble replica that has the block but missed its privacy marker.
	replica := dssync.MutexWrap(datastore.NewMapDatastore())
	if err := replica.Put(ctx, blockKey(contentCID), payload); err != nil {
		t.Fatal(err)
	}
	mirror, err := NewMirroredDatastore(remote, replica)
	if err != nil {
		t.Fatal(err)
	}
	store := &IPFSStore{db: mirror}
	if _, err := store.GetPublicBlock(ctx, contentCID); !errors.Is(err, ErrPrivateBlockRequired) {
		t.Fatalf("remote privacy check error=%v, want private block rejection", err)
	}
	server.Close()
	if got, err := store.GetPublicBlock(ctx, contentCID); err == nil {
		t.Fatalf("returned private content %q while privacy authority was unavailable", got)
	}
	_ = mirror.Close()
}
