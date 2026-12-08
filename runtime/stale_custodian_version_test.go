package per

import (
	"context"
	"errors"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestEntitySyncRejectsAuthorizedCustodianDowngradeAndPreservesLocalHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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

	const root RootCID = "root:stale-authorized-custodian"
	newCustodyTestEntity(t, ctx, providerStore, root, "provider-v1", "1", 1)

	providerSync, err := NewEntitySync(providerStore, providerHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}

	policy, err := NewPeerIDAllowlist(providerHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	routing := testContentRouting{providers: []peer.AddrInfo{{
		ID: providerHost.ID(), Addrs: providerHost.Addrs(),
	}}}
	consumerSync, err := NewEntitySyncWithCustodyAuthorizer(consumerStore, consumerHost, routing, policy)
	if err != nil {
		t.Fatal(err)
	}
	if manifest, err := consumerSync.SyncEntity(ctx, root); err != nil {
		t.Fatalf("initial synchronization of v1: %v", err)
	} else if manifest.Version != 1 {
		t.Fatalf("initial synchronized version=%d, want 1", manifest.Version)
	}

	consumerConfig := ipfsConfig(consumerStore)
	consumerConfig.Identity.RootCID = root
	localEntity, err := RecoverEntity(ctx, consumerConfig)
	if err != nil {
		t.Fatal(err)
	}
	_, err = localEntity.RequestTransition(ctx, TransitionRequest{
		ID: "consumer-local-v2", ActorID: "owner", Capability: "write", ExpectedVersion: 1,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "2")
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	// The provider remains authorized but advertises only its older v1 history.
	if _, err := consumerSync.SyncEntity(ctx, root); !errors.Is(err, ErrStaleVersion) {
		t.Fatalf("sync from stale authorized custodian error=%v, want ErrStaleVersion", err)
	}

	manifest, err := consumerStore.EntityManifest(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Version != 2 {
		t.Fatalf("local manifest version=%d after stale sync, want 2", manifest.Version)
	}

	records, err := consumerStore.LoadRecords(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 ||
		records[0].Evidence.TransitionID != "provider-v1" ||
		records[1].Evidence.TransitionID != "consumer-local-v2" {
		t.Fatalf("local history changed after stale sync: %+v", records)
	}

	recovered, err := RecoverEntity(ctx, consumerConfig)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Snapshot().Version != 2 {
		t.Fatalf("recovered version=%d after stale sync, want 2", recovered.Snapshot().Version)
	}
	if got, _ := recovered.Snapshot().Value("counter"); got != "2" {
		t.Fatalf("recovered counter=%q after stale sync, want 2", got)
	}
}
