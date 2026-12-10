package per

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	cid "github.com/ipfs/go-cid"
	"github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

type processIPFSProviderInfo struct {
	PeerID string   `json:"peer_id"`
	Addrs  []string `json:"addrs"`
	CID    string   `json:"cid"`
}

// This test launches the provider and consumer as separate OS processes.
// It proves cold-start Amino DHT discovery and native Bitswap transfer across
// a real process boundary; it does not require Kubo or external bootstrap peers.
func TestPublicIPFSIndependentProcessDiscoveryAndBitswap(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	dir := t.TempDir()
	providerInfoPath := filepath.Join(dir, "provider.json")
	consumerReadyPath := filepath.Join(dir, "consumer.ready")
	providerAnnouncedPath := filepath.Join(dir, "provider.announced")
	consumerSuccessPath := filepath.Join(dir, "consumer.success")

	providerCmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPublicIPFSProcessHelper$")
	providerCmd.Env = append(os.Environ(),
		"PER_PROCESS_HELPER=provider",
		"PER_PROCESS_DIR="+dir,
		"PER_PROCESS_PROVIDER_INFO="+providerInfoPath,
		"PER_PROCESS_ANNOUNCED="+providerAnnouncedPath,
	)
	var providerStdout, providerStderr bytes.Buffer
	providerCmd.Stdout = &providerStdout
	providerCmd.Stderr = &providerStderr
	providerInput, err := providerCmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := providerCmd.Start(); err != nil {
		t.Fatal(err)
	}
	providerWaited := false
	t.Cleanup(func() {
		if !providerWaited {
			_ = providerInput.Close()
			_ = providerCmd.Process.Kill()
			_ = providerCmd.Wait()
		}
	})

	waitForProcessFile(t, ctx, providerInfoPath)
	infoBytes, err := os.ReadFile(providerInfoPath)
	if err != nil {
		t.Fatal(err)
	}
	var info processIPFSProviderInfo
	if err := json.Unmarshal(infoBytes, &info); err != nil {
		t.Fatal(err)
	}

	consumerCmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPublicIPFSProcessHelper$")
	consumerCmd.Env = append(os.Environ(),
		"PER_PROCESS_HELPER=consumer",
		"PER_PROCESS_DIR="+dir,
		"PER_PROCESS_PROVIDER_INFO="+providerInfoPath,
		"PER_PROCESS_READY="+consumerReadyPath,
		"PER_PROCESS_ANNOUNCED="+providerAnnouncedPath,
		"PER_PROCESS_SUCCESS="+consumerSuccessPath,
	)
	var consumerStdout, consumerStderr bytes.Buffer
	consumerCmd.Stdout = &consumerStdout
	consumerCmd.Stderr = &consumerStderr
	if err := consumerCmd.Start(); err != nil {
		t.Fatal(err)
	}
	consumerWaited := false
	t.Cleanup(func() {
		if !consumerWaited {
			_ = consumerCmd.Process.Kill()
			_ = consumerCmd.Wait()
		}
	})
	waitForProcessFile(t, ctx, consumerReadyPath)
	if _, err := fmt.Fprintln(providerInput, "announce"); err != nil {
		t.Fatal(err)
	}
	waitForProcessFile(t, ctx, providerAnnouncedPath)
	consumerErr := consumerCmd.Wait()
	consumerWaited = true
	consumerOutput := consumerStdout.String() + consumerStderr.String()
	if consumerErr != nil {
		t.Fatalf("consumer process failed: %v\n%s\nprovider output:\n%s", consumerErr, consumerOutput, providerStdout.String()+providerStderr.String())
	}
	if _, err := os.Stat(consumerSuccessPath); err != nil {
		t.Fatalf("consumer did not write success marker: %v\n%s", err, consumerOutput)
	}
	if _, err := fmt.Fprintln(providerInput, "stop"); err != nil {
		t.Fatal(err)
	}
	providerErr := providerCmd.Wait()
	providerWaited = true
	if providerErr != nil {
		t.Fatalf("provider process failed: %v\n%s", providerErr, providerStdout.String()+providerStderr.String())
	}
}

func TestPublicIPFSProcessHelper(t *testing.T) {
	role := os.Getenv("PER_PROCESS_HELPER")
	if role == "" {
		t.Skip("subprocess helper")
	}
	switch role {
	case "provider":
		runPublicIPFSProviderProcess(t)
	case "consumer":
		runPublicIPFSConsumerProcess(t)
	default:
		t.Fatalf("unknown subprocess role %q", role)
	}
}

