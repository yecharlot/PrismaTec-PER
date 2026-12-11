package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const subprocessHelperEnv = "PER_LAN_VALIDATION_HELPER"

type helperProcess struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	lines  chan string
	stderr *bytes.Buffer
}

func helperCommand(ctx context.Context, mode string, args ...string) *exec.Cmd {
	encoded, err := json.Marshal(args)
	if err != nil {
		panic(err)
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPERSubprocessHelper$")
	cmd.Env = append(os.Environ(),
		subprocessHelperEnv+"=1",
		"PER_LAN_VALIDATION_MODE="+mode,
		"PER_LAN_VALIDATION_ARGS="+string(encoded),
	)
	return cmd
}

// TestPERSubprocessHelper is the child-process entry point used by the
// integration test below. It is inert during ordinary package test execution.
func TestPERSubprocessHelper(t *testing.T) {
	if os.Getenv(subprocessHelperEnv) != "1" {
		return
	}
	var args []string
	if err := json.Unmarshal([]byte(os.Getenv("PER_LAN_VALIDATION_ARGS")), &args); err != nil {
		t.Fatalf("decode helper arguments: %v", err)
	}
	var err error
	switch os.Getenv("PER_LAN_VALIDATION_MODE") {
	case "serve":
		err = runServe(args)
	case "sync":
		err = runSync(args)
	default:
		t.Fatalf("unknown helper mode %q", os.Getenv("PER_LAN_VALIDATION_MODE"))
	}
	if err != nil {
		t.Fatalf("helper %s: %v", os.Getenv("PER_LAN_VALIDATION_MODE"), err)
	}
}

func startProviderProcess(ctx context.Context, storeDir, keyPath, root string) (*helperProcess, string, string, string, error) {
	cmd := helperCommand(ctx, "serve",
		"--discovery", "static",
		"--store", storeDir,
		"--key", keyPath,
		"--root", root,
		"--node", "provider-subprocess",
		"--listen", "/ip4/127.0.0.1/tcp/0",
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, "", "", "", err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, "", "", "", err
	}
	stderr := &bytes.Buffer{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, "", "", "", err
	}
	lines := make(chan string, 64)
	process := &helperProcess{cmd: cmd, stdin: stdin, lines: lines, stderr: stderr}
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		if scanErr := scanner.Err(); scanErr != nil {
			lines <- "SCANNER_ERROR=" + scanErr.Error()
		}
	}()

	var peerID, address, version string
	var output []string
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	for peerID == "" || address == "" || version == "" {
		select {
		case line, ok := <-lines:
			if !ok {
				return process, "", "", "", fmt.Errorf("provider exited before ready; output=%s stderr=%s", strings.Join(output, " | "), stderr.String())
			}
			output = append(output, line)
			if strings.HasPrefix(line, "PEERID=") {
				peerID = strings.TrimPrefix(line, "PEERID=")
			}
			if strings.HasPrefix(line, "MULTIADDR=") {
				address = strings.TrimPrefix(line, "MULTIADDR=")
			}
			if strings.HasPrefix(line, "VERSION=") {
				version = strings.TrimPrefix(line, "VERSION=")
			}
		case <-timer.C:
			_ = stdin.Close()
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return process, "", "", "", fmt.Errorf("provider readiness timed out; output=%s stderr=%s", strings.Join(output, " | "), stderr.String())
		case <-ctx.Done():
			_ = stdin.Close()
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return process, "", "", "", ctx.Err()
		}
	}
	return process, peerID, address, version, nil
}

func (p *helperProcess) waitForLine(t *testing.T, prefix string, timeout time.Duration) string {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case line, ok := <-p.lines:
			if !ok {
				t.Fatalf("provider exited before %q; stderr=%s", prefix, p.stderr.String())
			}
			if strings.HasPrefix(line, prefix) {
				return line
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for provider output %q; stderr=%s", prefix, p.stderr.String())
		}
	}
}

func (p *helperProcess) advance(t *testing.T, version int) {
	t.Helper()
	if _, err := fmt.Fprintf(p.stdin, "advance %d\n", version); err != nil {
		t.Fatalf("send provider advance %d: %v", version, err)
	}
	line := p.waitForLine(t, "PUBLISHED_VERSION=", 15*time.Second)
	want := fmt.Sprintf("PUBLISHED_VERSION=%d COUNTER=%d", version, version)
	if line != want {
		t.Fatalf("provider advance output=%q, want %q", line, want)
	}
}

