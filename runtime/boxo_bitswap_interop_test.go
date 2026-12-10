package per

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"time"

	boxobitswap "github.com/ipfs/boxo/bitswap"
	boxoblockstore "github.com/ipfs/boxo/blockstore"
	"github.com/ipfs/boxo/bitswap/network/bsnet"
	blocks "github.com/ipfs/go-block-format"
	cid "github.com/ipfs/go-cid"
	datastore "github.com/ipfs/go-datastore"
	dssync "github.com/ipfs/go-datastore/sync"
	"github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/peer"
)

// This test uses Boxo's independent Bitswap implementation as the provider.
// PER discovers it through the public Amino DHT and retrieves the block with
// the first-party native client. No PER Bitswap server runs on the provider.
func TestNativePERBitswapClientFetchesFromBoxoProvider(t *testing.T) {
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

	providerStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "provider-per-blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "consumer-per-blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()

	payload := []byte("independent Boxo Bitswap provider interoperability")
	contentCID, err := providerStore.PutBlock(ctx, payload)
	if err != nil {
		t.Fatal(err)
	}
	key, err := cid.Decode(contentCID)
	if err != nil {
		t.Fatal(err)
	}
	block, err := blocks.NewBlockWithCid(payload, key)
	if err != nil {
		t.Fatal(err)
	}
	boxoDS := dssync.MutexWrap(datastore.NewMapDatastore())
	boxoStore := boxoblockstore.NewBlockstore(boxoDS)
	if err := boxoStore.Put(ctx, block); err != nil {
		t.Fatal(err)
	}

	providerRouter, err := NewPublicIPFSKademliaRouter(ctx, PublicIPFSKademliaConfig{
		Host: providerHost, Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
		Mode:           dht.ModeServer,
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

	boxoExchange := boxobitswap.New(ctx, bsnet.NewFromIpfsHost(providerHost), providerRouter, boxoStore)
	defer boxoExchange.Close()

	consumerEngine, err := NewNativeBitswapEngine(consumerHost, consumerStore, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := consumerEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer consumerEngine.Close()

	if err := consumerRouter.Bootstrap(ctx); err != nil {
		t.Fatalf("bootstrap consumer DHT: %v", err)
	}
	waitForPublicIPFSRoutingTable(t, ctx, consumerRouter)
	waitForPublicIPFSRoutingTable(t, ctx, providerRouter)
	if err := providerRouter.Provide(ctx, key, true); err != nil {
		t.Fatalf("announce public CID: %v", err)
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
		t.Fatalf("native PER client could not fetch from Boxo Bitswap: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("retrieved payload %q, want %q", got, payload)
	}
}

func TestBoxoBitswapClientFetchesFromNativePERProvider(t *testing.T) {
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

	providerStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "provider-per-blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "consumer-per-blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()

	payload := []byte("independent Boxo Bitswap client interoperability")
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

	providerRouter, err := NewPublicIPFSKademliaRouter(ctx, PublicIPFSKademliaConfig{
		Host: providerHost, Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
		Mode:           dht.ModeServer,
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

	boxoDS := dssync.MutexWrap(datastore.NewMapDatastore())
	boxoStore := boxoblockstore.NewBlockstore(boxoDS)
	boxoExchange := boxobitswap.New(ctx, bsnet.NewFromIpfsHost(consumerHost), consumerRouter, boxoStore)
	defer boxoExchange.Close()

	if err := consumerRouter.Bootstrap(ctx); err != nil {
		t.Fatalf("bootstrap consumer DHT: %v", err)
	}
	waitForPublicIPFSRoutingTable(t, ctx, consumerRouter)
	waitForPublicIPFSRoutingTable(t, ctx, providerRouter)
	if err := providerRouter.Provide(ctx, key, true); err != nil {
		t.Fatalf("announce public CID: %v", err)
	}

	got, err := boxoExchange.GetBlock(ctx, key)
	if err != nil {
		t.Fatalf("Boxo Bitswap client could not fetch from native PER provider: %v", err)
	}
	if !bytes.Equal(got.RawData(), payload) {
		t.Fatalf("retrieved payload %q, want %q", got.RawData(), payload)
	}
}
