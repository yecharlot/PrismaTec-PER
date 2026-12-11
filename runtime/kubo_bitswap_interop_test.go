package per

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

// TestKuboBitswapInterop is enabled in the dedicated Kubo CI job. It exercises
// both directions against an actual Kubo daemon rather than another Go library.
func TestKuboBitswapInterop(t *testing.T) {
	bin := os.Getenv("PER_KUBO_BIN")
	if bin == "" {
		t.Skip("PER_KUBO_BIN is not set; run the dedicated Kubo interoperability workflow")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	t.Run("native-client-fetches-from-kubo", func(t *testing.T) {
		kubo := startKuboInteropNode(t, ctx, bin)
		payload := []byte("Kubo v0.43.1 provider -> native PER Bitswap client")
		inputPath := filepath.Join(t.TempDir(), "kubo-provider-block.bin")
		if err := os.WriteFile(inputPath, payload, 0o600); err != nil {
			t.Fatal(err)
		}
		cid, err := kubo.command(ctx, []string{"block", "put", "--cid-codec=raw", inputPath}, nil)
		if err != nil {
			t.Fatalf("Kubo block put: %v", err)
		}
		cid = strings.TrimSpace(cid)

		info := kubo.peerInfo(ctx, t)
		consumer, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
		if err != nil {
			t.Fatal(err)
		}
		defer consumer.Close()
		store, err := OpenIPFSStore(filepath.Join(t.TempDir(), "native-consumer"))
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		engine, err := NewNativeBitswapEngine(consumer, store, 4)
		if err != nil {
			t.Fatal(err)
		}
		if err := engine.Start(); err != nil {
			t.Fatal(err)
		}
		defer engine.Close()
		if err := consumer.Connect(ctx, info); err != nil {
			t.Fatalf("connect to Kubo provider: %v", err)
		}
		got, err := engine.GetBlock(ctx, info.ID, cid)
		if err != nil {
			t.Fatalf("native PER could not fetch Kubo block: %v", err)
		}
		if !bytes.Equal(got, payload) {
			t.Fatalf("native PER payload = %q, want %q", got, payload)
		}
	})

	t.Run("kubo-client-fetches-from-native-provider", func(t *testing.T) {
		kubo := startKuboInteropNode(t, ctx, bin)
		provider, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
		if err != nil {
			t.Fatal(err)
		}
		defer provider.Close()
		store, err := OpenIPFSStore(filepath.Join(t.TempDir(), "native-provider"))
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		payload := []byte("native PER Bitswap provider -> Kubo v0.43.1 client")
		cid, err := store.PutBlock(ctx, payload)
		if err != nil {
			t.Fatal(err)
		}
		engine, err := NewNativeBitswapEngine(provider, store, 4)
		if err != nil {
			t.Fatal(err)
		}
		if err := engine.Start(); err != nil {
			t.Fatal(err)
		}
		defer engine.Close()

		connected := false
		var connectErrors []string
		for _, address := range provider.Addrs() {
			full := address.Encapsulate(ma.StringCast("/p2p/" + provider.ID().String()))
			if _, err := kubo.command(ctx, []string{"swarm", "connect", full.String()}, nil); err == nil {
				connected = true
				break
			} else {
				connectErrors = append(connectErrors, err.Error())
			}
		}
		if !connected {
			t.Fatalf("Kubo could not connect to native PER provider: %s", strings.Join(connectErrors, " | "))
		}
		got, err := kubo.command(ctx, []string{"block", "get", cid}, nil)
		if err != nil {
			t.Fatalf("Kubo could not fetch native PER block: %v", err)
		}
		if !bytes.Equal([]byte(got), payload) {
			t.Fatalf("Kubo payload = %q, want %q", got, payload)
		}
	})
}

type kuboInteropNode struct {
	bin     string
	env     []string
	apiAddr string
}

func startKuboInteropNode(t *testing.T, parent context.Context, bin string) *kuboInteropNode {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "kubo-repo")
	env := append(os.Environ(), "IPFS_PATH="+repo)
	run := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(parent, bin, args...)
		cmd.Env = env
		return cmd.CombinedOutput()
	}
	if output, err := run("init", "--empty-repo=true"); err != nil {
		t.Fatalf("initialize Kubo repo: %v: %s", err, output)
	}
	apiPort := freeTCPPort(t)
	swarmPort := freeTCPPort(t)
	for swarmPort == apiPort {
		swarmPort = freeTCPPort(t)
	}
	configPath := filepath.Join(repo, "config")
	configBytes, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err := json.Unmarshal(configBytes, &config); err != nil {
		t.Fatal(err)
	}
	addresses, ok := config["Addresses"].(map[string]any)
	if !ok {
		t.Fatal("Kubo config has no Addresses object")
	}
	addresses["API"] = fmt.Sprintf("/ip4/127.0.0.1/tcp/%d", apiPort)
	addresses["Swarm"] = []any{fmt.Sprintf("/ip4/127.0.0.1/tcp/%d", swarmPort)}
	config["Bootstrap"] = []any{}
	if err := os.WriteFile(configPath, mustJSON(t, config), 0o600); err != nil {
		t.Fatal(err)
	}

	logPath := filepath.Join(repo, "daemon.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	nodeCtx, cancel := context.WithCancel(parent)
	cmd := exec.CommandContext(nodeCtx, bin, "daemon")
	cmd.Env = env
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	node := &kuboInteropNode{bin: bin, env: env, apiAddr: fmt.Sprintf("http://127.0.0.1:%d", apiPort)}
	if err := cmd.Start(); err != nil {
		cancel()
		_ = logFile.Close()
		t.Fatalf("start Kubo daemon: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		_ = logFile.Close()
	})
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		probeCtx, probeCancel := context.WithTimeout(parent, 500*time.Millisecond)
		request, requestErr := http.NewRequestWithContext(probeCtx, http.MethodPost, node.apiAddr+"/api/v0/id", nil)
		var probeErr error
		if requestErr != nil {
			probeErr = requestErr
		} else {
			response, requestErr := http.DefaultClient.Do(request)
			if requestErr != nil {
				probeErr = requestErr
			} else {
				_, _ = io.Copy(io.Discard, response.Body)
				_ = response.Body.Close()
				if response.StatusCode < 200 || response.StatusCode >= 300 {
					probeErr = fmt.Errorf("Kubo API readiness returned HTTP %d", response.StatusCode)
				}
			}
		}
		probeCancel()
		if probeErr == nil {
			return node
		}
		select {
		case <-parent.Done():
			t.Fatalf("Kubo daemon did not become ready: %v", parent.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
	cancel()
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	_ = cmd.Wait()
	_ = logFile.Close()
	daemonLog, _ := os.ReadFile(logPath)
	t.Fatalf("Kubo daemon did not become ready within 20 seconds (API %s, swarm port %d): %s", node.apiAddr, swarmPort, strings.TrimSpace(string(daemonLog)))
	return nil
}

func (n *kuboInteropNode) command(ctx context.Context, args []string, stdin []byte) (string, error) {
	cmd := exec.CommandContext(ctx, n.bin, args...)
	cmd.Env = n.env
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		return string(output), fmt.Errorf("%s: %w: %s", strings.Join(args, " "), err, output)
	}
	return string(output), nil
}

func (n *kuboInteropNode) peerInfo(ctx context.Context, t *testing.T) peer.AddrInfo {
	t.Helper()
	output, err := n.command(ctx, []string{"id", "--format=<id>\\n<addrs>\\n"}, nil)
	if err != nil {
		t.Fatalf("read Kubo peer info: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) < 2 {
		t.Fatalf("unexpected Kubo peer info: %q", output)
	}
	info := peer.AddrInfo{}
	info.ID, err = peer.Decode(strings.TrimSpace(lines[0]))
	if err != nil {
		t.Fatalf("decode Kubo peer ID: %v", err)
	}
	for _, line := range lines[1:] {
		address, parseErr := ma.NewMultiaddr(strings.TrimSpace(line))
		if parseErr != nil {
			continue
		}
		withoutPeer, peerID := peer.SplitAddr(address)
		if peerID != "" && peerID != info.ID {
			continue
		}
		info.Addrs = append(info.Addrs, withoutPeer)
	}
	if len(info.Addrs) == 0 {
		t.Fatalf("Kubo returned no usable swarm addresses: %q", output)
	}
	return info
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}
