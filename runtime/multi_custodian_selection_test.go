package per

import (
	"context"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
)

// TestEntitySyncSelectsHighestAuthorizedCustodian verifies that independent,
// authorized custodians advertising different valid versions of the same
// RootCID converge on the highest valid causal head.
func TestEntitySyncSelectsHighestAuthorizedCustodian(t *testing.T) {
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

	providerAHost := newHost()
	providerBHost := newHost()
	consumerHost := newHost()

	providerAStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = providerAStore.Close() })
	providerBStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = providerBStore.Close() })
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = consumerStore.Close() })

	providerAEntity, err := NewEntity(ipfsConfig(providerAStore))
	if err != nil {
		t.Fatal(err)
	}
	root := providerAEntity.Identity().RootCID
	_, err = providerAEntity.RequestTransition(ctx, TransitionRequest{
		ID: "custodian-a-version-1", ActorID: "owner", Capability: "write",
		ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	providerASync, err := NewEntitySync(providerAStore, providerAHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	providerBDiscovery := testContentRouting{providers: []peer.AddrInfo{{
		ID: providerAHost.ID(), Addrs: providerAHost.Addrs(),
	}}}
	providerBPolicy, err := NewPeerIDAllowlist(providerAHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	providerBSync, err := NewEntitySyncWithCustodyAuthorizer(
		providerBStore, providerBHost, providerBDiscovery, providerBPolicy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := providerASync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}
	if manifest, err := providerBSync.SyncEntity(ctx, root); err != nil {
		t.Fatalf("custodian B initial synchronization: %v", err)
	} else if manifest.Version != 1 {
		t.Fatalf("custodian B initial version=%d, want 1", manifest.Version)
	}

	providerBEntity, err := RecoverEntity(ctx, ipfsConfig(providerBStore))
	if err != nil {
		t.Fatal(err)
	}
	_, err = providerBEntity.RequestTransition(ctx, TransitionRequest{
		ID: "custodian-b-version-2", ActorID: "owner", Capability: "write",
		ExpectedVersion: 1,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "2")
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := providerBSync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}

	consumerRouting := testContentRouting{providers: []peer.AddrInfo{
		{ID: providerAHost.ID(), Addrs: providerAHost.Addrs()},
		{ID: providerBHost.ID(), Addrs: providerBHost.Addrs()},
	}}
	consumerPolicy, err := NewPeerIDAllowlist(providerAHost.ID(), providerBHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	consumerSync, err := NewEntitySyncWithCustodyAuthorizer(
		consumerStore, consumerHost, consumerRouting, consumerPolicy,
	)
	if err != nil {
		t.Fatal(err)
	}

	manifest, err := consumerSync.SyncEntity(ctx, root)
	if err != nil {
		t.Fatalf("consumer synchronization from multiple custodians: %v", err)
	}
	if manifest.Version != 2 || manifest.SignerPeerID != providerBHost.ID().String() {
		t.Fatalf("selected manifest=(version %d, signer %s), want version 2 from custodian B",
			manifest.Version, manifest.SignerPeerID)
	}

	recovered, err := RecoverEntity(ctx, ipfsConfig(consumerStore))
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Identity().RootCID != root || recovered.Snapshot().Version != 2 {
		t.Fatalf("recovered identity/version=(%s,%d), want (%s,2)",
			recovered.Identity().RootCID, recovered.Snapshot().Version, root)
	}
	if value, ok := recovered.Snapshot().Value("counter"); !ok || value != "2" {
		t.Fatalf("recovered counter=%q present=%v, want 2", value, ok)
	}
	history := recovered.History()
	if len(history) != 2 ||
		history[0].TransitionID != "custodian-a-version-1" ||
		history[1].TransitionID != "custodian-b-version-2" {
		t.Fatalf("recovered causal history=%v, want A:v1 then B:v2", history)
	}
}
