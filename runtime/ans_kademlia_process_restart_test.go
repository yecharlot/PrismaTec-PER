package per

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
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

	datastore "github.com/ipfs/go-datastore"
	libp2p "github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	crypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

// This test destroys the publisher OS process, host, and DHT instance after
// publishing a signed ANS value. A new process reopens the same Ed25519
// identity and Pebble datastore; a cold resolver with a fresh datastore must
// retrieve and validate the checkpoint without republishing it.
func TestANSKademliaIndependentProcessRestartPreservesSignedValue(t *testing.T) {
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
	keyPath := filepath.Join(dir, "publisher.key")
	if err := os.WriteFile(keyPath, keyBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	registry, signingKey := newTestANSRegistry(t)
	record := signedTestANSRecord(t, signingKey, ANSScopeGlobal, "", 7, []byte("signed global checkpoint"))
	value, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	recordPath := filepath.Join(dir, "record.json")
	if err := os.WriteFile(recordPath, value, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = registry // The test registry supplies the signing key and is not the DHT value store.

	providerInfo := filepath.Join(dir, "provider.info")
	published := filepath.Join(dir, "provider.published")
	restarted := filepath.Join(dir, "provider.restarted")
	firstReady := filepath.Join(dir, "first-consumer.ready")
	recovered := filepath.Join(dir, "consumer.recovered")

	providerCmd, providerInput, providerOutput := startANSProcess(t, ctx, dir, "provider", "publish", keyPath, port, providerInfo, recordPath, published, restarted, "", "")
	waitForANSProcessFile(t, ctx, providerInfo)

	firstConsumerCmd, firstConsumerInput, firstConsumerOutput := startANSProcess(t, ctx, dir, "consumer", "bootstrap", keyPath, port, providerInfo, recordPath, published, restarted, firstReady, filepath.Join(dir, "first-consumer-dht"))
	waitForANSProcessFile(t, ctx, firstReady)
	if _, err := fmt.Fprintln(providerInput, "publish"); err != nil {
		t.Fatal(err)
	}
	waitForANSProcessFile(t, ctx, published)
	if _, err := fmt.Fprintln(firstConsumerInput, "stop"); err != nil {
		t.Fatal(err)
	}
	if err := firstConsumerCmd.Wait(); err != nil {
		t.Fatalf("bootstrap consumer failed: %v\n%s", err, firstConsumerOutput())
	}
	if _, err := fmt.Fprintln(providerInput, "stop"); err != nil {
		t.Fatal(err)
	}
	if err := providerCmd.Wait(); err != nil {
		t.Fatalf("first publisher process failed: %v\n%s", err, providerOutput())
	}

	restartedCmd, restartedInput, restartedOutput := startANSProcess(t, ctx, dir, "provider", "restart", keyPath, port, providerInfo, recordPath, published, restarted, "", "")
	waitForANSProcessFile(t, ctx, restarted)

	recoveryConsumerCmd, _, recoveryConsumerOutput := startANSProcess(t, ctx, dir, "consumer", "resolve", keyPath, port, providerInfo, recordPath, published, restarted, "", filepath.Join(dir, "recovery-consumer-dht"))
	waitForANSProcessFile(t, ctx, recovered)
	if err := recoveryConsumerCmd.Wait(); err != nil {
		t.Fatalf("cold resolver failed after publisher process restart: %v\n%s\nrestarted publisher:\n%s", err, recoveryConsumerOutput(), restartedOutput())
	}
	if _, err := os.Stat(recovered); err != nil {
		t.Fatalf("resolver did not confirm signed checkpoint recovery: %v", err)
	}

	if _, err := fmt.Fprintln(restartedInput, "stop"); err != nil {
		t.Fatal(err)
	}
	if err := restartedCmd.Wait(); err != nil {
		t.Fatalf("restarted publisher process failed: %v\n%s", err, restartedOutput())
	}
}

func startANSProcess(t *testing.T, ctx context.Context, dir, role, mode, keyPath string, port int, infoPath, recordPath, publishedPath, restartedPath, readyPath, consumerStorePath string) (*exec.Cmd, io.WriteCloser, func() string) {
	t.Helper()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestANSKademliaProcessRestartHelper$")
	cmd.Env = append(os.Environ(),
		"PER_ANS_ROLE="+role,
		"PER_ANS_MODE="+mode,
		"PER_ANS_DIR="+dir,
		"PER_ANS_KEY="+keyPath,
		"PER_ANS_PORT="+strconv.Itoa(port),
		"PER_ANS_INFO="+infoPath,
		"PER_ANS_RECORD="+recordPath,
		"PER_ANS_PUBLISHED="+publishedPath,
		"PER_ANS_RESTARTED="+restartedPath,
		"PER_ANS_READY="+readyPath,
		"PER_ANS_CONSUMER_STORE="+consumerStorePath,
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

func TestANSKademliaProcessRestartHelper(t *testing.T) {
	switch os.Getenv("PER_ANS_ROLE") {
	case "provider":
		runANSProcessPublisher(t)
	case "consumer":
		runANSProcessConsumer(t)
	default:
		t.Skip("subprocess helper")
	}
}

func runANSProcessPublisher(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 110*time.Second)
	defer cancel()

	keyBytes, err := os.ReadFile(os.Getenv("PER_ANS_KEY"))
	if err != nil {
		t.Fatal(err)
	}
	privateKey, err := crypto.UnmarshalPrivateKey(keyBytes)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(os.Getenv("PER_ANS_PORT"))
	if err != nil || port < 1 || port > 65535 {
		t.Fatalf("invalid publisher port: %q", os.Getenv("PER_ANS_PORT"))
	}
	h, err := libp2p.New(
		libp2p.Identity(privateKey),
		libp2p.ListenAddrStrings(fmt.Sprintf("/ip4/127.0.0.1/tcp/%d", port)),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()

	dhtStore, err := OpenPublicIPFSDHTDatastore(filepath.Join(os.Getenv("PER_ANS_DIR"), "publisher-dht"))
	if err != nil {
		t.Fatal(err)
	}
	defer dhtStore.Close()
	router, err := NewANSKademliaRouter(ctx, ANSKademliaConfig{
		Host: h, Datastore: dhtStore, Mode: dht.ModeServer,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer router.Close()

	if err := os.WriteFile(os.Getenv("PER_ANS_INFO"), []byte(h.ID().String()+"\n"+strconv.Itoa(port)), 0o600); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("PER_ANS_MODE") == "restart" {
		// Do not call PutValue again: the signed value must survive in Pebble.
		if err := os.WriteFile(os.Getenv("PER_ANS_RESTARTED"), []byte("ready"), 0o600); err != nil {
			t.Fatal(err)
		}
		waitANSProcessStop(t)
		return
	}

	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		switch scanner.Text() {
		case "publish":
			waitForANSRouterPeer(t, ctx, router)
			value, err := os.ReadFile(os.Getenv("PER_ANS_RECORD"))
			if err != nil {
				t.Fatal(err)
			}
			var record ANSRecord
			if err := decodeANSValue(value, &record); err != nil {
				t.Fatal(err)
			}
			if err := router.PutValue(ctx, "/ans/"+record.Name, value); err != nil {
				t.Fatalf("publish signed ANS value: %v", err)
			}
			if err := os.WriteFile(os.Getenv("PER_ANS_PUBLISHED"), []byte("ok"), 0o600); err != nil {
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

func runANSProcessConsumer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()

	info, err := os.ReadFile(os.Getenv("PER_ANS_INFO"))
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(info))
	if len(fields) != 2 {
		t.Fatalf("invalid publisher info: %q", info)
	}
	providerID, err := peer.Decode(fields[0])
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(fields[1])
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

	dhtStore, err := OpenPublicIPFSDHTDatastore(os.Getenv("PER_ANS_CONSUMER_STORE"))
	if err != nil {
		t.Fatal(err)
	}
	defer dhtStore.Close()
	router, err := NewANSKademliaRouter(ctx, ANSKademliaConfig{
		Host: h, Datastore: dhtStore, BootstrapPeers: []peer.AddrInfo{provider}, Mode: dht.ModeServer,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer router.Close()
	if err := router.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	waitForANSRouterPeer(t, ctx, router)

	if os.Getenv("PER_ANS_MODE") == "bootstrap" {
		if err := os.WriteFile(os.Getenv("PER_ANS_READY"), []byte("ready"), 0o600); err != nil {
			t.Fatal(err)
		}
		waitANSProcessStop(t)
		return
	}

	value, err := router.GetValue(ctx, "/ans/sales.app.ans")
	if err != nil {
		t.Fatalf("resolve signed ANS value after publisher restart: %v", err)
	}
	if err := (ansKademliaValidator{}).Validate("/ans/sales.app.ans", value); err != nil {
		t.Fatalf("recovered ANS value failed signature/namespace validation: %v", err)
	}
	var record ANSRecord
	if err := decodeANSValue(value, &record); err != nil {
		t.Fatal(err)
	}
	if record.Version != 7 || record.Scope != ANSScopeGlobal || record.Name != "sales.app.ans" {
		t.Fatalf("recovered unexpected checkpoint: %+v", record)
	}
	if err := os.WriteFile(os.Getenv("PER_ANS_READY"), []byte("ready"), 0o600); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("PER_ANS_PUBLISHED"), []byte("recovered"), 0o600); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("PER_ANS_RESTARTED"), []byte("recovered"), 0o600); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(os.Getenv("PER_ANS_CONSUMER_STORE")), "consumer.recovered"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func waitForANSRouterPeer(t *testing.T, ctx context.Context, router *ANSKademliaRouter) {
	t.Helper()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		if router.dht.RoutingTable().Size() > 0 {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for ANS Kademlia routing peer: %v", ctx.Err())
		case <-ticker.C:
		}
	}
}

func waitANSProcessStop(t *testing.T) {
	t.Helper()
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

func waitForANSProcessFile(t *testing.T, ctx context.Context, path string) {
	t.Helper()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(path); err == nil {
			return
		} else if !os.IsNotExist(err) {
			t.Fatalf("stat process marker %s: %v", path, err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for process marker %s: %v", path, ctx.Err())
		case <-ticker.C:
		}
	}
}
