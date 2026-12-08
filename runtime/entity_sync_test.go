package per

import (
	"context"
	"errors"
	"crypto/rand"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
	libp2pcrypto "github.com/libp2p/go-libp2p/core/crypto"
)

func TestEntitySyncTransfersAndRecoversCompleteHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	providerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer providerHost.Close()
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer consumerHost.Close()

	providerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	defer consumerStore.Close()

	entity, err := NewEntity(ipfsConfig(providerStore))
	if err != nil { t.Fatal(err) }
	for i := uint64(0); i < 3; i++ {
		value := string(rune('1' + i))
		_, err := entity.RequestTransition(ctx, TransitionRequest{
			ID: "sync-" + value, ActorID: "owner", Capability: "write", ExpectedVersion: i,
			Operation: testOperation(func(state *MutableState) error {
				state.Set("counter", value)
				return nil
			}),
		})
		if err != nil { t.Fatal(err) }
	}

	providerRouting := testContentRouting{}
	consumerRouting := testContentRouting{providers: []peer.AddrInfo{{
		ID: providerHost.ID(),
		Addrs: providerHost.Addrs(),
	}}}
	providerSync, err := NewEntitySync(providerStore, providerHost, providerRouting)
	if err != nil { t.Fatal(err) }
	custodyPolicy, err := NewPeerIDAllowlist(providerHost.ID())
	if err != nil { t.Fatal(err) }
	consumerSync, err := NewEntitySyncWithCustodyAuthorizer(consumerStore, consumerHost, consumerRouting, custodyPolicy)
	if err != nil { t.Fatal(err) }

	if err := providerSync.ProvideEntity(ctx, entity.Identity().RootCID); err != nil {
		t.Fatal(err)
	}
	manifest, err := consumerSync.SyncEntity(ctx, entity.Identity().RootCID)
	if err != nil { t.Fatal(err) }
	if manifest.Version != 3 { t.Fatalf("manifest version=%d, want 3", manifest.Version) }
	if manifest.SignerPeerID != providerHost.ID().String() || len(manifest.Signature) == 0 {
		t.Fatal("entity manifest is missing its provider identity signature")
	}
	tampered := manifest
	tampered.EvidenceHash = "tampered-evidence"
	if err := consumerSync.verifyManifest(tampered, providerHost.ID()); err == nil {
		t.Fatal("tampered entity manifest passed signature verification")
	}
	tamperedSignature := manifest
	tamperedSignature.Signature = append([]byte(nil), manifest.Signature...)
	tamperedSignature.Signature[0] ^= 0xff
	if err := consumerSync.verifyManifest(tamperedSignature, providerHost.ID()); err == nil {
		t.Fatal("tampered manifest signature was accepted")
	}
	if err := consumerSync.verifyManifest(manifest, consumerHost.ID()); err == nil {
		t.Fatal("manifest signed by another PeerID was accepted")
	}

	records, err := consumerStore.LoadRecords(ctx, entity.Identity().RootCID)
	if err != nil { t.Fatal(err) }
	if len(records) != 3 { t.Fatalf("transferred records=%d, want 3", len(records)) }
	recovered, err := RecoverEntity(ctx, ipfsConfig(consumerStore))
	if err != nil { t.Fatal(err) }
	if recovered.Snapshot().Version != 3 { t.Fatalf("recovered version=%d, want 3", recovered.Snapshot().Version) }
	if got, _ := recovered.Snapshot().Value("counter"); got != "3" {
		t.Fatalf("recovered counter=%q, want 3", got)
	}
	if len(recovered.History()) != 3 { t.Fatalf("recovered history=%d, want 3", len(recovered.History())) }

	deniedHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer deniedHost.Close()
	deniedStore, err := OpenIPFSStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	defer deniedStore.Close()
	untrustedPolicy, err := NewPeerIDAllowlist(deniedHost.ID())
	if err != nil { t.Fatal(err) }
	deniedSync, err := NewEntitySyncWithCustodyAuthorizer(deniedStore, deniedHost, consumerRouting, untrustedPolicy)
	if err != nil { t.Fatal(err) }
	if _, err := deniedSync.SyncEntity(ctx, entity.Identity().RootCID); !errors.Is(err, ErrCustodyUnauthorized) {
		t.Fatalf("unauthorized custodian error=%v, want ErrCustodyUnauthorized", err)
	}
}

func TestEntitySyncRejectsManifestForDifferentRoot(t *testing.T) {
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	defer store.Close()
	h, err := libp2p.New()
	if err != nil { t.Fatal(err) }
	defer h.Close()
	syncer, err := NewEntitySync(store, h, testContentRouting{})
	if err != nil { t.Fatal(err) }
	manifest := EntityManifest{SchemaVersion: ipfsStoreSchema, RootCID: "other-root", Version: 1, HeadCommitCID: "bafk", EvidenceHash: "hash"}
	blocks := map[string][]byte{}
	if err := store.installEntityDAG(context.Background(), manifest, blocks); err == nil {
		t.Fatal("expected incomplete manifest DAG to be rejected")
	}
	_ = syncer
}

