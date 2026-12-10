package per

import (
	"bufio"
	"context"
	"io"
	"path/filepath"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
)

func TestNativeBitswapBoundsConcurrentOutboundStreams(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	serverHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer serverHost.Close()
	clientHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer clientHost.Close()

	serverStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "bounded-server"))
	if err != nil {
		t.Fatal(err)
	}
	defer serverStore.Close()
	clientStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "bounded-client"))
	if err != nil {
		t.Fatal(err)
	}
	defer clientStore.Close()
	contentCID, err := serverStore.PutBlock(ctx, []byte("bounded outbound request"))
	if err != nil {
		t.Fatal(err)
	}

	requestSeen := make(chan struct{}, 2)
	serverHost.SetStreamHandler(protocol.ID(bitswapProtocolV12), func(stream network.Stream) {
		defer stream.Close()
		reader := bufio.NewReader(stream)
		if _, readErr := ReadBitswapFrame(reader, reader); readErr != nil {
			return
		}
		requestSeen <- struct{}{}
		_, _ = io.Copy(io.Discard, reader)
	})
	engine, err := NewNativeBitswapEngine(clientHost, clientStore, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Start(); err != nil {
		t.Fatal(err)
	}
	if err := clientHost.Connect(ctx, peer.AddrInfo{ID: serverHost.ID(), Addrs: serverHost.Addrs()}); err != nil {
		t.Fatal(err)
	}

	fetchDone := make(chan error, 2)
	go func() {
		_, fetchErr := engine.GetBlock(ctx, serverHost.ID(), contentCID)
		fetchDone <- fetchErr
	}()
	select {
	case <-requestSeen:
	case <-ctx.Done():
		t.Fatal("first outbound request did not reach the peer")
	}

	go func() {
		_, fetchErr := engine.GetBlock(ctx, serverHost.ID(), contentCID)
		fetchDone <- fetchErr
	}()
	select {
	case <-requestSeen:
		t.Fatal("second outbound request bypassed the one-stream limit")
	case <-time.After(150 * time.Millisecond):
	}

	if err := engine.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		select {
		case fetchErr := <-fetchDone:
			if fetchErr == nil {
				t.Fatal("expected canceled outbound request")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("outbound request did not stop after engine shutdown")
		}
	}
}
