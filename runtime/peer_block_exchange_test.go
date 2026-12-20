package per

import (
	"bytes"
	"context"
	"testing"
	"time"

	cid "github.com/ipfs/go-cid"
	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/peerstore"
)

type testContentRouting struct {
	providers []peer.AddrInfo
}

func (r testContentRouting) Provide(context.Context, cid.Cid, bool) error {
	return nil
}

func (r testContentRouting) FindProvidersAsync(ctx context.Context, _ cid.Cid, _ int) <-chan peer.AddrInfo {
	out := make(chan peer.AddrInfo, len(r.providers))
	for _, provider := range r.providers {
		select {
		case out <- provider:
		case <-ctx.Done():
			close(out)
			return out
		}
	}
	close(out)
	return out
}

func TestPeerBlockExchangeFetchesAndVerifiesRemoteBlock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	providerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerHost.Close()

	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerHost.Close()

	providerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()

	expected := []byte("PER immutable content addressed block")
	contentCID, err := providerStore.PutBlock(ctx, expected)
	if err != nil {
		t.Fatal(err)
	}

	_, err = NewPeerBlockExchange(providerStore, providerHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	providers := testContentRouting{providers: []peer.AddrInfo{{
		ID:    providerHost.ID(),
		Addrs: providerHost.Addrs(),
	}}}
	consumer, err := NewPeerBlockExchange(consumerStore, consumerHost, providers)
	if err != nil {
		t.Fatal(err)
	}

	actual, err := consumer.FetchBlock(ctx, contentCID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual, expected) {
		t.Fatalf("fetched block mismatch: got %q, want %q", actual, expected)
	}
	present, err := consumerStore.HasBlock(ctx, contentCID)
	if err != nil {
		t.Fatal(err)
	}
	if !present {
		t.Fatal("verified block was not persisted locally")
	}
}

func TestPeerBlockExchangeFetchesFromExplicitPeerWithoutProviderDiscovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	providerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerHost.Close()
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerHost.Close()

	providerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()

	expected := []byte("PER direct peer transfer without DHT provider records")
	contentCID, err := providerStore.PutBlock(ctx, expected)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewPeerBlockExchange(providerStore, providerHost, testContentRouting{}); err != nil {
		t.Fatal(err)
	}
	consumer, err := NewPeerBlockExchange(consumerStore, consumerHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	consumerHost.Peerstore().AddAddrs(providerHost.ID(), providerHost.Addrs(), peerstore.PermanentAddrTTL)

	actual, err := consumer.FetchBlockFromPeer(ctx, providerHost.ID(), contentCID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual, expected) {
		t.Fatalf("got %q, want %q", actual, expected)
	}
	present, err := consumerStore.HasBlock(ctx, contentCID)
	if err != nil {
		t.Fatal(err)
	}
	if !present {
		t.Fatal("directly fetched block was not persisted")
	}
}

func TestPeerBlockExchangeRejectsInvalidCID(t *testing.T) {
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	h, err := libp2p.New()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()

	exchange, err := NewPeerBlockExchange(store, h, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exchange.FetchBlock(context.Background(), "not-a-cid"); err == nil {
		t.Fatal("expected invalid CID to be rejected")
	}
}
