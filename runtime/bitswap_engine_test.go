package per

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"
	"time"

	cid "github.com/ipfs/go-cid"
	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
)

func TestNativeBitswapEngineExchangesPublicBlock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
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

	serverStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "server-store"))
	if err != nil {
		t.Fatal(err)
	}
	defer serverStore.Close()
	clientStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "client-store"))
	if err != nil {
		t.Fatal(err)
	}
	defer clientStore.Close()

	payload := []byte("PER public immutable block over standard Bitswap")
	contentCID, err := serverStore.PutBlock(ctx, payload)
	if err != nil {
		t.Fatal(err)
	}
	serverEngine, err := NewNativeBitswapEngine(serverHost, serverStore, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := serverEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer serverEngine.Close()
	clientEngine, err := NewNativeBitswapEngine(clientHost, clientStore, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := clientEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer clientEngine.Close()

	if err := clientHost.Connect(ctx, peer.AddrInfo{ID: serverHost.ID(), Addrs: serverHost.Addrs()}); err != nil {
		t.Fatal(err)
	}
	got, err := clientEngine.GetBlock(ctx, serverHost.ID(), contentCID)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("received %q, want %q", got, payload)
	}
}

func TestNativeBitswapDoesNotExposePrivateBlocks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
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

	serverStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "private-server"))
	if err != nil {
		t.Fatal(err)
	}
	defer serverStore.Close()
	clientStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "private-client"))
	if err != nil {
		t.Fatal(err)
	}
	defer clientStore.Close()

	secret := []byte("never announce this private entity block")
	contentCID, err := serverStore.PutPrivateBlock(ctx, RootCID("root:private-test"), "entity/private", secret)
	if err != nil {
		t.Fatal(err)
	}
	serverEngine, err := NewNativeBitswapEngine(serverHost, serverStore, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := serverEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer serverEngine.Close()
	clientEngine, err := NewNativeBitswapEngine(clientHost, clientStore, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := clientEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer clientEngine.Close()
	if err := clientHost.Connect(ctx, peer.AddrInfo{ID: serverHost.ID(), Addrs: serverHost.Addrs()}); err != nil {
		t.Fatal(err)
	}
	if _, err := clientEngine.GetBlock(ctx, serverHost.ID(), contentCID); err == nil {
		t.Fatal("private block was returned through public Bitswap")
	}
	if _, err := clientStore.GetBlock(ctx, contentCID); !errors.Is(err, ErrCorruptRecord) {
		// The block must not have been persisted in the requesting node.
		if err == nil {
			t.Fatal("private block was persisted by public Bitswap")
		}
	}
}

func TestNativeBitswapCloseCancelsPendingRequest(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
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

	serverStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "shutdown-server"))
	if err != nil {
		t.Fatal(err)
	}
	defer serverStore.Close()
	clientStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "shutdown-client"))
	if err != nil {
		t.Fatal(err)
	}
	defer clientStore.Close()

	contentCID, err := serverStore.PutBlock(ctx, []byte("wait for shutdown"))
	if err != nil {
		t.Fatal(err)
	}
	requestSeen := make(chan struct{})
	serverHost.SetStreamHandler(protocol.ID(bitswapProtocolV12), func(stream network.Stream) {
		defer stream.Close()
		reader := bufio.NewReader(stream)
		if _, readErr := ReadBitswapFrame(reader, reader); readErr != nil {
			return
		}
		close(requestSeen)
		_, _ = io.Copy(io.Discard, reader)
	})
	clientEngine, err := NewNativeBitswapEngine(clientHost, clientStore, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := clientEngine.Start(); err != nil {
		t.Fatal(err)
	}
	if err := clientHost.Connect(ctx, peer.AddrInfo{ID: serverHost.ID(), Addrs: serverHost.Addrs()}); err != nil {
		t.Fatal(err)
	}
	fetchDone := make(chan error, 1)
	go func() {
		_, fetchErr := clientEngine.GetBlock(ctx, serverHost.ID(), contentCID)
		fetchDone <- fetchErr
	}()
	select {
	case <-requestSeen:
	case <-ctx.Done():
		t.Fatal("server did not receive Bitswap request")
	}
	closeDone := make(chan error, 1)
	go func() { closeDone <- clientEngine.Close() }()
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("engine Close did not cancel and drain outbound stream")
	}
	select {
	case err := <-fetchDone:
		if err == nil {
			t.Fatal("expected canceled Bitswap request")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("outbound Bitswap request did not stop after Close")
	}
}

