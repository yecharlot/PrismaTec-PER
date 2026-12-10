package per

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	cid "github.com/ipfs/go-cid"
	"time"

	datastore "github.com/ipfs/go-datastore"
	dssync "github.com/ipfs/go-datastore/sync"
	"github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
)


func TestPublicIPFSDHTDatastorePersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "public-ipfs-dht")
	first, err := OpenPublicIPFSDHTDatastore(path)
	if err != nil {
		t.Fatal(err)
	}
	key := datastore.NewKey("/provider-record/test")
	want := []byte("durable provider metadata")
	if err := first.Put(context.Background(), key, want); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second, err := OpenPublicIPFSDHTDatastore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	got, err := second.Get(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("persisted DHT value = %q, want %q", got, want)
	}
}

func TestPublicIPFSBootstrapPeerSelection(t *testing.T) {
	peers, err := publicIPFSBootstrapPeers(PublicIPFSKademliaConfig{UseDefaultBootstrapPeers: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(peers) == 0 {
		t.Fatal("default public IPFS bootstrap peer set is empty")
	}
	for _, info := range peers {
		if info.ID == "" || len(info.Addrs) == 0 {
			t.Fatalf("invalid default bootstrap peer: %+v", info)
		}
	}
	if _, err := publicIPFSBootstrapPeers(PublicIPFSKademliaConfig{
		UseDefaultBootstrapPeers: true,
		BootstrapPeers:           []peer.AddrInfo{{ID: peer.ID("explicit-peer")}},
	}); err == nil {
		t.Fatal("mixed explicit and default bootstrap configuration was accepted")
	}
}

func waitForPublicIPFSRoutingTable(t *testing.T, ctx context.Context, router *PublicIPFSKademliaRouter) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if router.dht.RoutingTable().Size() > 0 {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for public IPFS DHT routing table: %v", ctx.Err())
		case <-ticker.C:
		}
	}
}

// This integration test uses two independent hosts, DHT instances, provider
// stores, and PER block stores. It verifies actual Amino DHT provider records;
// no mock ContentRouting implementation is involved.
func TestPublicIPFSKademliaProviderDiscoveryAcrossHosts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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

	providerStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "provider-blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "consumer-blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()

	providerCID, err := providerStore.PutBlock(ctx, []byte("public Amino DHT provider discovery"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := cid.Decode(providerCID)
	if err != nil {
		t.Fatal(err)
	}

	providerInfo := peer.AddrInfo{ID: providerHost.ID(), Addrs: providerHost.Addrs()}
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
		BootstrapPeers: []peer.AddrInfo{providerInfo}, Mode: dht.ModeServer,
	}, consumerStore)
	if err != nil {
		t.Fatal(err)
	}
	defer consumerRouter.Close()

	if err := consumerRouter.Bootstrap(ctx); err != nil {
		t.Fatalf("bootstrap consumer: %v", err)
	}
	waitForPublicIPFSRoutingTable(t, ctx, consumerRouter)
	waitForPublicIPFSRoutingTable(t, ctx, providerRouter)

	// The public IPFS Amino protocol must be negotiated on the shared host;
	// a private PER DHT prefix is not an acceptable substitute.
	stream, err := consumerHost.NewStream(ctx, providerHost.ID(), protocol.ID("/ipfs/kad/1.0.0"))
	if err != nil {
		t.Fatalf("negotiate standard IPFS Amino DHT protocol: %v", err)
	}
	if stream.Protocol() != protocol.ID("/ipfs/kad/1.0.0") {
		t.Fatalf("negotiated DHT protocol = %q, want /ipfs/kad/1.0.0", stream.Protocol())
	}
	_ = stream.Reset()

	if err := providerRouter.Provide(ctx, key, true); err != nil {
		t.Fatalf("announce public block through Amino DHT: %v", err)
	}

	found := false
	for provider := range consumerRouter.FindProvidersAsync(ctx, key, 4) {
		if provider.ID == providerHost.ID() {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("consumer did not discover the provider through public IPFS Amino DHT")
	}
}
