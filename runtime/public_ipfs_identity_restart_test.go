package per

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	cid "github.com/ipfs/go-cid"
	"github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	crypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

// TestPublicIPFSProviderProcessRestartPreservesIdentityAndProviderRecord is
// deliberately stronger than a DHT-router restart: the provider OS process,
// host, DHT and Bitswap engine are all destroyed and recreated. The restarted
// process loads the same private identity and durable DHT datastore and does
// not call Provide again. A cold consumer must discover and fetch the block.
func TestPublicIPFSProviderProcessRestartPreservesIdentityAndProviderRecord(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()

	dir := t.TempDir()
	key, _, err := crypto.GenerateEd25519Key(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyBytes, err := crypto.MarshalPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "provider.key")
	if err := os.WriteFile(keyPath, keyBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	portListener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := portListener.Addr().(*net.TCPAddr).Port
	if err := portListener.Close(); err != nil {
		t.Fatal(err)
	}

	providerInfo := filepath.Join(dir, "provider.info")
	announced := filepath.Join(dir, "provider.announced")
	restarted := filepath.Join(dir, "provider.restarted")
	success := filepath.Join(dir, "consumer.success")
	consumerReady := filepath.Join(dir, "consumer.ready")
	providerCmd, providerInput, providerOut := startRestartTestProvider(t, ctx, dir, keyPath, port, "first", providerInfo, announced, restarted)
	waitForProcessFile(t, ctx, providerInfo)
	consumerCmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPublicIPFSIdentityRestartHelper$")
	consumerCmd.Env = append(os.Environ(),
		"PER_IDENTITY_ROLE=consumer", "PER_IDENTITY_DIR="+dir,
		"PER_IDENTITY_PROVIDER_INFO="+providerInfo, "PER_IDENTITY_SUCCESS="+success,
		"PER_IDENTITY_READY="+consumerReady, "PER_IDENTITY_RESTARTED="+restarted,
		"PER_IDENTITY_PORT="+strconv.Itoa(port),
	)
	var consumerStdout, consumerStderr bytes.Buffer
	consumerCmd.Stdout, consumerCmd.Stderr = &consumerStdout, &consumerStderr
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
	waitForProcessFile(t, ctx, consumerReady)
	if _, err := fmt.Fprintln(providerInput, "announce"); err != nil {
		t.Fatal(err)
	}
	waitForProcessFile(t, ctx, announced)
	if _, err := fmt.Fprintln(providerInput, "stop"); err != nil {
		t.Fatal(err)
	}
	if err := providerCmd.Wait(); err != nil {
		t.Fatalf("first provider process failed: %v\n%s", err, providerOut())
	}

	restartedCmd, restartedInput, restartedOut := startRestartTestProvider(t, ctx, dir, keyPath, port, "restart", providerInfo, announced, restarted)
	waitForProcessFile(t, ctx, restarted)
	waitForProcessFile(t, ctx, success)
	if err := consumerCmd.Wait(); err != nil {
		consumerWaited = true
		t.Fatalf("consumer failed after provider process restart: %v\n%s\nrestarted provider:\n%s", err, consumerStdout.String()+consumerStderr.String(), restartedOut())
	}
	consumerWaited = true
	if _, err := os.Stat(success); err != nil {
		t.Fatalf("consumer did not confirm recovery: %v", err)
	}
	if _, err := fmt.Fprintln(restartedInput, "stop"); err != nil {
		t.Fatal(err)
	}
	if err := restartedCmd.Wait(); err != nil {
		t.Fatalf("restarted provider process failed: %v\n%s", err, restartedOut())
	}
}

func startRestartTestProvider(t *testing.T, ctx context.Context, dir, keyPath string, port int, mode, infoPath, announcedPath, restartedPath string) (*exec.Cmd, io.WriteCloser, func() string) {
	t.Helper()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPublicIPFSIdentityRestartHelper$")
	cmd.Env = append(os.Environ(),
		"PER_IDENTITY_ROLE=provider",
		"PER_IDENTITY_MODE="+mode,
		"PER_IDENTITY_DIR="+dir,
		"PER_IDENTITY_KEY="+keyPath,
		"PER_IDENTITY_PORT="+strconv.Itoa(port),
		"PER_IDENTITY_INFO="+infoPath,
		"PER_IDENTITY_ANNOUNCED="+announcedPath,
		"PER_IDENTITY_RESTARTED="+restartedPath,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = input.Close()
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return cmd, input, func() string { return stdout.String() + stderr.String() }
}

func TestPublicIPFSIdentityRestartHelper(t *testing.T) {
	switch os.Getenv("PER_IDENTITY_ROLE") {
	case "provider":
		runPublicIPFSIdentityRestartProvider(t)
	case "consumer":
		runPublicIPFSIdentityRestartConsumer(t)
	default:
		t.Skip("subprocess helper")
	}
}

func runPublicIPFSIdentityRestartProvider(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 110*time.Second)
	defer cancel()
	keyBytes, err := os.ReadFile(os.Getenv("PER_IDENTITY_KEY"))
	if err != nil {
		t.Fatal(err)
	}
	privateKey, err := crypto.UnmarshalPrivateKey(keyBytes)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(os.Getenv("PER_IDENTITY_PORT"))
	if err != nil || port < 1 || port > 65535 {
		t.Fatalf("invalid provider port: %q", os.Getenv("PER_IDENTITY_PORT"))
	}
	h, err := libp2p.New(
		libp2p.Identity(privateKey),
		libp2p.ListenAddrStrings(fmt.Sprintf("/ip4/127.0.0.1/tcp/%d", port)),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	store, err := OpenIPFSStore(filepath.Join(os.Getenv("PER_IDENTITY_DIR"), "provider-blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	dhtStore, err := OpenPublicIPFSDHTDatastore(filepath.Join(os.Getenv("PER_IDENTITY_DIR"), "provider-dht"))
	if err != nil {
		t.Fatal(err)
	}
	var router *PublicIPFSKademliaRouter
	defer func() {
		if router != nil {
			_ = router.Close()
		}
		_ = dhtStore.Close()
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

	const payload = "PER provider survives a complete OS process restart"
	contentCID, err := store.PutBlock(ctx, []byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("PER_IDENTITY_INFO"), []byte(h.ID().String()+"\n"+contentCID), 0o600); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("PER_IDENTITY_MODE") == "restart" {
		// No Provide call here: the provider record must be served from the
		// persisted DHT datastore after a genuinely new host/process starts.
		if err := os.WriteFile(os.Getenv("PER_IDENTITY_RESTARTED"), []byte("ready"), 0o600); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := router.Bootstrap(ctx); err != nil {
			t.Fatal(err)
		}
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			switch scanner.Text() {
			case "announce":
				if err := router.Provide(ctx, mustDecodePublicCID(t, contentCID), true); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(os.Getenv("PER_IDENTITY_ANNOUNCED"), []byte("ok"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "stop":
				return
			}
		}
		if err := scanner.Err(); err != nil {
			t.Fatal(err)
		}
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		if scanner.Text() == "stop" {
			return
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
}

func runPublicIPFSIdentityRestartConsumer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	info, err := os.ReadFile(os.Getenv("PER_IDENTITY_PROVIDER_INFO"))
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(info))
	if len(fields) != 2 {
		t.Fatalf("invalid provider info: %q", info)
	}
	providerIDText, contentCID := fields[0], fields[1]
	providerID, err := peer.Decode(providerIDText)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(os.Getenv("PER_IDENTITY_PORT"))
	if err != nil {
		t.Fatal(err)
	}
	address, err := ma.NewMultiaddr(fmt.Sprintf("/ip4/127.0.0.1/tcp/%d", port))
	if err != nil {
		t.Fatal(err)
	}
	provider := peer.AddrInfo{ID: providerID, Addrs: []ma.Multiaddr{address}}
	h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	store, err := OpenIPFSStore(filepath.Join(os.Getenv("PER_IDENTITY_DIR"), "consumer-blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	dhtStore, err := OpenPublicIPFSDHTDatastore(filepath.Join(os.Getenv("PER_IDENTITY_DIR"), "consumer-dht"))
	if err != nil {
		t.Fatal(err)
	}
	var router *PublicIPFSKademliaRouter
	defer func() {
		if router != nil {
			_ = router.Close()
		}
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
	if err := os.WriteFile(os.Getenv("PER_IDENTITY_READY"), []byte("ready"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitForProcessFile(t, ctx, os.Getenv("PER_IDENTITY_RESTARTED"))
	if err := router.Close(); err != nil {
		t.Fatal(err)
	}
	if err := dhtStore.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(os.Getenv("PER_IDENTITY_DIR"), "consumer-dht")); err != nil {
		t.Fatal(err)
	}
	dhtStore, err = OpenPublicIPFSDHTDatastore(filepath.Join(os.Getenv("PER_IDENTITY_DIR"), "consumer-dht"))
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
	content, err := fetcher.GetBlock(ctx, contentCID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(content, []byte("PER provider survives a complete OS process restart")) {
		t.Fatalf("unexpected recovered block: %q", content)
	}
	if err := os.WriteFile(os.Getenv("PER_IDENTITY_SUCCESS"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustDecodePublicCID(t *testing.T, raw string) cid.Cid {
	t.Helper()
	key, err := cid.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return key
}
