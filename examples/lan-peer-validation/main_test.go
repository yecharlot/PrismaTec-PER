package main

import (
	"flag"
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


func TestNetworkAssistFlagsParseRelayPeerAndBuildOptions(t *testing.T) {
	relay, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Close()

	relayAddress := fmt.Sprintf("%s/p2p/%s", relay.Addrs()[0], relay.ID())
	flags := flag.NewFlagSet("network-assist", flag.ContinueOnError)
	var config networkAssistFlags
	config.register(flags)
	if err := flags.Parse([]string{
		"--autonat-v2",
		"--hole-punching",
		"--nat-port-mapping",
		"--relay-peer", relayAddress,
	}); err != nil {
		t.Fatal(err)
	}
	options, err := config.options()
	if err != nil {
		t.Fatal(err)
	}
	if len(options) != 5 {
		t.Fatalf("network assistance options=%d, want 5", len(options))
	}
}

func TestNetworkAssistFlagsRejectMalformedRelayPeer(t *testing.T) {
	flags := flag.NewFlagSet("network-assist", flag.ContinueOnError)
	var config networkAssistFlags
	config.register(flags)
	if err := flags.Parse([]string{"--relay-peer", "/ip4/127.0.0.1/tcp/4001"}); err == nil {
		t.Fatal("relay address without a PeerID was accepted")
	}
}

func TestNetworkAssistFlagsRejectDuplicateRelayPeers(t *testing.T) {
	relay, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Close()

	relayAddress := fmt.Sprintf("%s/p2p/%s", relay.Addrs()[0], relay.ID())
	flags := flag.NewFlagSet("network-assist", flag.ContinueOnError)
	var config networkAssistFlags
	config.register(flags)
	if err := flags.Parse([]string{"--relay-peer", relayAddress, "--relay-peer", relayAddress}); err != nil {
		t.Fatal(err)
	}
	if _, err := config.options(); err == nil {
		t.Fatal("duplicate relay peer was accepted")
	}
}


func TestNetworkAssistOptionsCreateLibp2pHost(t *testing.T) {
	options, err := (networkAssistFlags{
		autoNATv2:    true,
		holePunching: true,
	}).options()
	if err != nil {
		t.Fatal(err)
	}
	hostOptions := append([]libp2p.Option{
		libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"),
	}, options...)
	h, err := libp2p.New(hostOptions...)
	if err != nil {
		t.Fatalf("create host with AutoNAT v2 and hole punching: %v", err)
	}
	if err := h.Close(); err != nil {
		t.Fatalf("close host: %v", err)
	}
}