func runPublicIPFSProviderProcess(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 110*time.Second)
	defer cancel()
	dir := os.Getenv("PER_PROCESS_DIR")

	h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	store, err := OpenIPFSStore(filepath.Join(dir, "provider-blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	dhtPath := filepath.Join(dir, "provider-dht")
	dhtStore, err := OpenPublicIPFSDHTDatastore(dhtPath)
	if err != nil {
		t.Fatal(err)
	}
	var router *PublicIPFSKademliaRouter
	defer func() {
		if router != nil {
			_ = router.Close()
		}
	}()
	defer func() {
		if dhtStore != nil {
			_ = dhtStore.Close()
		}
	}()
	router, err = NewPublicIPFSKademliaRouter(ctx, PublicIPFSKademliaConfig{
		Host: h, Datastore: dhtStore, Mode: dht.ModeServer,
	}, store)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := NewNativeBitswapEngine(h, store, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Start(); err != nil {
		t.Fatal(err)
	}
	defer engine.Close()

	payload := []byte("independent process public IPFS Bitswap payload")
	contentCID, err := store.PutBlock(ctx, payload)
	if err != nil {
		t.Fatal(err)
	}
	info := processIPFSProviderInfo{PeerID: h.ID().String(), CID: contentCID}
	for _, address := range h.Addrs() {
		info.Addrs = append(info.Addrs, address.String())
	}
	encoded, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("PER_PROCESS_PROVIDER_INFO"), encoded, 0o600); err != nil {
		t.Fatal(err)
	}

	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		switch scanner.Text() {
		case "announce":
			waitForPublicIPFSRoutingTable(t, ctx, router)
			key, err := cid.Decode(contentCID)
			if err != nil {
				t.Fatal(err)
			}
			if err := router.Provide(ctx, key, true); err != nil {
				t.Fatal(err)
			}
			// Restart the Amino DHT with the same durable provider datastore.
			// The consumer will discard its own DHT cache before querying again,
			// so success depends on the provider record surviving this restart.
			if err := router.Close(); err != nil {
				t.Fatal(err)
			}
			router = nil
			if err := dhtStore.Close(); err != nil {
				t.Fatal(err)
			}
			dhtStore = nil
			dhtStore, err = OpenPublicIPFSDHTDatastore(dhtPath)
			if err != nil {
				t.Fatal(err)
			}
			router, err = NewPublicIPFSKademliaRouter(ctx, PublicIPFSKademliaConfig{
				Host: h, Datastore: dhtStore, Mode: dht.ModeServer,
			}, store)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(os.Getenv("PER_PROCESS_ANNOUNCED"), []byte("ok"), 0o600); err != nil {
				t.Fatal(err)
			}
		case "stop":
			return
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
}

func runPublicIPFSConsumerProcess(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	dir := os.Getenv("PER_PROCESS_DIR")
	infoBytes, err := os.ReadFile(os.Getenv("PER_PROCESS_PROVIDER_INFO"))
	if err != nil {
		t.Fatal(err)
	}
	var info processIPFSProviderInfo
	if err := json.Unmarshal(infoBytes, &info); err != nil {
		t.Fatal(err)
	}
	providerID, err := peer.Decode(info.PeerID)
	if err != nil {
		t.Fatal(err)
	}
	provider := peer.AddrInfo{ID: providerID}
	for _, rawAddress := range info.Addrs {
		address, err := ma.NewMultiaddr(rawAddress)
		if err != nil {
			t.Fatal(err)
		}
		provider.Addrs = append(provider.Addrs, address)
	}

	h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	store, err := OpenIPFSStore(filepath.Join(dir, "consumer-blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	dhtPath := filepath.Join(dir, "consumer-dht")
	dhtStore, err := OpenPublicIPFSDHTDatastore(dhtPath)
	if err != nil {
		t.Fatal(err)
	}
	var router *PublicIPFSKademliaRouter
	defer func() {
		if router != nil {
			_ = router.Close()
		}
	}()
	defer func() {
		if dhtStore != nil {
			_ = dhtStore.Close()
		}
	}()
	router, err = NewPublicIPFSKademliaRouter(ctx, PublicIPFSKademliaConfig{
		Host: h, Datastore: dhtStore, BootstrapPeers: []peer.AddrInfo{provider}, Mode: dht.ModeServer,
	}, store)
	if err != nil {
		t.Fatal(err)
	}
	if err := router.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	waitForPublicIPFSRoutingTable(t, ctx, router)
	if err := os.WriteFile(os.Getenv("PER_PROCESS_READY"), []byte("ready"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitForProcessFile(t, ctx, os.Getenv("PER_PROCESS_ANNOUNCED"))

	// Drop all consumer-side provider records and restart its DHT as well.
	// The provider record must now come from the provider's persisted DHT store.
	if err := router.Close(); err != nil {
		t.Fatal(err)
	}
	router = nil
	if err := dhtStore.Close(); err != nil {
		t.Fatal(err)
	}
	dhtStore = nil
	if err := os.RemoveAll(dhtPath); err != nil {
		t.Fatal(err)
	}
	dhtStore, err = OpenPublicIPFSDHTDatastore(dhtPath)
	if err != nil {
		t.Fatal(err)
	}
	router, err = NewPublicIPFSKademliaRouter(ctx, PublicIPFSKademliaConfig{
		Host: h, Datastore: dhtStore, BootstrapPeers: []peer.AddrInfo{provider}, Mode: dht.ModeServer,
	}, store)
	if err != nil {
		t.Fatal(err)
	}
	if err := router.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	waitForPublicIPFSRoutingTable(t, ctx, router)

	engine, err := NewNativeBitswapEngine(h, store, 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Start(); err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	intelligence, err := NewCommunicationIntelligence(h, router)
	if err != nil {
		t.Fatal(err)
	}
	fetcher, err := NewNativeBitswapFetcher(engine, intelligence.ProbePublicCID)
	if err != nil {
		t.Fatal(err)
	}
	content, err := fetcher.GetBlock(ctx, info.CID)
	if err != nil {
		t.Fatal(err)
	}
	expected := []byte("independent process public IPFS Bitswap payload")
	if !bytes.Equal(content, expected) {
		t.Fatalf("retrieved content %q, want %q", content, expected)
	}
	if err := os.WriteFile(os.Getenv("PER_PROCESS_SUCCESS"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func waitForProcessFile(t *testing.T, ctx context.Context, path string) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(path); err == nil {
			return
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for subprocess marker %s: %v", path, ctx.Err())
		case <-ticker.C:
		}
	}
}
