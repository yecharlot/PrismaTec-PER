package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	cidlib "github.com/ipfs/go-cid"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
	libp2p "github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	contentCID := flag.String("cid", "", "raw CIDv1 announced by node A")
	providerAddress := flag.String("provider-address", "", "node A multiaddress ending in /p2p/<peer-id>")
	dataDir := flag.String("data-dir", filepath.Join(".per-node-verifier", "data"), "independent verifier datastore directory")
	timeout := flag.Duration("timeout", 2*time.Minute, "maximum provider discovery and transfer duration")
	flag.Parse()
	if *contentCID == "" || *providerAddress == "" || *timeout <= 0 {
		return fmt.Errorf("usage: per-node-verify --cid <CID> --provider-address <multiaddr> [--data-dir path] [--timeout 2m]")
	}
	decodedCID, err := cidlib.Decode(*contentCID)
	if err != nil || decodedCID.Version() != 1 || decodedCID.Type() != cidlib.Raw {
		return fmt.Errorf("expected a raw CIDv1: %q", *contentCID)
	}
	address, err := ma.NewMultiaddr(*providerAddress)
	if err != nil {
		return fmt.Errorf("parse provider multiaddress: %w", err)
	}
	provider, err := peer.AddrInfoFromP2pAddr(address)
	if err != nil {
		return fmt.Errorf("provider address must end in /p2p/<peer-id>: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()

	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		return fmt.Errorf("create independent verifier data directory: %w", err)
	}
	store, err := per.OpenIPFSStore(filepath.Join(*dataDir, "blocks"))
	if err != nil {
		return fmt.Errorf("open verifier block store: %w", err)
	}
	defer store.Close()
	dhtStore, err := per.OpenPublicIPFSDHTDatastore(filepath.Join(*dataDir, "dht"))
	if err != nil {
		return fmt.Errorf("open verifier DHT store: %w", err)
	}
	defer dhtStore.Close()

	h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/0.0.0.0/tcp/0", "/ip4/0.0.0.0/udp/0/quic-v1"))
	if err != nil {
		return fmt.Errorf("create independent verifier libp2p host: %w", err)
	}
	defer h.Close()
	engine, err := per.NewNativeBitswapEngine(h, store, 2)
	if err != nil {
		return fmt.Errorf("create verifier Bitswap engine: %w", err)
	}
	if err := engine.Start(); err != nil {
		return fmt.Errorf("start verifier Bitswap engine: %w", err)
	}
	defer engine.Close()

	router, err := per.NewPublicIPFSKademliaRouter(ctx, per.PublicIPFSKademliaConfig{
		Host: h, Datastore: dhtStore, UseDefaultBootstrapPeers: true, Mode: dht.ModeAutoServer,
	}, store)
	if err != nil {
		return fmt.Errorf("create verifier public Amino DHT: %w", err)
	}
	defer router.Close()
	if err := router.BootstrapAndWait(ctx); err != nil {
		return fmt.Errorf("verifier DHT bootstrap: %w", err)
	}

	log.Printf("PER_VERIFY_NODE_START peer=%s", h.ID())
	log.Printf("PER_VERIFY_TARGET cid=%s provider=%s", decodedCID, provider.ID)
	for _, addr := range h.Addrs() {
		log.Printf("PER_VERIFY_ADDRESS %s/p2p/%s", addr, h.ID())
	}
	if exists, err := store.HasBlock(ctx, decodedCID.String()); err != nil {
		return fmt.Errorf("check verifier's initial block state: %w", err)
	} else if exists {
		return fmt.Errorf("test invalid: verifier already has CID %s; use a fresh --data-dir", decodedCID)
	}
	log.Printf("PER_VERIFY_LOCAL_COPY=ABSENT")

	found := false
	for info := range router.FindProvidersAsync(ctx, decodedCID, 20) {
		if info.ID == provider.ID {
			found = true
			log.Printf("PER_VERIFY_DHT_PROVIDER_FOUND peer=%s", info.ID)
			break
		}
	}
	if !found {
		return fmt.Errorf("provider %s was not discovered through the public Amino DHT before timeout", provider.ID)
	}

	if err := h.Connect(ctx, *provider); err != nil {
		return fmt.Errorf("dial node A at supplied multiaddress: %w", err)
	}
	log.Printf("PER_VERIFY_PEER_CONNECTED peer=%s", provider.ID)
	content, err := engine.GetBlock(ctx, provider.ID, decodedCID.String())
	if err != nil {
		return fmt.Errorf("Bitswap retrieval from node A: %w", err)
	}
	actualCID, err := per.ContentCID(content)
	if err != nil || actualCID != decodedCID.String() {
		return fmt.Errorf("retrieved content failed CID verification: got %q, want %q", actualCID, decodedCID)
	}
	log.Printf("PER_VERIFY_BITSWAP_RECEIVED bytes=%d cid=%s", len(content), actualCID)

	storedCID, err := store.PutBlock(ctx, content)
	if err != nil {
		return fmt.Errorf("persist verified remote block locally: %w", err)
	}
	if storedCID != decodedCID.String() {
		return fmt.Errorf("local persistence CID mismatch: got %q, want %q", storedCID, decodedCID)
	}
	verified, err := store.GetBlock(ctx, storedCID)
	if err != nil {
		return fmt.Errorf("verify locally persisted block: %w", err)
	}
	if len(verified) != len(content) {
		return fmt.Errorf("locally persisted block length mismatch: got %d, want %d", len(verified), len(content))
	}
	log.Printf("PER_VERIFY_SUCCESS source=%s transport=BITSWAP dht=PUBLIC_AMINO cid=%s bytes=%d local_copy_before=ABSENT local_copy_after=VERIFIED", provider.ID, storedCID, len(verified))
	return nil
}
