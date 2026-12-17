package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	cid "github.com/ipfs/go-cid"
	datastore "github.com/ipfs/go-datastore"
	libp2p "github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	libcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peerstore"
	ma "github.com/multiformats/go-multiaddr"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const (
	defaultPayload = "PrismaTec PER public-network connectivity probe. Synthetic, non-sensitive content."
	reprovideEvery = 12 * time.Hour
	// DHT Bootstrap starts routing-table refresh asynchronously. Retry provider
	// publication promptly while peers are being discovered; a two-minute
	// delay unnecessarily prolonged the first successful announcement.
	retryEvery = 15 * time.Second
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	identitySeed := strings.TrimSpace(os.Getenv("PER_PROVIDER_IDENTITY_SEED"))
	if identitySeed == "" {
		return errors.New("PER_PROVIDER_IDENTITY_SEED is required; configure it as a deployment secret")
	}
	identity, err := identityFromSeed(identitySeed)
	if err != nil {
		return fmt.Errorf("derive stable provider identity: %w", err)
	}

	hostname := strings.TrimSpace(os.Getenv("PER_PROVIDER_PUBLIC_HOST"))
	if hostname == "" {
		hostname = strings.TrimSpace(os.Getenv("RENDER_EXTERNAL_HOSTNAME"))
	}
	if hostname == "" || strings.Contains(hostname, "/") || strings.Contains(hostname, ":") {
		return errors.New("PER_PROVIDER_PUBLIC_HOST (or RENDER_EXTERNAL_HOSTNAME) is missing or invalid")
	}
	publicAddress, err := ma.NewMultiaddr(fmt.Sprintf("/dns4/%s/tcp/443/wss", hostname))
	if err != nil {
		return fmt.Errorf("build public WebSocket multiaddress: %w", err)
	}

	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "10000"
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return fmt.Errorf("invalid PORT %q", port)
	}
	listenAddress := fmt.Sprintf("/ip4/0.0.0.0/tcp/%d/ws", portNumber)

	h, err := libp2p.New(
		libp2p.Identity(identity),
		libp2p.ListenAddrStrings(listenAddress),
		libp2p.AddrsFactory(func([]ma.Multiaddr) []ma.Multiaddr {
			return []ma.Multiaddr{publicAddress}
		}),
	)
	if err != nil {
		return fmt.Errorf("create PER provider libp2p host: %w", err)
	}
	defer h.Close()
	h.Peerstore().AddAddrs(h.ID(), []ma.Multiaddr{publicAddress}, peerstore.PermanentAddrTTL)

	dataDir := strings.TrimSpace(os.Getenv("PER_PROVIDER_DATA_DIR"))
	if dataDir == "" {
		dataDir = filepath.Join(os.TempDir(), "per-public-ipfs-provider")
	}
	storageEndpoint := strings.TrimSpace(os.Getenv("PER_PROVIDER_STORAGE_ENDPOINT"))
	storageToken := strings.TrimSpace(os.Getenv("PER_PROVIDER_STORAGE_TOKEN"))
	if (storageEndpoint == "") != (storageToken == "") {
		return errors.New("PER_PROVIDER_STORAGE_ENDPOINT and PER_PROVIDER_STORAGE_TOKEN must be configured together")
	}

	var store *per.IPFSStore
	var dhtStore datastore.Batching
	if storageEndpoint != "" {
		blockDatastore, err := per.NewCloudflareDatastore(storageEndpoint, storageToken, "blocks")
		if err != nil {
			return fmt.Errorf("configure Cloudflare Durable Object block store: %w", err)
		}
		store, err = per.OpenIPFSStoreWithDatastore(ctx, blockDatastore)
		if err != nil {
			return fmt.Errorf("open PER block store on Cloudflare Durable Object: %w", err)
		}
		dhtStore, err = per.NewCloudflareDatastore(storageEndpoint, storageToken, "dht")
		if err != nil {
			_ = store.Close()
			return fmt.Errorf("configure Cloudflare Durable Object DHT store: %w", err)
		}
	} else {
		if err := os.MkdirAll(dataDir, 0o700); err != nil {
			return fmt.Errorf("create provider data directory: %w", err)
		}
		store, err = per.OpenIPFSStore(filepath.Join(dataDir, "blocks"))
		if err != nil {
			return fmt.Errorf("open PER public block store: %w", err)
		}
		dhtStore, err = per.OpenPublicIPFSDHTDatastore(filepath.Join(dataDir, "dht"))
		if err != nil {
			_ = store.Close()
			return fmt.Errorf("open public Amino DHT datastore: %w", err)
		}
	}
	defer store.Close()
	defer dhtStore.Close()

	payload := os.Getenv("PER_PROVIDER_PAYLOAD")
	if payload == "" {
		payload = defaultPayload
	}
	if len(payload) > 64*1024 {
		return errors.New("PER_PROVIDER_PAYLOAD exceeds the 64 KiB test-provider limit")
	}
	contentCID, err := store.PutBlock(ctx, []byte(payload))
	if err != nil {
		return fmt.Errorf("store synthetic public test block: %w", err)
	}

	controlPort := strings.TrimSpace(os.Getenv("PER_PROVIDER_CONTROL_PORT"))
	if controlPort == "" {
		controlPort = "8080"
	}
	controlPortNumber, err := strconv.Atoi(controlPort)
	if err != nil || controlPortNumber < 1 || controlPortNumber > 65535 {
		return fmt.Errorf("invalid PER_PROVIDER_CONTROL_PORT %q", controlPort)
	}
	if err := startProviderControlServer(ctx, net.JoinHostPort("0.0.0.0", strconv.Itoa(controlPortNumber)), h.ID().String(), contentCID); err != nil {
		return fmt.Errorf("start provider control server: %w", err)
	}

	router, err := per.NewPublicIPFSKademliaRouter(ctx, per.PublicIPFSKademliaConfig{
		Host: h, Datastore: dhtStore, UseDefaultBootstrapPeers: true, Mode: dht.ModeServer,
	}, store)
	if err != nil {
		return fmt.Errorf("create public Amino DHT router: %w", err)
	}
	defer router.Close()

	engine, err := per.NewNativeBitswapEngine(h, store, 8)
	if err != nil {
		return fmt.Errorf("create native Bitswap engine: %w", err)
	}
	if err := engine.Start(); err != nil {
		return fmt.Errorf("start native Bitswap engine: %w", err)
	}
	defer engine.Close()

	providerAddress := publicAddress.Encapsulate(ma.StringCast("/p2p/" + h.ID().String()))
	log.Printf("PER_PUBLIC_IPFS_PROVIDER_START peer=%s listen=%s advertised=%s cid=%s", h.ID(), listenAddress, providerAddress, contentCID)

	// Container filesystems may be ephemeral. The identity is derived from a stable
	// externally managed secret; this synthetic public probe block is recreated on
	// each start and re-announced after each restart.
	announce := func() (bool, error) {
		announceCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		if err := router.BootstrapAndWait(announceCtx); err != nil {
			return false, fmt.Errorf("wait for public Amino DHT routing readiness: %w", err)
		}
		routingPeers := router.RoutingTableSize()
		log.Printf("PER_PUBLIC_IPFS_PROVIDER_DHT_READY peer=%s routing_table_peers=%d", h.ID(), routingPeers)
		if err := router.Provide(announceCtx, mustCID(contentCID), true); err != nil {
			// go-libp2p-kad-dht may finish its closest-peer lookup at the inner
			// deadline, publish to the peers it found, and still return
			// context.DeadlineExceeded. The library reserves only a short final
			// window for those writes, so the outer context can expire while
			// the partial provider announcements are finishing. A validated
			// routing table makes this a partial attempt, not a clean success.
			if errors.Is(err, context.DeadlineExceeded) && routingPeers > 0 {
				return true, nil
			}
			return false, fmt.Errorf("announce public test block: %w", err)
		}
		return false, nil
	}

	ticker := time.NewTicker(reprovideEvery)
	defer ticker.Stop()
	retry := time.NewTicker(retryEvery)
	defer retry.Stop()
	announced := false
	for {
		if !announced {
			partial, err := announce()
			if err != nil {
				log.Printf("PER_PUBLIC_IPFS_PROVIDER_ANNOUNCE_RETRY peer=%s cid=%s error=%v", h.ID(), contentCID, err)
			} else {
				announced = true
				if partial {
					log.Printf("PER_PUBLIC_IPFS_PROVIDER_ANNOUNCE_PARTIAL peer=%s multiaddr=%s cid=%s routing_table_peers=%d reprovide_interval=%s", h.ID(), providerAddress, contentCID, router.RoutingTableSize(), reprovideEvery)
				} else {
					log.Printf("PER_PUBLIC_IPFS_PROVIDER_READY peer=%s multiaddr=%s cid=%s payload_bytes=%d reprovide_interval=%s", h.ID(), providerAddress, contentCID, len(payload), reprovideEvery)
				}
			}
		}
		select {
		case <-ctx.Done():
			log.Printf("PER_PUBLIC_IPFS_PROVIDER_STOP peer=%s", h.ID())
			return nil
		case <-retry.C:
			// Retry until the first successful publication. Once published,
			// the slower reprovide interval controls provider-record renewal.
		case <-ticker.C:
			if announced {
				partial, err := announce()
				if err != nil {
					log.Printf("PER_PUBLIC_IPFS_PROVIDER_REPROVIDE_FAILED peer=%s cid=%s error=%v", h.ID(), contentCID, err)
				} else if partial {
					log.Printf("PER_PUBLIC_IPFS_PROVIDER_REPROVIDE_PARTIAL peer=%s cid=%s routing_table_peers=%d", h.ID(), contentCID, router.RoutingTableSize())
				} else {
					log.Printf("PER_PUBLIC_IPFS_PROVIDER_REPROVIDE_OK peer=%s cid=%s", h.ID(), contentCID)
				}
			}
		}
	}
}

func identityFromSeed(seed string) (libcrypto.PrivKey, error) {
	sum := sha256.Sum256([]byte(seed))
	privateKey := ed25519.NewKeyFromSeed(sum[:])
	return libcrypto.UnmarshalEd25519PrivateKey(privateKey)
}

func mustCID(value string) cid.Cid {
	decoded, err := cid.Decode(value)
	if err != nil {
		panic(err)
	}
	return decoded
}
