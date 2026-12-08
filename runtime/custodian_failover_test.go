package per

import (
	"context"
	"errors"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

func newCustodyTestHost(t *testing.T) peer.AddrInfo {
	t.Helper()
	h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	return peer.AddrInfo{ID: h.ID(), Addrs: h.Addrs()}
}

func newCustodyTestEntity(t *testing.T, ctx context.Context, store *IPFSStore, root RootCID, transitionID, value string, version uint64) {
	t.Helper()
	cfg := ipfsConfig(store)
	if root != "" {
		cfg.Identity.RootCID = root
	}
	entity, err := NewEntity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = entity.RequestTransition(ctx, TransitionRequest{
		ID: transitionID, ActorID: "owner", Capability: "write", ExpectedVersion: version - 1,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", value)
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEntitySyncUsesAvailableAuthorizedCustodianWhenPreferredPeerIsOffline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	providerAHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	providerBHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = providerAHost.Close() })
	t.Cleanup(func() { _ = providerBHost.Close() })
	t.Cleanup(func() { _ = consumerHost.Close() })

	providerAStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	providerBStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = providerAStore.Close() })
	t.Cleanup(func() { _ = providerBStore.Close() })
	t.Cleanup(func() { _ = consumerStore.Close() })

	root := RootCID("root:custodian-offline-failover")
	newCustodyTestEntity(t, ctx, providerAStore, root, "provider-a-v1", "1", 1)

	providerASync, err := NewEntitySync(providerAStore, providerAHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	providerBPolicy, err := NewPeerIDAllowlist(providerAHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	providerBSync, err := NewEntitySyncWithCustodyAuthorizer(
		providerBStore, providerBHost,
		testContentRouting{providers: []peer.AddrInfo{{ID: providerAHost.ID(), Addrs: providerAHost.Addrs()}}},
		providerBPolicy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := providerASync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}
	if manifest, err := providerBSync.SyncEntity(ctx, root); err != nil {
		t.Fatalf("secondary custodian initial sync: %v", err)
	} else if manifest.Version != 1 {
		t.Fatalf("secondary custodian version=%d, want 1", manifest.Version)
	}

	recoveredB, err := RecoverEntity(ctx, ipfsConfig(providerBStore))
	if err != nil {
		t.Fatal(err)
	}
	_, err = recoveredB.RequestTransition(ctx, TransitionRequest{
		ID: "provider-b-v2", ActorID: "owner", Capability: "write", ExpectedVersion: 1,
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

	preferred := peer.AddrInfo{ID: providerAHost.ID(), Addrs: providerAHost.Addrs()}
	alternate := peer.AddrInfo{ID: providerBHost.ID(), Addrs: providerBHost.Addrs()}
	if err := providerAHost.Close(); err != nil {
		t.Fatal(err)
	}
	policy, err := NewPeerIDAllowlist(providerAHost.ID(), providerBHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	consumerSync, err := NewEntitySyncWithCustodyAuthorizer(
		consumerStore, consumerHost,
		testContentRouting{providers: []peer.AddrInfo{preferred, alternate}},
		policy,
	)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := consumerSync.SyncEntity(ctx, root)
	if err != nil {
		t.Fatalf("sync should fail over to available authorized custodian: %v", err)
	}
	if manifest.Version != 2 || manifest.SignerPeerID != providerBHost.ID().String() {
		t.Fatalf("selected manifest=(version %d, signer %s), want version 2 from provider B",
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
	if len(history) != 2 || history[0].Evidence.TransitionID != "provider-a-v1" ||
		history[1].Evidence.TransitionID != "provider-b-v2" {
		t.Fatalf("recovered history=%v, want provider A v1 then provider B v2", history)
	}
}

func TestEntitySyncRejectsEqualVersionCustodianEquivocation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	providerAHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	providerBHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = providerAHost.Close() })
	t.Cleanup(func() { _ = providerBHost.Close() })
	t.Cleanup(func() { _ = consumerHost.Close() })

	providerAStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	providerBStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = providerAStore.Close() })
	t.Cleanup(func() { _ = providerBStore.Close() })
	t.Cleanup(func() { _ = consumerStore.Close() })

	const root RootCID = "root:equal-version-equivocation"
	newCustodyTestEntity(t, ctx, providerAStore, root, "provider-a-genesis", "A", 1)
	newCustodyTestEntity(t, ctx, providerBStore, root, "provider-b-genesis", "B", 1)

	providerASync, err := NewEntitySync(providerAStore, providerAHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	providerBSync, err := NewEntitySync(providerBStore, providerBHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	if err := providerASync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}
	if err := providerBSync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}

	policy, err := NewPeerIDAllowlist(providerAHost.ID(), providerBHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	consumerSync, err := NewEntitySyncWithCustodyAuthorizer(
		consumerStore, consumerHost,
		testContentRouting{providers: []peer.AddrInfo{
			{ID: providerAHost.ID(), Addrs: providerAHost.Addrs()},
			{ID: providerBHost.ID(), Addrs: providerBHost.Addrs()},
		}},
		policy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := consumerSync.SyncEntity(ctx, root); !errors.Is(err, ErrCorruptRecord) {
		t.Fatalf("equivocation error=%v, want ErrCorruptRecord", err)
	}
	if _, err := RecoverEntity(ctx, ipfsConfig(consumerStore)); !errors.Is(err, ErrRecoveryUnavailable) {
		// An entity head must not become visible when same-version custodians
		// advertise different valid signed heads.
		t.Fatalf("unexpected local recovery result after equivocation: %v", err)
	}
}
