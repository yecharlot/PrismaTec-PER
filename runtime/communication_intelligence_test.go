package per

import (
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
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
	capabilities.BitswapEngineReady = true
	capabilities.PublicBitswapAvailable = true
	if err := ValidateCommunicationCapabilities(capabilities); err == nil {
		t.Fatal("Bitswap availability without a compatible provider was accepted")
	}
}