func makeEntitySyncTestRecord(t *testing.T, root RootCID, transitionID string, version uint64, values map[string]string) Record {
	t.Helper()
	snapshot := Snapshot{Version: version, values: clone(values)}
	evidence, err := makeEvidence(root, TransitionRequest{ID: transitionID, ActorID: "owner"}, version-1, snapshot, "")
	if err != nil {
		t.Fatal(err)
	}
	return Record{Identity: Identity{RootCID: root}, Snapshot: snapshot, Evidence: evidence}
}

func TestValidateOutboxEnvelopeRejectsAlteredEmbeddedRecord(t *testing.T) {
	root := RootCID("root-envelope-validation")
	record := makeEntitySyncTestRecord(t, root, "transition-1", 1, map[string]string{"counter": "1"})
	message := OutboxMessage{
		ID: outboxMessageID(root, "transition-1"), RootCID: root,
		TransitionID: "transition-1", Sequence: 1, Record: record,
	}
	if err := validateOutboxEnvelope(record, message, root, 1); err != nil {
		t.Fatalf("valid envelope rejected: %v", err)
	}

	tampered := message
	tampered.Record.Snapshot.values = map[string]string{"counter": "999"}
	if err := validateOutboxEnvelope(record, tampered, root, 1); err == nil {
		t.Fatal("expected altered embedded snapshot to be rejected")
	}
}

func TestRegisterOutboxIndexRejectsDuplicateMessageID(t *testing.T) {
	index := make(map[string]string)
	if err := registerOutboxIndex(index, "same-message", "bafy-first"); err != nil {
		t.Fatal(err)
	}
	if err := registerOutboxIndex(index, "same-message", "bafy-second"); err == nil {
		t.Fatal("expected duplicate outbox message ID to be rejected")
	}
	if got := index["same-message"]; got != "bafy-first" {
		t.Fatalf("first outbox index was overwritten: %q", got)
	}
}

func TestEntityManifestReadsConsistentStoreSnapshot(t *testing.T) {
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	ctx := context.Background()
	entity, err := NewEntity(ipfsConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	_, err = entity.RequestTransition(ctx, TransitionRequest{
		ID: "manifest-snapshot-1", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	store.mu.Lock()
	started := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		close(started)
		manifest, manifestErr := store.EntityManifest(ctx, entity.Identity().RootCID)
		if manifestErr == nil && (manifest.Version != 1 || manifest.HeadCommitCID == "" || manifest.EvidenceHash == "") {
			manifestErr = ErrCorruptRecord
		}
		result <- manifestErr
	}()
	<-started
	select {
	case err := <-result:
		store.mu.Unlock()
		t.Fatalf("EntityManifest bypassed the store snapshot lock: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	store.mu.Unlock()

	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("EntityManifest failed after snapshot lock released: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("EntityManifest did not complete")
	}
}


func TestEntitySyncRejectsRemoteForkThatDoesNotExtendLocalHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	providerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer providerHost.Close()
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer consumerHost.Close()

	providerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	defer consumerStore.Close()

	const root RootCID = "root:fork-protection"
	localConfig := ipfsConfig(consumerStore)
	localConfig.Identity.RootCID = root
	localEntity, err := NewEntity(localConfig)
	if err != nil { t.Fatal(err) }
	_, err = localEntity.RequestTransition(ctx, TransitionRequest{
		ID: "local-genesis", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("branch", "local")
			return nil
		}),
	})
	if err != nil { t.Fatal(err) }

	remoteConfig := ipfsConfig(providerStore)
	remoteConfig.Identity.RootCID = root
	remoteEntity, err := NewEntity(remoteConfig)
	if err != nil { t.Fatal(err) }
	_, err = remoteEntity.RequestTransition(ctx, TransitionRequest{
		ID: "remote-genesis", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("branch", "remote")
			return nil
		}),
	})
	if err != nil { t.Fatal(err) }
	_, err = remoteEntity.RequestTransition(ctx, TransitionRequest{
		ID: "remote-second", ActorID: "owner", Capability: "write", ExpectedVersion: 1,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "2")
			return nil
		}),
	})
	if err != nil { t.Fatal(err) }

	providerSync, err := NewEntitySync(providerStore, providerHost, testContentRouting{})
	if err != nil { t.Fatal(err) }
	consumerSync, err := NewEntitySync(consumerStore, consumerHost, testContentRouting{providers: []peer.AddrInfo{{
		ID: providerHost.ID(), Addrs: providerHost.Addrs(),
	}}})
	if err != nil { t.Fatal(err) }
	if err := providerSync.ProvideEntity(ctx, root); err != nil { t.Fatal(err) }
	if _, err := consumerSync.SyncEntity(ctx, root); !errors.Is(err, ErrCorruptRecord) {
		t.Fatalf("fork synchronization error=%v, want ErrCorruptRecord", err)
	}

	records, err := consumerStore.LoadRecords(ctx, root)
	if err != nil { t.Fatal(err) }
	if len(records) != 1 || records[0].Evidence.TransitionID != "local-genesis" {
		t.Fatalf("local history was replaced: records=%v", records)
	}
}


