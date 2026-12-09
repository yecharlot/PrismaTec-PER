package per

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
)

type stubPublicBitswap struct {
	content []byte
	err     error
	calls   int
}

func (s *stubPublicBitswap) GetBlock(_ context.Context, _ string) ([]byte, error) {
	s.calls++
	return append([]byte(nil), s.content...), s.err
}

func TestAdaptiveFetcherUsesBitswapOnlyWhenReady(t *testing.T) {
	ctx := context.Background()
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	payload := []byte("adaptive-bitswap-block")
	contentCID, err := ContentCID(payload)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	capabilities := CommunicationCapabilities{
		ContentCID: contentCID, ObservedAt: now, ExpiresAt: now.Add(time.Minute),
		BitswapEngineReady: true, PublicBitswapAvailable: true,
		BitswapProviders: []peer.ID{peer.ID("provider")},
	}
	bitswap := &stubPublicBitswap{content: payload}
	fetcher, err := NewAdaptivePublicBlockFetcher(
		store, bitswap, &PeerBlockExchange{},
		func(context.Context, string) (CommunicationCapabilities, error) { return capabilities, nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	got, transport, err := fetcher.GetPublicBlock(ctx, contentCID)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) || transport != TransportBitswap || bitswap.calls != 1 {
		t.Fatalf("unexpected Bitswap result: transport=%q calls=%d content=%q", transport, bitswap.calls, got)
	}
	// The next read must be served by PER's durable local store.
	_, transport, err = fetcher.GetPublicBlock(ctx, contentCID)
	if err != nil || transport != TransportLocal || bitswap.calls != 1 {
		t.Fatalf("local durable block was not preferred: transport=%q calls=%d err=%v", transport, bitswap.calls, err)
	}
}

func TestAdaptiveFetcherNeverUsesPublicTransportForPrivateCID(t *testing.T) {
	ctx := context.Background()
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	root := RootCID("adaptive-private-root")
	contentCID, err := store.PutPrivateBlock(ctx, root, "private", []byte("ciphertext"))
	if err != nil {
		t.Fatal(err)
	}
	bitswap := &stubPublicBitswap{content: []byte("ciphertext")}
	fetcher, err := NewAdaptivePublicBlockFetcher(
		store, bitswap, &PeerBlockExchange{},
		func(context.Context, string) (CommunicationCapabilities, error) {
			return CommunicationCapabilities{}, errors.New("must not probe private content")
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = fetcher.GetPublicBlock(ctx, contentCID)
	if !errors.Is(err, ErrPrivateBlockRequired) {
		t.Fatalf("expected private-content denial, got %v", err)
	}
	if bitswap.calls != 0 {
		t.Fatalf("public Bitswap was called for private CID %d times", bitswap.calls)
	}
}