func (p *helperProcess) stop(t *testing.T) {
	t.Helper()
	_ = p.stdin.Close()
	done := make(chan error, 1)
	go func() { done <- p.cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("provider process exit: %v; stderr=%s", err, p.stderr.String())
		}
	case <-time.After(15 * time.Second):
		_ = p.cmd.Process.Kill()
		_ = p.cmd.Wait()
		t.Fatalf("provider process did not stop; stderr=%s", p.stderr.String())
	}
}

func runConsumerProcess(ctx context.Context, storeDir, root, peerID, address string) (string, error) {
	cmd := helperCommand(ctx, "sync",
		"--discovery", "static",
		"--store", storeDir,
		"--root", root,
		"--provider", peerID,
		"--provider-addr", address,
		"--node", "consumer-subprocess",
		"--listen", "/ip4/127.0.0.1/tcp/0",
	)
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func assertSyncOutput(t *testing.T, output string, version int) {
	t.Helper()
	for _, expected := range []string{
		"SYNC_OK=true",
		fmt.Sprintf("VERSION=%d", version),
		fmt.Sprintf("COUNTER=%d", version),
		fmt.Sprintf("HISTORY=%d", version),
	} {
		if !strings.Contains(output, expected) {
			t.Fatalf("consumer output missing %q: %s", expected, output)
		}
	}
}

// TestTwoProcessSyncCatchUpAndProviderRestart verifies the actual process
// boundary: independent provider/consumer processes, persistent stores, offline
// catch-up, and provider identity continuity after a full process restart.
func TestTwoProcessSyncCatchUpAndProviderRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	root := "per-two-process-subprocess-validation"
	providerStore := filepath.Join(t.TempDir(), "provider-store")
	providerKey := filepath.Join(t.TempDir(), "provider.key")
	consumerStore := filepath.Join(t.TempDir(), "consumer-store")

	provider, peerID, address, providerVersion, err := startProviderProcess(ctx, providerStore, providerKey, root)
	if err != nil {
		t.Fatal(err)
	}
	if providerVersion != "1" {
		t.Fatalf("initial provider version=%s, want 1", providerVersion)
	}
	defer func() {
		if provider.cmd.ProcessState == nil {
			_ = provider.stdin.Close()
			_ = provider.cmd.Process.Kill()
			_ = provider.cmd.Wait()
		}
	}()

	initial, err := runConsumerProcess(ctx, consumerStore, root, peerID, address)
	if err != nil {
		t.Fatalf("initial consumer process failed: %v; output=%s", err, initial)
	}
	assertSyncOutput(t, initial, 1)

	// The consumer process has exited. Advance the provider while the consumer
	// is offline, then start a fresh consumer process using its persisted store.
	provider.advance(t, 2)
	provider.advance(t, 3)
	catchUp, err := runConsumerProcess(ctx, consumerStore, root, peerID, address)
	if err != nil {
		t.Fatalf("consumer catch-up process failed: %v; output=%s", err, catchUp)
	}
	assertSyncOutput(t, catchUp, 3)

	provider.stop(t)
	restarted, restartedPeerID, restartedAddress, restartedVersion, err := startProviderProcess(ctx, providerStore, providerKey, root)
	if err != nil {
		t.Fatal(err)
	}
	provider = restarted
	if restartedPeerID != peerID {
		t.Fatalf("provider identity changed after restart: before=%s after=%s", peerID, restartedPeerID)
	}
	if restartedAddress == "" {
		t.Fatal("restarted provider did not publish a dialable address")
	}
	if restartedVersion != "3" {
		t.Fatalf("restarted provider version=%s, want 3", restartedVersion)
	}

	afterRestart, err := runConsumerProcess(ctx, consumerStore, root, peerID, restartedAddress)
	if err != nil {
		t.Fatalf("consumer sync after provider restart failed: %v; output=%s", err, afterRestart)
	}
	assertSyncOutput(t, afterRestart, 3)
}