func TestEntityManifestSupportsNonEd25519Libp2pIdentity(t *testing.T) {
	privateKey, publicKey, err := libp2pcrypto.GenerateECDSAKeyPair(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	providerHost, err := libp2p.New(
		libp2p.Identity(privateKey),
		libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer providerHost.Close()
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerHost.Close()
	if err := consumerHost.Peerstore().AddPubKey(providerHost.ID(), publicKey); err != nil {
		t.Fatal(err)
	}

	providerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()
	providerSync, err := NewEntitySync(providerStore, providerHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	consumerSync, err := NewEntitySync(consumerStore, consumerHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}

	manifest := EntityManifest{
		SchemaVersion: ipfsStoreSchema,
		RootCID: "root:ecdsa-identity",
		Version: 1,
		HeadCommitCID: "bafy-head",
		EvidenceHash: "evidence-hash",
	}
	if err := providerSync.signManifest(&manifest); err != nil {
		t.Fatalf("sign ECDSA libp2p manifest: %v", err)
	}
	if err := consumerSync.verifyManifest(manifest, providerHost.ID()); err != nil {
		t.Fatalf("verify ECDSA libp2p manifest: %v", err)
	}
}


func TestEntitySyncWithoutAuthorizedCustodianPreservesValidLocalHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	providerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerHost.Close()
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerHost.Close()

	providerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()

	const root RootCID = "root:no-authorized-custodian-preserves-local"
	localConfig := ipfsConfig(consumerStore)
	localConfig.Identity.RootCID = root
	localEntity, err := NewEntity(localConfig)
	if err != nil {
		t.Fatal(err)
	}
	_, err = localEntity.RequestTransition(ctx, TransitionRequest{
		ID: "local-valid-history-v1", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("origin", "local")
			state.Set("counter", "1")
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	remoteConfig := ipfsConfig(providerStore)
	remoteConfig.Identity.RootCID = root
	remoteEntity, err := NewEntity(remoteConfig)
	if err != nil {
		t.Fatal(err)
	}
	for version := uint64(0); version < 2; version++ {
		value := string(rune('1' + version))
		_, err = remoteEntity.RequestTransition(ctx, TransitionRequest{
			ID: "remote-untrusted-v" + value, ActorID: "owner", Capability: "write", ExpectedVersion: version,
			Operation: testOperation(func(state *MutableState) error {
				state.Set("origin", "remote")
				state.Set("counter", value)
				return nil
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	providerSync, err := NewEntitySync(providerStore, providerHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}
	// The allowlist intentionally contains only the consumer itself. The
	// discovered, correctly signed provider is therefore not an authorized
	// custodian for this RootCID.
	policy, err := NewPeerIDAllowlist(consumerHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	consumerSync, err := NewEntitySyncWithCustodyAuthorizer(
		consumerStore,
		consumerHost,
		testContentRouting{providers: []peer.AddrInfo{{ID: providerHost.ID(), Addrs: providerHost.Addrs()}}},
		policy,
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := consumerSync.SyncEntity(ctx, root); !errors.Is(err, ErrCustodyUnauthorized) {
		t.Fatalf("sync without authorized custodian error=%v, want ErrCustodyUnauthorized", err)
	}
	localManifest, err := consumerStore.EntityManifest(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if localManifest.Version != 1 {
		t.Fatalf("local manifest version=%d after denied recovery, want 1", localManifest.Version)
	}
	records, err := consumerStore.LoadRecords(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Evidence.TransitionID != "local-valid-history-v1" {
		t.Fatalf("local history changed after denied recovery: %+v", records)
	}
	recovered, err := RecoverEntity(ctx, ipfsConfig(consumerStore))
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Snapshot().Version != 1 {
		t.Fatalf("recovered local version=%d after denied recovery, want 1", recovered.Snapshot().Version)
	}
	if got, _ := recovered.Snapshot().Value("origin"); got != "local" {
		t.Fatalf("recovered local origin=%q after denied recovery, want local", got)
	}
}
