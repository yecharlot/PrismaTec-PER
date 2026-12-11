package per

import (
	"context"
	"errors"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestEntitySyncEnforcesRootScopedCustodyPolicy(t *testing.T) {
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

	const (
		authorizedRoot   RootCID = "root:scoped-authorized"
		unauthorizedRoot RootCID = "root:scoped-unauthorized"
	)
	for _, root := range []RootCID{authorizedRoot, unauthorizedRoot} {
		config := ipfsConfig(providerStore)
		config.Identity.RootCID = root
		entity, err := NewEntity(config)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entity.RequestTransition(ctx, TransitionRequest{
			ID: "genesis-" + string(root), ActorID: "owner", Capability: "write", ExpectedVersion: 0,
			Operation: testOperation(func(state *MutableState) error {
				state.Set("root", string(root))
				return nil
			}),
		}); err != nil {
			t.Fatal(err)
		}
	}

	providerSync, err := NewEntitySync(providerStore, providerHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range []RootCID{authorizedRoot, unauthorizedRoot} {
		if err := providerSync.ProvideEntity(ctx, root); err != nil {
			t.Fatalf("provide %s: %v", root, err)
		}
	}

	policy, err := NewRootScopedCustodyAllowlist(map[RootCID][]peer.ID{
		authorizedRoot: {providerHost.ID()},
	})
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

	if manifest, err := consumerSync.SyncEntity(ctx, authorizedRoot); err != nil {
		t.Fatalf("authorized RootCID synchronization failed: %v", err)
	} else if manifest.RootCID != authorizedRoot || manifest.Version != 1 {
		t.Fatalf("unexpected authorized manifest: %+v", manifest)
	}

	if _, err := consumerSync.SyncEntity(ctx, unauthorizedRoot); !errors.Is(err, ErrCustodyUnauthorized) {
		t.Fatalf("cross-RootCID custody request error=%v, want ErrCustodyUnauthorized", err)
	}
	if _, err := consumerStore.EntityManifest(ctx, unauthorizedRoot); !errors.Is(err, ErrRecoveryUnavailable) && err == nil {
		t.Fatal("unauthorized RootCID was unexpectedly installed")
	}
}
