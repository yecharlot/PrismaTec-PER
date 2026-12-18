package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
	datastore "github.com/ipfs/go-datastore"
	libp2p "github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	libcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peerstore"
	ma "github.com/multiformats/go-multiaddr"
)

const probePayload = "PrismaTec PER local laptop node connectivity probe."

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	seed := strings.TrimSpace(os.Getenv("PER_PROVIDER_IDENTITY_SEED"))
	if seed == "" {
		return errors.New("PER_PROVIDER_IDENTITY_SEED is required; run scripts/run-local-per-node.sh to create a persistent local identity")
	}
	sum := sha256.Sum256([]byte(seed))
	identity, err := libcrypto.UnmarshalEd25519PrivateKey(ed25519.NewKeyFromSeed(sum[:]))
	if err != nil {
		return fmt.Errorf("derive stable PER PeerID: %w", err)
	}

	dataDir := strings.TrimSpace(os.Getenv("PER_PROVIDER_DATA_DIR"))
	if dataDir == "" {
		dataDir = filepath.Join(".per-node", "data")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}

	relayPeers, err := parseRelayPeers(os.Getenv("PER_PROVIDER_RELAY_PEERS"))
	if err != nil {
		return err
	}
	hostOptions, err := per.BuildPublicNetworkHostOptions(per.PublicNetworkHostConfig{
		EnableAutoNATv2: true, EnableHolePunching: true, EnableNATPortMapping: true,
		RelayPeers: relayPeers,
	})
	if err != nil {
		return fmt.Errorf("configure network assistance: %w", err)
	}

	listenAddresses := []string{
		"/ip4/0.0.0.0/tcp/0",
		"/ip4/0.0.0.0/udp/0/quic-v1",
	}
	options := []libp2p.Option{
		libp2p.Identity(identity),
		libp2p.ListenAddrStrings(listenAddresses...),
	}
	options = append(options, hostOptions...)
	h, err := libp2p.New(options...)
	if err != nil {
		return fmt.Errorf("create local PER libp2p host: %w", err)
	}
	defer h.Close()

	store, err := per.OpenIPFSStore(filepath.Join(dataDir, "blocks"))
	if err != nil {
		return fmt.Errorf("open persistent PER block store: %w", err)
	}
	defer store.Close()

	dhtStore, err := per.OpenPublicIPFSDHTDatastore(filepath.Join(dataDir, "dht"))
	if err != nil {
		return fmt.Errorf("open persistent public Amino DHT store: %w", err)
	}
	defer dhtStore.Close()

	discovery, err := per.NewPeerDiscovery(h)
	if err != nil {
		return fmt.Errorf("start PER LAN discovery: %w", err)
	}
	defer discovery.Close()

	engine, err := per.NewNativeBitswapEngine(h, store, 2)
	if err != nil {
		return fmt.Errorf("create Bitswap engine: %w", err)
	}
	if err := engine.Start(); err != nil {
		return fmt.Errorf("start Bitswap engine: %w", err)
	}
	defer engine.Close()

	router, err := per.NewPublicIPFSKademliaRouter(ctx, per.PublicIPFSKademliaConfig{
		Host: h, Datastore: dhtStore, UseDefaultBootstrapPeers: true, Mode: dht.ModeAutoServer,
	}, store)
	if err != nil {
		return fmt.Errorf("create public IPFS Amino DHT router: %w", err)
	}
	defer router.Close()

	cid, err := store.PutBlock(ctx, []byte(probePayload))
	if err != nil {
		return fmt.Errorf("persist local connectivity probe: %w", err)
	}

	log.Printf("PER_LOCAL_NODE_START peer=%s data_dir=%s bitswap_concurrency=2", h.ID(), dataDir)
	for _, addr := range h.Addrs() {
		log.Printf("PER_LOCAL_NODE_ADDRESS %s/p2p/%s", addr, h.ID())
	}
	log.Printf("PER_LOCAL_NODE_STORAGE=PEBBLE DHT=PUBLIC_AMINO MODE=AUTO_SERVER LAN_DISCOVERY=MDNS")
	if len(relayPeers) == 0 {
		log.Printf("PER_LOCAL_NODE_RELAY=not_configured; direct connectivity depends on NAT/firewall")
	} else {
		log.Printf("PER_LOCAL_NODE_RELAY_CANDIDATES=%d", len(relayPeers))
	}

	retry := time.NewTicker(20 * time.Second)
	defer retry.Stop()
	reprovide := time.NewTicker(12 * time.Hour)
	defer reprovide.Stop()
	announced := false
	for {
		if !announced {
			announceCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
			err := router.BootstrapAndWait(announceCtx)
			if err == nil {
				err = router.Provide(announceCtx, mustCID(cid), true)
			}
			cancel()
			if err != nil {
				log.Printf("PER_LOCAL_NODE_DHT_PENDING error=%v", err)
			} else {
				announced = true
				log.Printf("PER_LOCAL_NODE_DHT_READY peer=%s cid=%s routing_peers=%d", h.ID(), cid, router.RoutingTableSize())
			}
		}

		select {
		case <-ctx.Done():
			log.Printf("PER_LOCAL_NODE_STOP peer=%s", h.ID())
			return nil
		case <-retry.C:
		case <-reprovide.C:
			if announced {
				announceCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
				err := router.Provide(announceCtx, mustCID(cid), true)
				cancel()
				if err != nil {
					log.Printf("PER_LOCAL_NODE_REPROVIDE_FAILED error=%v", err)
				} else {
					log.Printf("PER_LOCAL_NODE_REPROVIDE_OK cid=%s", cid)
				}
			}
		}
	}
}

func mustCID(value string) cid.Cid {
	decoded, err := cid.Decode(value)
	if err != nil {
		panic(err)
	}
	return decoded
}

func parsePort(value string) (int, error) {
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("invalid port %q", value)
	}
	return port, nil
}

var _ datastore.Batching = (datastore.Batching)(nil)
