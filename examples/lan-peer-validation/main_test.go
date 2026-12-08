package main

import (
	"fmt"
	"testing"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
	multiaddr "github.com/multiformats/go-multiaddr"
)

func TestNewDiscoveryStaticPinsExpectedPeer(t *testing.T) {
	provider, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	consumer, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()

	address := fmt.Sprintf("%s/p2p/%s", provider.Addrs()[0], provider.ID())
	info, err := multiaddr.NewMultiaddr(address)
	if err != nil {
		t.Fatal(err)
	}
	discovery, err := newDiscovery(consumer, "static", provider.ID(), info.String())
	if err != nil {
		t.Fatal(err)
	}
	defer discovery.Close()

	peers := discovery.Peers()
	if len(peers) != 1 || peers[0].ID != provider.ID() {
		t.Fatalf("static peers=%v, want exactly provider %s", peers, provider.ID())
	}
}

func TestNewDiscoveryStaticRejectsPeerIDMismatch(t *testing.T) {
	provider, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	consumer, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()
	other, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()

	address := fmt.Sprintf("%s/p2p/%s", provider.Addrs()[0], provider.ID())
	if _, err := newDiscovery(consumer, "static", peer.ID(other.ID()), address); err == nil {
		t.Fatal("expected provider multiaddress PeerID mismatch to be rejected")
	}
}

func TestNewDiscoveryStaticRequiresAddressForConsumer(t *testing.T) {
	consumer, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()
	provider, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()

	if _, err := newDiscovery(consumer, "static", provider.ID(), ""); err == nil {
		t.Fatal("expected static consumer mode without provider address to fail")
	}
}
