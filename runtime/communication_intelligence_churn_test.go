package per

import (
	"context"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

// A DHT provider record can outlive the peer that advertised it. Discovery
// must remain distinct from reachability and must never mark this peer as a
// usable Bitswap provider after it has disappeared.
func TestProbePublicCIDRejectsStaleProviderAfterPeerChurn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	provider, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	providerInfo := peer.AddrInfo{ID: provider.ID(), Addrs: provider.Addrs()}
	if err := provider.Close(); err != nil {
		t.Fatal(err)
	}

	contentCID := mustContentCIDForTest("stale provider record after churn")
	routing := &testPublicContentRouter{providers: []peer.AddrInfo{providerInfo}}
	intelligence, err := NewCommunicationIntelligence(client, routing)
	if err != nil {
		t.Fatal(err)
	}
	capabilities, err := intelligence.ProbePublicCID(ctx, contentCID)
	if err != nil {
		t.Fatal(err)
	}
	if capabilities.IPFSProviderRecords != 1 {
		t.Fatalf("provider records = %d, want 1", capabilities.IPFSProviderRecords)
	}
	if capabilities.ReachableProviders != 0 || capabilities.GlobalExchange {
		t.Fatalf("stale provider was treated as reachable: %+v", capabilities)
	}
	if capabilities.PublicBitswapAvailable || len(capabilities.BitswapProviders) != 0 {
		t.Fatalf("stale provider was selected for Bitswap: %+v", capabilities)
	}
}
