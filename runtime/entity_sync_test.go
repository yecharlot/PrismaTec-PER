package per

import (
	"context"
	"errors"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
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
