package per

import (
	"context"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
)

func testCommunicationCapabilities() CommunicationCapabilities {
	now := time.Now().UTC()
	return CommunicationCapabilities{
		ContentCID: mustContentCIDForTest("per-communication-test"),
		ObservedAt: now,
		ExpiresAt:  now.Add(time.Minute),
	}
}

func mustContentCIDForTest(content string) string {
	cid, err := ContentCID([]byte(content))
	if err != nil {
		panic(err)
	}
	return cid
}

func TestSelectCommunicationTransport(t *testing.T) {
	bitswapPeer := peer.ID("bitswap-provider")
	perPeer := peer.ID("per-provider")

	t.Run("local content wins", func(t *testing.T) {
		capabilities := testCommunicationCapabilities()
		capabilities.BitswapEngineReady = true
		capabilities.PublicBitswapAvailable = true
		capabilities.BitswapProviders = []peer.ID{bitswapPeer}
		if got := SelectCommunicationTransport(capabilities, false, true); got != TransportLocal {
			t.Fatalf("got %q, want %q", got, TransportLocal)
		}
	})

	t.Run("private content never uses public Bitswap", func(t *testing.T) {
		capabilities := testCommunicationCapabilities()
		capabilities.BitswapEngineReady = true
		capabilities.PublicBitswapAvailable = true
		capabilities.BitswapProviders = []peer.ID{bitswapPeer}
		if got := SelectCommunicationTransport(capabilities, true, false); got != TransportUnavailable {
			t.Fatalf("got %q, want %q", got, TransportUnavailable)
		}
		capabilities.PrivatePERProviders = []peer.ID{perPeer}
		if got := SelectCommunicationTransport(capabilities, true, false); got != TransportPERPrivate {
			t.Fatalf("got %q, want %q", got, TransportPERPrivate)
		}
	})

	t.Run("Bitswap preferred when a compatible provider is reachable", func(t *testing.T) {
		capabilities := testCommunicationCapabilities()
		capabilities.BitswapEngineReady = true
		capabilities.PublicBitswapAvailable = true
		capabilities.BitswapProviders = []peer.ID{bitswapPeer}
		capabilities.PERProviders = []peer.ID{perPeer}
		if got := SelectCommunicationTransport(capabilities, false, false); got != TransportBitswap {
			t.Fatalf("got %q, want %q", got, TransportBitswap)
		}
	})

	t.Run("PER peer is fallback", func(t *testing.T) {
		capabilities := testCommunicationCapabilities()
		capabilities.PERProviders = []peer.ID{perPeer}
		if got := SelectCommunicationTransport(capabilities, false, false); got != TransportPERPeer {
			t.Fatalf("got %q, want %q", got, TransportPERPeer)
		}
	})

	t.Run("expired observations are not trusted", func(t *testing.T) {
		capabilities := testCommunicationCapabilities()
		capabilities.ExpiresAt = time.Now().Add(-time.Second)
		capabilities.BitswapEngineReady = true
		capabilities.PublicBitswapAvailable = true
		capabilities.BitswapProviders = []peer.ID{bitswapPeer}
		if got := SelectCommunicationTransport(capabilities, false, false); got != TransportUnavailable {
			t.Fatalf("got %q, want %q", got, TransportUnavailable)
		}
	})
}

func TestValidateCommunicationCapabilities(t *testing.T) {
	capabilities := testCommunicationCapabilities()
	if err := ValidateCommunicationCapabilities(capabilities); err != nil {
		t.Fatalf("valid capability snapshot rejected: %v", err)
	}
	capabilities.BitswapEngineReady = true
	capabilities.PublicBitswapAvailable = true
	if err := ValidateCommunicationCapabilities(capabilities); err == nil {
		t.Fatal("Bitswap availability without a compatible provider was accepted")
	}
}


func TestProbePeerProtocolUsesNegotiatedStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	server, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	supported := protocol.ID("/ipfs/bitswap/1.2.0")
	unsupported := protocol.ID("/ipfs/bitswap/1.1.0")
	server.SetStreamHandler(supported, func(stream network.Stream) {
		_ = stream.Reset()
	})

	if err := client.Connect(ctx, peer.AddrInfo{ID: server.ID(), Addrs: server.Addrs()}); err != nil {
		t.Fatal(err)
	}
	if !probePeerProtocol(ctx, client, server.ID(), supported) {
		t.Fatal("expected actual negotiation to recognize registered Bitswap 1.2.0 handler")
	}
	if probePeerProtocol(ctx, client, server.ID(), unsupported) {
		t.Fatal("unregistered Bitswap 1.1.0 protocol was reported as supported")
	}
}


func TestNativeBitswapCapabilityRequiresNegotiatedProvider(t *testing.T) {
	capabilities := testCommunicationCapabilities()
	capabilities.BitswapProviders = []peer.ID{peer.ID("negotiated-bitswap-peer")}
	capabilities = enableNativeBitswapCapability(capabilities)
	if !capabilities.BitswapEngineReady || !capabilities.PublicBitswapAvailable {
		t.Fatal("freshly negotiated provider should enable native Bitswap")
	}
	if err := ValidateCommunicationCapabilities(capabilities); err != nil {
		t.Fatalf("valid native Bitswap capability rejected: %v", err)
	}

	capabilities.BitswapProviders = nil
	capabilities = enableNativeBitswapCapability(capabilities)
	if !capabilities.BitswapEngineReady || capabilities.PublicBitswapAvailable {
		t.Fatal("Bitswap must remain unavailable without a negotiated provider")
	}
	if got := SelectCommunicationTransport(capabilities, false, false); got == TransportBitswap {
		t.Fatal("Bitswap selected without a negotiated provider")
	}
}
