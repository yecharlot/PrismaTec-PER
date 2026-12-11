package per

import (
	"context"
	"errors"
	"testing"
	"time"

	datastore "github.com/ipfs/go-datastore"
	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
)

// TestEntitySyncRecoversMissingDependencyFromAlternateAuthorizedCustodian
// exercises block-level failover after the first custodian has already
// advertised a valid manifest but has lost one immutable dependency.
func TestEntitySyncRecoversMissingDependencyFromAlternateAuthorizedCustodian(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	newHost := func() host.Host {
		h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Close() })
		return h
	}

	// Use three independent transport identities and three independent Pebble
	// stores. A is the preferred provider; B is the alternate custodian.
	providerAHost := newHost()
	providerBHost := newHost()
	consumerHost := newHost()

	openStore := func() *IPFSStore {
		store, err := OpenIPFSStore(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = store.Close() })
		return store
	}
	providerAStore := openStore()
	providerBStore := openStore()
	consumerStore := openStore()

	root := RootCID("root:alternate-custodian-block-failover")
	newCustodyTestEntity(t, ctx, providerAStore, root, "failover-v1", "1", 1)
	providerAEntityConfig := ipfsConfig(providerAStore)
	providerAEntityConfig.Identity.RootCID = root
	providerAEntity, err := RecoverEntity(ctx, providerAEntityConfig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := providerAEntity.RequestTransition(ctx, TransitionRequest{
		ID: "failover-v2", ActorID: "owner", Capability: "write", ExpectedVersion: 1,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "2")
			return nil
		}),
	}); err != nil {
		t.Fatal(err)
	}

	providerASync, err := NewEntitySync(providerAStore, providerAHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	if err := providerASync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}

	allowA, err := NewPeerIDAllowlist(providerAHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	providerBDiscovery := testContentRouting{providers: []peer.AddrInfo{{
		ID: providerAHost.ID(), Addrs: providerAHost.Addrs(),
	}}}
	providerBSync, err := NewEntitySyncWithCustodyAuthorizer(
		providerBStore, providerBHost, providerBDiscovery, allowA,
	)
	if err != nil {
		t.Fatal(err)
	}
	if manifest, err := providerBSync.SyncEntity(ctx, root); err != nil {
		t.Fatalf("alternate custodian initial replication: %v", err)
	} else if manifest.Version != 2 {
		t.Fatalf("alternate custodian version=%d, want 2", manifest.Version)
	}
	if err := providerBSync.ProvideEntity(ctx, root); err != nil {
		t.Fatalf("alternate custodian publication: %v", err)
	}

	// Remove only the oldest outbox block from A. Its signed head manifest and
	// newer blocks remain readable, so manifest discovery succeeds but a full
	// DAG transfer from A alone cannot complete.
	commits, err := providerAStore.loadCommits(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 {
		t.Fatalf("provider A commits=%d, want 2", len(commits))
	}
	missingCID := commits[len(commits)-1].OutboxCID
	if err := providerAStore.db.Delete(ctx, blockKey(missingCID)); err != nil {
		t.Fatalf("simulate loss of old outbox block on provider A: %v", err)
	}
	if err := providerAStore.db.Delete(ctx, pinKey(missingCID)); err != nil {
		t.Fatalf("remove stale pin for lost block: %v", err)
	}
	if _, err := providerAStore.GetBlock(ctx, missingCID); !errors.Is(err, datastore.ErrNotFound) {
		t.Fatalf("provider A missing block lookup error=%v, want datastore.ErrNotFound", err)
	}
	if _, err := providerBStore.GetBlock(ctx, missingCID); err != nil {
		t.Fatalf("alternate custodian does not retain fallback block: %v", err)
	}

	// Return A first so the consumer encounters the incomplete replica before
	// the complete authorized alternate. Both custodians sign the same head.
	consumerDiscovery := testContentRouting{providers: []peer.AddrInfo{
		{ID: providerAHost.ID(), Addrs: providerAHost.Addrs()},
		{ID: providerBHost.ID(), Addrs: providerBHost.Addrs()},
	}}
	allowBoth, err := NewPeerIDAllowlist(providerAHost.ID(), providerBHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	consumerSync, err := NewEntitySyncWithCustodyAuthorizer(
		consumerStore, consumerHost, consumerDiscovery, allowBoth,
	)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := consumerSync.SyncEntity(ctx, root)
	if err != nil {
		t.Fatalf("sync should recover missing DAG dependency from alternate custodian: %v", err)
	}
	if manifest.RootCID != root || manifest.Version != 2 {
		t.Fatalf("recovered manifest=(%s,%d), want (%s,2)", manifest.RootCID, manifest.Version, root)
	}
	if manifest.SignerPeerID != providerAHost.ID().String() && manifest.SignerPeerID != providerBHost.ID().String() {
		t.Fatalf("manifest signer %q is not one of the authorized custodians", manifest.SignerPeerID)
	}

	recoveryConfig := ipfsConfig(consumerStore)
	recoveryConfig.Identity.RootCID = root
	recovered, err := RecoverEntity(ctx, recoveryConfig)
	if err != nil {
		t.Fatalf("recover entity after block-level failover: %v", err)
	}
	if recovered.Identity().RootCID != root || recovered.Snapshot().Version != 2 {
		t.Fatalf("recovered identity/version=(%s,%d), want (%s,2)",
			recovered.Identity().RootCID, recovered.Snapshot().Version, root)
	}
	if value, ok := recovered.Snapshot().Value("counter"); !ok || value != "2" {
		t.Fatalf("recovered counter=%q present=%v, want 2", value, ok)
	}
	history := recovered.History()
	if len(history) != 2 || history[0].TransitionID != "failover-v1" || history[1].TransitionID != "failover-v2" {
		t.Fatalf("recovered history=%v, want v1 then v2", history)
	}
}