func TestNativeBitswapRoutesConcurrentResponsesByCID(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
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

	serverStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "multi-server"))
	if err != nil {
		t.Fatal(err)
	}
	defer serverStore.Close()
	clientStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "multi-client"))
	if err != nil {
		t.Fatal(err)
	}
	defer clientStore.Close()

	payloads := [][]byte{
		[]byte("first concurrent CID response"),
		[]byte("second concurrent CID response"),
	}
	cids := make([]string, len(payloads))
	for i, payload := range payloads {
		cids[i], err = serverStore.PutBlock(ctx, payload)
		if err != nil {
			t.Fatal(err)
		}
	}
	serverEngine, err := NewNativeBitswapEngine(serverHost, serverStore, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := serverEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer serverEngine.Close()
	clientEngine, err := NewNativeBitswapEngine(clientHost, clientStore, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := clientEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer clientEngine.Close()
	if err := clientHost.Connect(ctx, peer.AddrInfo{ID: serverHost.ID(), Addrs: serverHost.Addrs()}); err != nil {
		t.Fatal(err)
	}

	type result struct {
		index   int
		content []byte
		err     error
	}
	results := make(chan result, len(cids))
	for i, contentCID := range cids {
		i, contentCID := i, contentCID
		go func() {
			content, fetchErr := clientEngine.GetBlock(ctx, serverHost.ID(), contentCID)
			results <- result{index: i, content: content, err: fetchErr}
		}()
	}
	for range cids {
		got := <-results
		if got.err != nil {
			t.Fatal(got.err)
		}
		if !bytes.Equal(got.content, payloads[got.index]) {
			t.Fatalf("CID %d received %q, want %q", got.index, got.content, payloads[got.index])
		}
	}
}

// A malicious provider can send a payload with the requested CID prefix but
// bytes that hash to a different CID. The engine must not dispatch it as the
// requested block, persist it, or treat the peer as authoritative.
func TestNativeBitswapRejectsPayloadWithMismatchedCID(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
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

	serverStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "malicious-server"))
	if err != nil {
		t.Fatal(err)
	}
	defer serverStore.Close()
	clientStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "malicious-client"))
	if err != nil {
		t.Fatal(err)
	}
	defer clientStore.Close()

	requestedCID, err := serverStore.PutBlock(context.Background(), []byte("legitimate requested bytes"))
	if err != nil {
		t.Fatal(err)
	}
	maliciousData := []byte("different bytes from a malicious provider")
	requestSeen := make(chan struct{})
	serverHost.SetStreamHandler(protocol.ID(bitswapProtocolV12), func(stream network.Stream) {
		defer stream.Close()
		reader := bufio.NewReader(stream)
		request, readErr := ReadBitswapFrame(reader, reader)
		if readErr != nil || request.Wantlist == nil || len(request.Wantlist.Entries) == 0 {
			return
		}
		requested, decodeErr := cid.Cast(request.Wantlist.Entries[0].CID)
		if decodeErr != nil {
			return
		}
		close(requestSeen)
		responseStream, streamErr := serverHost.NewStream(context.Background(), clientHost.ID(), protocol.ID(bitswapProtocolV12))
		if streamErr != nil {
			return
		}
		defer responseStream.Close()
		_ = responseStream.SetDeadline(time.Now().Add(3 * time.Second))
		_ = WriteBitswapFrame(responseStream, BitswapWireMessage{
			Payload: []BitswapBlockPayload{{
				CIDPrefix: requested.Prefix().Bytes(),
				Data:      maliciousData,
			}},
		})
	})

	clientEngine, err := NewNativeBitswapEngine(clientHost, clientStore, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := clientEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer clientEngine.Close()
	if err := clientHost.Connect(context.Background(), peer.AddrInfo{ID: serverHost.ID(), Addrs: serverHost.Addrs()}); err != nil {
		t.Fatal(err)
	}
	getResult := make(chan error, 1)
	go func() {
		_, getErr := clientEngine.GetBlock(ctx, serverHost.ID(), requestedCID)
		getResult <- getErr
	}()
	select {
	case <-requestSeen:
	case <-ctx.Done():
		t.Fatalf("malicious provider did not receive the request before timeout: %v", ctx.Err())
	}
	select {
	case getErr := <-getResult:
		if getErr == nil {
			t.Fatal("mismatched payload was accepted as the requested block")
		}
	case <-ctx.Done():
		t.Fatalf("Bitswap request did not finish after the malicious response: %v", ctx.Err())
	}
	if _, err := clientStore.GetBlock(context.Background(), requestedCID); err == nil {
		t.Fatal("mismatched payload was persisted under the requested CID")
	}
}
