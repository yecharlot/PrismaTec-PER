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

	pebble "github.com/cockroachdb/pebble/v2"
	datastore "github.com/ipfs/go-datastore"
	pebbleds "github.com/ipfs/go-ds-pebble"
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

	_, signingKey := newTestANSRegistry(t)
	record := signedTestANSRecord(t, signingKey, ANSScopeGlobal, "", 7, []byte("signed global checkpoint"))
	value, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	recordPath := filepath.Join(dir, "record.json")
	if err := os.WriteFile(recordPath, value, 0o600); err != nil {
		t.Fatal(err)
	}

	providerInfo := filepath.Join(dir, "provider.info")
	published := filepath.Join(dir, "provider.published")
	restarted := filepath.Join(dir, "provider.restarted")
	firstReady := filepath.Join(dir, "first-consumer.ready")
	recovered := filepath.Join(dir, "consumer.recovered")

	providerCmd, providerInput, providerOutput := startANSProcess(t, ctx, dir, "provider", "publish", keyPath, port, providerInfo, recordPath, published, restarted, "", "")
	waitForANSProcessFile(t, ctx, providerInfo)
	initialProviderInfo, err := os.ReadFile(providerInfo)
	if err != nil {
		t.Fatal(err)
	}
	initialProviderFields := strings.Fields(string(initialProviderInfo))
	if len(initialProviderFields) != 2 {
		t.Fatalf("invalid initial provider info: %q", initialProviderInfo)
	}

	firstConsumerCmd, firstConsumerInput, firstConsumerOutput := startANSProcess(t, ctx, dir, "consumer", "custodian", keyPath, port, providerInfo, recordPath, published, restarted, firstReady, filepath.Join(dir, "first-consumer-dht"))
	waitForANSProcessFile(t, ctx, firstReady)
	if _, err := fmt.Fprintln(providerInput, "publish"); err != nil {
		t.Fatal(err)
	}
	waitForANSProcessFile(t, ctx, published)
	if _, err := fmt.Fprintln(providerInput, "stop"); err != nil {
		t.Fatal(err)
	}
	if err := providerCmd.Wait(); err != nil {
		t.Fatalf("first publisher process failed: %v\n%s", err, providerOutput())
	}
	if _, err := fmt.Fprintln(firstConsumerInput, "verify"); err != nil {
		t.Fatal(err)
	}
	verificationPath := filepath.Join(dir, "first-consumer.verified")
	waitForANSProcessFile(t, ctx, verificationPath)
	verification, err := os.ReadFile(verificationPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(verification) != "ok" {
		t.Fatalf("independent custodian did not retain the signed record: %s", verification)
	}

	restartedCmd, restartedInput, restartedOutput := startANSProcess(t, ctx, dir, "provider", "restart", keyPath, port, providerInfo, recordPath, published, restarted, "", "")
	waitForANSProcessFile(t, ctx, restarted)
	restartedProviderInfo, err := os.ReadFile(providerInfo)
	if err != nil {
		t.Fatal(err)
	}
	restartedProviderFields := strings.Fields(string(restartedProviderInfo))
	if len(restartedProviderFields) != 2 || restartedProviderFields[0] != initialProviderFields[0] {
		t.Fatalf("provider identity changed across OS process restart: before=%q after=%q", initialProviderFields[0], restartedProviderFields)
	}

	// Restart the custodian process with the same Pebble datastore. The
	// restarted publisher deliberately has an empty DHT value store, so the
	// cold resolver can only recover the checkpoint from the custodian.
	if _, err := fmt.Fprintln(firstConsumerInput, "stop"); err != nil {
		t.Fatal(err)
	}
	if err := firstConsumerCmd.Wait(); err != nil {
		t.Fatalf("first custodian process failed: %v\n%s", err, firstConsumerOutput())
	}
	restartedCustodianReady := filepath.Join(dir, "custodian-restarted.ready")
	restartedCustodianCmd, restartedCustodianInput, restartedCustodianOutput := startANSProcess(t, ctx, dir, "consumer", "custodian", keyPath, port, providerInfo, recordPath, published, restarted, restartedCustodianReady, filepath.Join(dir, "first-consumer-dht"))
	waitForANSProcessFile(t, ctx, restartedCustodianReady)
	// Verify the value is still readable from the restarted custodian's local
	// Pebble-backed DHT before testing remote cold-start resolution.
	verificationPath = filepath.Join(dir, "first-consumer.verified")
	if err := os.Remove(verificationPath); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintln(restartedCustodianInput, "verify"); err != nil {
		t.Fatal(err)
	}
	waitForANSProcessFile(t, ctx, verificationPath)
	verification, err = os.ReadFile(verificationPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(verification) != "ok" {
		t.Fatalf("restarted custodian did not recover its local signed value: %s", verification)
	}

	recoveryBootstrapInfo := filepath.Join(dir, "recovery-bootstrap.info")
	consumerSelfInfo, err := os.ReadFile(filepath.Join(dir, "consumer-custodian.selfinfo"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recoveryBootstrapInfo, consumerSelfInfo, 0o600); err != nil {
		t.Fatal(err)
	}
	recoveryConsumerCmd, _, recoveryConsumerOutput := startANSProcess(t, ctx, dir, "consumer", "resolve", keyPath, port, recoveryBootstrapInfo, recordPath, published, restarted, "", filepath.Join(dir, "recovery-consumer-dht"))
	if err := recoveryConsumerCmd.Wait(); err != nil {
		t.Fatalf("cold resolver failed after publisher process restart: %v\n%s\nrestarted publisher:\n%s", err, recoveryConsumerOutput(), restartedOutput())
	}
	if _, err := os.Stat(recovered); err != nil {
		t.Fatalf("resolver did not confirm signed checkpoint recovery: %v", err)
	}
	if _, err := fmt.Fprintln(restartedCustodianInput, "stop"); err != nil {
		t.Fatal(err)
	}
	if err := restartedCustodianCmd.Wait(); err != nil {
		t.Fatalf("restarted custodian process failed: %v\n%s", err, restartedCustodianOutput())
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
		"PER_ANS_SELF_INFO="+filepath.Join(dir, role+"-"+mode+".selfinfo"),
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

	dhtPath := filepath.Join(os.Getenv("PER_ANS_DIR"), "publisher-dht")
	if os.Getenv("PER_ANS_MODE") == "restart" {
		dhtPath = filepath.Join(os.Getenv("PER_ANS_DIR"), "publisher-restarted-dht")
	}
	dhtStore, err := openANSProcessDHTDatastore(dhtPath)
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

	if err := os.WriteFile(os.Getenv("PER_ANS_INFO"), []byte(fmt.Sprintf("%s %s", h.ID().String(), h.Addrs()[0].String())), 0o600); err != nil {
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
	var bootstrapPeers []peer.AddrInfo
	for _, line := range strings.Split(strings.TrimSpace(string(info)), "\n") {
		parts := strings.Fields(line)
		if len(parts) != 2 {
			t.Fatalf("invalid bootstrap peer info: %q", line)
		}
		id, err := peer.Decode(parts[0])
		if err != nil {
			t.Fatal(err)
		}
		address, err := ma.NewMultiaddr(parts[1])
		if err != nil {
			t.Fatal(err)
		}
		bootstrapPeers = append(bootstrapPeers, peer.AddrInfo{ID: id, Addrs: []ma.Multiaddr{address}})
	}
	h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	selfInfo := fmt.Sprintf("%s %s", h.ID().String(), h.Addrs()[0].String())
	if err := os.WriteFile(os.Getenv("PER_ANS_SELF_INFO"), []byte(selfInfo), 0o600); err != nil {
		t.Fatal(err)
	}

	dhtStore, err := openANSProcessDHTDatastore(os.Getenv("PER_ANS_CONSUMER_STORE"))
	if err != nil {
		t.Fatal(err)
	}
	defer dhtStore.Close()
	router, err := NewANSKademliaRouter(ctx, ANSKademliaConfig{
		Host: h, Datastore: dhtStore, BootstrapPeers: bootstrapPeers, Mode: dht.ModeServer,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer router.Close()
	if err := router.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	waitForANSRouterPeer(t, ctx, router)

	if os.Getenv("PER_ANS_MODE") == "bootstrap" || os.Getenv("PER_ANS_MODE") == "custodian" {
		if err := os.WriteFile(os.Getenv("PER_ANS_READY"), []byte("ready"), 0o600); err != nil {
			t.Fatal(err)
		}
		if os.Getenv("PER_ANS_MODE") == "bootstrap" {
			waitANSProcessStop(t)
			return
		}
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			switch scanner.Text() {
			case "verify":
				value, err := router.GetValue(ctx, "/ans/sales.app.ans")
				result := "ok"
				if err != nil {
					result = "error: " + err.Error()
				} else if err := (ansKademliaValidator{}).Validate("/ans/sales.app.ans", value); err != nil {
					result = "error: " + err.Error()
				} else {
					// PutValue writes locally before attempting network replication.
					// Verify the durable local copy even if the publisher is offline.
					_ = router.PutValue(ctx, "/ans/sales.app.ans", value)
					stored, storeErr := router.GetValue(ctx, "/ans/sales.app.ans")
					if storeErr != nil {
						result = "error: custodian did not retain local signed record: " + storeErr.Error()
					} else if err := (ansKademliaValidator{}).Validate("/ans/sales.app.ans", stored); err != nil {
						result = "error: custodian retained invalid signed record: " + err.Error()
					} else if !bytes.Equal(stored, value) {
						result = "error: custodian retained a different signed record"
					}
				}
				if err := os.WriteFile(filepath.Join(filepath.Dir(os.Getenv("PER_ANS_CONSUMER_STORE")), "first-consumer.verified"), []byte(result), 0o600); err != nil {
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

func openANSProcessDHTDatastore(path string) (datastore.Batching, error) {
	return pebbleds.NewDatastore(path, pebbleds.WithPebbleWriteOptions(pebble.Sync))
}
