package per

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

type heliaInteropProviderInfo struct {
	PeerID string   `json:"peer_id"`
	Addrs  []string `json:"addrs"`
	CID    string   `json:"cid"`
}

type heliaInteropFetchResult struct {
	CID string `json:"cid"`
	Hex string `json:"hex"`
}

// TestHeliaBitswapInterop runs an independent Helia 7 node in Node.js. The
// PER runtime remains Go-only; JavaScript is used only as an external protocol
// interoperability peer in the dedicated CI workflow.
func TestHeliaBitswapInterop(t *testing.T) {
	nodeBin := os.Getenv("PER_HELIA_BIN")
	script := os.Getenv("PER_HELIA_SCRIPT")
	if nodeBin == "" || script == "" {
		t.Skip("PER_HELIA_BIN and PER_HELIA_SCRIPT are required for external Helia interoperability")
	}
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("Helia interop script is unavailable: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	payload := []byte("PrismaTec-PER native Bitswap <-> Helia interoperability")

	// First direction: the native PER client retrieves a block served by Helia.
	providerCmd := exec.CommandContext(ctx, nodeBin, script, "provider")
	providerOutput, err := providerCmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var providerStderr bytes.Buffer
	providerCmd.Stderr = &providerStderr
	providerInput, err := providerCmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := providerCmd.Start(); err != nil {
		t.Fatalf("start Helia provider: %v", err)
	}
	providerWaited := false
	t.Cleanup(func() {
		if !providerWaited {
			_ = providerInput.Close()
			if providerCmd.Process != nil {
				_ = providerCmd.Process.Kill()
			}
			_ = providerCmd.Wait()
		}
	})

	reader := bufio.NewReader(providerOutput)
	var info heliaInteropProviderInfo
	ready := false
	for !ready {
		line, readErr := reader.ReadString('\n')
		if readErr != nil {
			_ = providerCmd.Wait()
			providerWaited = true
			t.Fatalf("read Helia provider readiness: %v; stderr: %s", readErr, providerStderr.String())
		}
		if !strings.HasPrefix(line, "HELIA_READY ") {
			continue
		}
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "HELIA_READY ")), &info); err != nil {
			t.Fatalf("decode Helia provider readiness: %v", err)
		}
		ready = true
	}
	providerID, err := peer.Decode(info.PeerID)
	if err != nil {
		t.Fatalf("decode Helia peer ID: %v", err)
	}
	provider := peer.AddrInfo{ID: providerID}
	for _, rawAddress := range info.Addrs {
		address, err := ma.NewMultiaddr(rawAddress)
		if err != nil {
			t.Fatalf("parse Helia multiaddr %q: %v", rawAddress, err)
		}
		withoutPeer, embeddedPeer := peer.SplitAddr(address)
		if embeddedPeer != "" && embeddedPeer != providerID {
			continue
		}
		provider.Addrs = append(provider.Addrs, withoutPeer)
	}
	if len(provider.Addrs) == 0 || info.CID == "" {
		t.Fatalf("Helia provider did not publish a usable address/CID: %+v", info)
	}

	perClient, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer perClient.Close()
	clientStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer clientStore.Close()
	clientEngine, err := NewNativeBitswapEngine(perClient, clientStore, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := clientEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer clientEngine.Close()
	if err := perClient.Connect(ctx, provider); err != nil {
		t.Fatalf("PER client could not connect to Helia provider: %v", err)
	}
	fromHelia, err := clientEngine.GetBlock(ctx, providerID, info.CID)
	if err != nil {
		t.Fatalf("native PER client could not fetch Helia block: %v", err)
	}
	if !bytes.Equal(fromHelia, payload) {
		t.Fatalf("native PER fetched %q from Helia, want %q", fromHelia, payload)
	}
	if _, err := fmt.Fprintln(providerInput, "stop"); err != nil {
		t.Fatalf("stop Helia provider: %v", err)
	}
	_ = providerInput.Close()
	if err := providerCmd.Wait(); err != nil {
		providerWaited = true
		t.Fatalf("Helia provider process failed: %v; stderr: %s", err, providerStderr.String())
	}
	providerWaited = true

	// Reverse direction: Helia retrieves a block served by the native PER node.
	perProvider, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer perProvider.Close()
	providerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	contentCID, err := providerStore.PutBlock(ctx, payload)
	if err != nil {
		t.Fatal(err)
	}
	perEngine, err := NewNativeBitswapEngine(perProvider, providerStore, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := perEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer perEngine.Close()
	if len(perProvider.Addrs()) == 0 {
		t.Fatal("native PER provider has no listen address")
	}
	fullAddress := perProvider.Addrs()[0].Encapsulate(ma.StringCast("/p2p/" + perProvider.ID().String()))
	fetchCmd := exec.CommandContext(ctx, nodeBin, script, "fetch", fullAddress.String(), contentCID)
	output, err := fetchCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Helia client could not fetch native PER block: %v\n%s", err, output)
	}
	var result heliaInteropFetchResult
	if err := json.Unmarshal(bytes.TrimSpace(output), &result); err != nil {
		t.Fatalf("decode Helia fetch result: %v\n%s", err, output)
	}
	received, err := hex.DecodeString(result.Hex)
	if err != nil {
		t.Fatalf("decode Helia block bytes: %v", err)
	}
	if result.CID != contentCID || !bytes.Equal(received, payload) {
		t.Fatalf("Helia returned CID=%s bytes=%q, want CID=%s bytes=%q", result.CID, received, contentCID, payload)
	}
}
