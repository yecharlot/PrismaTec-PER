package per

import (
	"testing"

	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

func mustTestMultiaddr(t *testing.T, raw string) ma.Multiaddr {
	t.Helper()
	addr, err := ma.NewMultiaddr(raw)
	if err != nil {
		t.Fatal(err)
	}
	return addr
}

func TestBuildPublicNetworkHostOptions(t *testing.T) {
	relayAddr := mustTestMultiaddr(t, "/ip4/8.8.8.8/tcp/4001")
	relay := peer.AddrInfo{ID: peer.ID("relay-peer"), Addrs: []ma.Multiaddr{relayAddr}}

	options, err := BuildPublicNetworkHostOptions(PublicNetworkHostConfig{
		EnableAutoNATv2:      true,
		EnableHolePunching:   true,
		EnableNATPortMapping: true,
		RelayPeers:           []peer.AddrInfo{relay},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(options) != 5 {
		t.Fatalf("host options count = %d, want 5", len(options))
	}
}

func TestBuildPublicNetworkHostOptionsRejectsInvalidRelays(t *testing.T) {
	tests := []struct {
		name   string
		relays []peer.AddrInfo
	}{
		{name: "missing peer ID", relays: []peer.AddrInfo{{Addrs: []ma.Multiaddr{mustTestMultiaddr(t, "/ip4/8.8.8.8/tcp/4001")}}}},
		{name: "missing address", relays: []peer.AddrInfo{{ID: peer.ID("relay-peer")}}},
		{name: "duplicate peer", relays: []peer.AddrInfo{
			{ID: peer.ID("relay-peer"), Addrs: []ma.Multiaddr{mustTestMultiaddr(t, "/ip4/8.8.8.8/tcp/4001")}},
			{ID: peer.ID("relay-peer"), Addrs: []ma.Multiaddr{mustTestMultiaddr(t, "/ip4/1.1.1.1/tcp/4001")}},
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := BuildPublicNetworkHostOptions(PublicNetworkHostConfig{RelayPeers: test.relays}); err == nil {
				t.Fatal("invalid relay configuration was accepted")
			}
		})
	}
}

func TestBuildPublicNetworkHostOptionsBoundsRelayCandidates(t *testing.T) {
	relayAddr := mustTestMultiaddr(t, "/ip4/8.8.8.8/tcp/4001")
	relays := []peer.AddrInfo{
		{ID: peer.ID("relay-1"), Addrs: []ma.Multiaddr{relayAddr}},
		{ID: peer.ID("relay-2"), Addrs: []ma.Multiaddr{relayAddr}},
		{ID: peer.ID("relay-3"), Addrs: []ma.Multiaddr{relayAddr}},
		{ID: peer.ID("relay-4"), Addrs: []ma.Multiaddr{relayAddr}},
		{ID: peer.ID("relay-5"), Addrs: []ma.Multiaddr{relayAddr}},
	}
	if _, err := BuildPublicNetworkHostOptions(PublicNetworkHostConfig{RelayPeers: relays}); err == nil {
		t.Fatal("more than four static relay candidates were accepted")
	}
}
