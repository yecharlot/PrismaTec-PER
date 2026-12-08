package per

import (
	"context"
	"errors"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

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

	// Only the consumer itself is allowlisted. The discovered, correctly
	// signed provider is not an authorized custodian for this RootCID.
	policy, err := NewPeerIDAllowlist(consumerHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	consumerSync, err := NewEntitySyncWithCustodyAuthorizer(
		consumerStore,
		consumerHost,
		testContentRouting{providers: []peer.AddrInfo{{
			ID:    providerHost.ID(),
			Addrs: providerHost.Addrs(),
		}}},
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

	recoverConfig := ipfsConfig(consumerStore)
	recoverConfig.Identity.RootCID = root
	recovered, err := RecoverEntity(ctx, recoverConfig)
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
