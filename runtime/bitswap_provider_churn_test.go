package per

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestNativeBitswapFetcherFallsBackAfterProviderChurn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	staleHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	clientHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer clientHost.Close()

	staleID := staleHost.ID()
	if err := clientHost.Connect(ctx, peer.AddrInfo{ID: staleID, Addrs: staleHost.Addrs()}); err != nil {
		t.Fatalf("prime stale provider connection: %v", err)
	}
	if err := staleHost.Close(); err != nil {
		t.Fatal(err)
	}

	liveHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer liveHost.Close()
	liveStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer liveStore.Close()
	clientStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer clientStore.Close()

	payload := []byte("native Bitswap survives provider churn")
	contentCID, err := liveStore.PutBlock(ctx, payload)
	if err != nil {
		t.Fatal(err)
	}
	liveEngine, err := NewNativeBitswapEngine(liveHost, liveStore, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := liveEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer liveEngine.Close()

	clientEngine, err := NewNativeBitswapEngine(clientHost, clientStore, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := clientEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer clientEngine.Close()
	if err := clientHost.Connect(ctx, peer.AddrInfo{ID: liveHost.ID(), Addrs: liveHost.Addrs()}); err != nil {
		t.Fatalf("connect live provider: %v", err)
	}

	fetcher, err := NewNativeBitswapFetcher(clientEngine, func(_ context.Context, requestedCID string) (CommunicationCapabilities, error) {
		if requestedCID != contentCID {
			t.Fatalf("probe CID = %s, want %s", requestedCID, contentCID)
		}
		now := time.Now().UTC()
		return CommunicationCapabilities{
			ContentCID:       contentCID,
			ObservedAt:       now,
			ExpiresAt:        now.Add(time.Minute),
			BitswapProviders: []peer.ID{staleID, liveHost.ID()},
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := fetcher.GetBlock(ctx, contentCID)
	if err != nil {
		t.Fatalf("fetcher did not fall back from the stale provider: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("retrieved payload %q, want %q", got, payload)
	}
}
