package per

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	datastore "github.com/ipfs/go-datastore"
	dssync "github.com/ipfs/go-datastore/sync"
	"github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/peer"
)

// The provider's PER-specific block-exchange handler is removed after publish.
// Successful recovery therefore proves EntitySync used public Amino discovery
// and native Bitswap, while manifest authority and atomic DAG installation stay
// under PER's existing custody and validation rules.
func TestEntitySyncRecoversCompleteDAGThroughNativePublicBitswap(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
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

	providerStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "provider-store"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "consumer-store"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()

	providerEngine, err := NewNativeBitswapEngine(providerHost, providerStore, 8)
	if err != nil {
		t.Fatal(err)
	}
	if err := providerEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer providerEngine.Close()

	providerRouter, err := NewPublicIPFSKademliaRouter(ctx, PublicIPFSKademliaConfig{
		Host: providerHost, Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
		Mode: dht.ModeServer,
	}, providerStore)
	if err != nil {
		t.Fatal(err)
	}
	defer providerRouter.Close()
	consumerRouter, err := NewPublicIPFSKademliaRouter(ctx, PublicIPFSKademliaConfig{
		Host: consumerHost, Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
		BootstrapPeers: []peer.AddrInfo{{ID: providerHost.ID(), Addrs: providerHost.Addrs()}},
		Mode:           dht.ModeServer,
	}, consumerStore)
	if err != nil {
		t.Fatal(err)
	}
	defer consumerRouter.Close()

	if err := consumerRouter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	waitForPublicIPFSRoutingTable(t, ctx, consumerRouter)
	waitForPublicIPFSRoutingTable(t, ctx, providerRouter)

	root := RootCID("root:entity-sync-native-public-bitswap")
	providerConfig := ipfsConfig(providerStore)
	providerConfig.Identity.RootCID = root
	providerEntity, err := NewEntity(providerConfig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := providerEntity.RequestTransition(ctx, TransitionRequest{
		ID: "native-bitswap-version-1", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	}); err != nil {
		t.Fatal(err)
	}
	providerSync, err := NewEntitySync(providerStore, providerHost, providerRouter)
	if err != nil {
		t.Fatal(err)
	}
	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatalf("publish entity DAG: %v", err)
	}
	// Remove the PER block-exchange protocol: only Bitswap can serve DAG blocks.
	providerHost.RemoveStreamHandler(blockExchangeProtocol)

	consumerEngine, err := NewNativeBitswapEngine(consumerHost, consumerStore, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer consumerEngine.Close()
	authorizer, err := NewPeerIDAllowlist(providerHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	consumerSync, err := NewEntitySyncWithNativeBitswap(consumerStore, consumerHost, consumerRouter, authorizer, consumerEngine)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := consumerSync.SyncEntity(ctx, root)
	if err != nil {
		t.Fatalf("recover entity DAG through native Bitswap: %v", err)
	}
	if manifest.Version != 1 {
		t.Fatalf("recovered manifest version=%d, want 1", manifest.Version)
	}
	records, err := consumerStore.LoadRecords(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Evidence.TransitionID != "native-bitswap-version-1" {
		t.Fatalf("recovered records=%+v", records)
	}
	if got := records[0].Snapshot.Data()["counter"]; got != "1" {
		t.Fatalf("recovered counter=%q, want 1", got)
	}
}
