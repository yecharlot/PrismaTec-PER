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
)

// This end-to-end test proves the native PER path:
// public Amino provider lookup -> authenticated libp2p connection ->
// Bitswap 1.2.0 negotiation -> CID-verified block retrieval.
func TestPublicIPFSDiscoveryToNativeBitswapFetch(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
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

	payload := []byte("PER public IPFS DHT to native Bitswap end-to-end")
	contentCID, err := providerStore.PutBlock(ctx, payload)
	if err != nil {
		t.Fatal(err)
	}
	key, err := cid.Decode(contentCID)
	if err != nil {
		t.Fatal(err)
	}

	providerEngine, err := NewNativeBitswapEngine(providerHost, providerStore, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := providerEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer providerEngine.Close()
	consumerEngine, err := NewNativeBitswapEngine(consumerHost, consumerStore, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := consumerEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer consumerEngine.Close()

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
		t.Fatalf("bootstrap consumer DHT: %v", err)
	}
	waitForPublicIPFSRoutingTable(t, ctx, consumerRouter)
	waitForPublicIPFSRoutingTable(t, ctx, providerRouter)
	if err := providerRouter.Provide(ctx, key, true); err != nil {
		t.Fatalf("publish public provider record: %v", err)
	}

	intelligence, err := NewCommunicationIntelligence(consumerHost, consumerRouter)
	if err != nil {
		t.Fatal(err)
	}
	fetcher, err := NewNativeBitswapFetcher(consumerEngine, intelligence.ProbePublicCID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := fetcher.GetBlock(ctx, contentCID)
	if err != nil {
		t.Fatalf("fetch through public IPFS discovery and native Bitswap: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("retrieved payload %q, want %q", got, payload)
	}
}
