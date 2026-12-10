package per

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestNativeBitswapEngineExchangesPublicBlock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	serverHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer serverHost.Close()
	clientHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer clientHost.Close()

	serverStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "server-store"))
	if err != nil { t.Fatal(err) }
	defer serverStore.Close()
	clientStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "client-store"))
	if err != nil { t.Fatal(err) }
	defer clientStore.Close()

	payload := []byte("PER public immutable block over standard Bitswap")
	contentCID, err := serverStore.PutBlock(ctx, payload)
	if err != nil { t.Fatal(err) }
	serverEngine, err := NewNativeBitswapEngine(serverHost, serverStore, 4)
	if err != nil { t.Fatal(err) }
	if err := serverEngine.Start(); err != nil { t.Fatal(err) }
	defer serverEngine.Close()
	clientEngine, err := NewNativeBitswapEngine(clientHost, clientStore, 4)
	if err != nil { t.Fatal(err) }
	if err := clientEngine.Start(); err != nil { t.Fatal(err) }
	defer clientEngine.Close()

	if err := clientHost.Connect(ctx, peer.AddrInfo{ID: serverHost.ID(), Addrs: serverHost.Addrs()}); err != nil {
		t.Fatal(err)
	}
	got, err := clientEngine.GetBlock(ctx, serverHost.ID(), contentCID)
	if err != nil { t.Fatal(err) }
	if string(got) != string(payload) { t.Fatalf("received %q, want %q", got, payload) }
}

func TestNativeBitswapDoesNotExposePrivateBlocks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	serverHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer serverHost.Close()
	clientHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer clientHost.Close()

	serverStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "private-server"))
	if err != nil { t.Fatal(err) }
	defer serverStore.Close()
	clientStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "private-client"))
	if err != nil { t.Fatal(err) }
	defer clientStore.Close()

	secret := []byte("never announce this private entity block")
	contentCID, err := serverStore.PutPrivateBlock(ctx, RootCID("root:private-test"), "entity/private", secret)
	if err != nil { t.Fatal(err) }
	serverEngine, err := NewNativeBitswapEngine(serverHost, serverStore, 2)
	if err != nil { t.Fatal(err) }
	if err := serverEngine.Start(); err != nil { t.Fatal(err) }
	defer serverEngine.Close()
	clientEngine, err := NewNativeBitswapEngine(clientHost, clientStore, 2)
	if err != nil { t.Fatal(err) }
	if err := clientEngine.Start(); err != nil { t.Fatal(err) }
	defer clientEngine.Close()
	if err := clientHost.Connect(ctx, peer.AddrInfo{ID: serverHost.ID(), Addrs: serverHost.Addrs()}); err != nil {
		t.Fatal(err)
	}
	if _, err := clientEngine.GetBlock(ctx, serverHost.ID(), contentCID); err == nil {
		t.Fatal("private block was returned through public Bitswap")
	}
	if _, err := clientStore.GetBlock(ctx, contentCID); !errors.Is(err, ErrCorruptRecord) {
		// The block must not have been persisted in the requesting node.
		if err == nil { t.Fatal("private block was persisted by public Bitswap") }
	}
}
