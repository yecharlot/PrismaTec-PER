package per

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cid "github.com/ipfs/go-cid"
	datastore "github.com/ipfs/go-datastore"
	dssync "github.com/ipfs/go-datastore/sync"
	"github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/peerstore"
	ma "github.com/multiformats/go-multiaddr"
	manet "github.com/multiformats/go-multiaddr/net"
)

// TestPublicIPFSInternetSmoke is an opt-in, real-network acceptance probe.
// It is skipped during ordinary local/CI test runs unless both environment
// variables identify an independently operated public provider and its CID.
// The provider must already publish that CID in the public Amino DHT and serve
// it over standard Bitswap 1.2.0. The consumer runs on the test runner's
// independent network path; loopback addresses are explicitly rejected.
func TestPublicIPFSInternetSmoke(t *testing.T) {
	providerAddress := strings.TrimSpace(os.Getenv("PER_PUBLIC_IPFS_TEST_PROVIDER"))
	contentCID := strings.TrimSpace(os.Getenv("PER_PUBLIC_IPFS_TEST_CID"))
	if providerAddress == "" || contentCID == "" {
		t.Skip("set PER_PUBLIC_IPFS_TEST_PROVIDER and PER_PUBLIC_IPFS_TEST_CID to run the live public-network smoke test")
	}

	key, err := cid.Decode(contentCID)
	if err != nil || !isSupportedPublicIPFSCID(key) {
		t.Fatalf("test CID must be a supported CIDv1/raw public block: %q", contentCID)
	}
	multiaddr, err := ma.NewMultiaddr(providerAddress)
	if err != nil {
		t.Fatalf("parse provider multiaddress: %v", err)
	}
	addr, err := peer.AddrInfoFromP2pAddr(multiaddr)
	if err != nil {
		t.Fatalf("provider multiaddress must end with /p2p/<PeerID>: %v", err)
	}
	if addr.ID == "" || len(addr.Addrs) == 0 {
		t.Fatal("provider multiaddress must include a PeerID and at least one dial address")
	}
	publicAddressFound := false
	for _, candidate := range addr.Addrs {
		if manet.IsPublicAddr(candidate) {
			publicAddressFound = true
			break
		}
	}
	if !publicAddressFound {
		t.Fatalf("provider must advertise a globally routable address; private/loopback-only address rejected: %s", providerAddress)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	// Enable libp2p NAT assistance. Optional operator-supplied Circuit Relay v2
	// peers allow AutoRelay to reserve relay addresses for NAT-restricted nodes.
	hostConfig := PublicNetworkHostConfig{
		EnableAutoNATv2:      true,
		EnableHolePunching:   true,
		EnableNATPortMapping: true,
	}
	for _, raw := range strings.Split(os.Getenv("PER_PUBLIC_IPFS_RELAY_PEERS"), ";") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		relay, parseErr := peer.AddrInfoFromString(raw)
		if parseErr != nil {
			t.Fatalf("parse configured Circuit Relay v2 peer %q: %v", raw, parseErr)
		}
		hostConfig.RelayPeers = append(hostConfig.RelayPeers, *relay)
	}
	hostOptions, err := BuildPublicNetworkHostOptions(hostConfig)
	if err != nil {
		t.Fatalf("build public-network host options: %v", err)
	}
	h, err := libp2p.New(hostOptions...)
	if err != nil {
		t.Fatalf("create libp2p consumer host: %v", err)
	}
	defer h.Close()
	h.Peerstore().AddAddrs(addr.ID, addr.Addrs, peerstore.PermanentAddrTTL)

	store, err := OpenIPFSStore(filepath.Join(t.TempDir(), "consumer-blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	router, err := NewPublicIPFSKademliaRouter(ctx, PublicIPFSKademliaConfig{
		Host: h, Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
		UseDefaultBootstrapPeers: true, Mode: dht.ModeClient,
	}, store)
	if err != nil {
		t.Fatalf("create public Amino DHT router: %v", err)
	}
	defer router.Close()
	if err := router.BootstrapAndWait(ctx); err != nil {
		t.Fatalf("bootstrap public Amino DHT and wait for a validated routing peer: %v", err)
	}

	lookupCtx, lookupCancel := context.WithTimeout(ctx, 90*time.Second)
	discovered := false
	for provider := range router.FindProvidersAsync(lookupCtx, key, 32) {
		if provider.ID == addr.ID {
			discovered = true
			break
		}
	}
	lookupCancel()
	if !discovered {
		t.Fatalf("provider %s was not discovered through public Amino DHT for %s", addr.ID, contentCID)
	}

	engine, err := NewNativeBitswapEngine(h, store, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Start(); err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	started := time.Now()
	// Free WebSocket hosts may need a cold start after inactivity. Retry only
	// transient transport failures within a strict overall budget; every
	// successful response is still CID-verified by the native engine below.
	fetchCtx, fetchCancel := context.WithTimeout(ctx, 150*time.Second)
	defer fetchCancel()
	var payload []byte
	var fetchErr error
	for attempt := 1; attempt <= 8; attempt++ {
		payload, fetchErr = engine.GetBlock(fetchCtx, addr.ID, contentCID)
		if fetchErr == nil {
			break
		}
		if fetchCtx.Err() != nil {
			break
		}
		t.Logf("Bitswap provider attempt %d/8 failed; retrying for possible cold start: %v", attempt, fetchErr)
		select {
		case <-fetchCtx.Done():
			attempt = 8
		case <-time.After(5 * time.Second):
		}
	}
	if fetchErr != nil {
		t.Fatalf("native Bitswap fetch from independently operated provider %s failed after retries: %v", addr.ID, fetchErr)
	}
	actualCID, err := ContentCID(payload)
	if err != nil || actualCID != contentCID {
		t.Fatalf("retrieved payload failed CID verification: actual=%q expected=%q err=%v", actualCID, contentCID, err)
	}
	if len(payload) == 0 {
		t.Fatal("provider returned an empty payload")
	}
	t.Logf("PUBLIC_IPFS_SMOKE_RESULT peer=%s cid=%s bytes=%d elapsed=%s network_path=public_amino_dht+native_bitswap",
		addr.ID, contentCID, len(payload), time.Since(started))
}
