package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const defaultMaxMessageBytes = 4 * 1024 * 1024

type StdioConfig struct {
	Command         string
	Args            []string
	Dir             string
	Env             []string
	Stderr          io.Writer
	MaxMessageBytes int
}

type stdioPending struct {
	result chan stdioReply
}

type stdioReply struct {
	result json.RawMessage
	err    error
}

// StdioTransport owns one child process and multiplexes JSON-RPC requests over
// its stdin/stdout pipes. The command is executed directly, never through a shell.
type StdioTransport struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	writeMu   sync.Mutex
	mu        sync.Mutex
	pending   map[uint64]stdioPending
	nextID    atomic.Uint64
	maxBytes  int
	waitDone  chan struct{}
	closeOnce sync.Once
	closed    bool
}

// NewStdioTransport starts a local MCP server process. The supplied context
// controls the child process lifetime; callers should pass a context whose
// lifetime covers all requests made through this transport.
func NewStdioTransport(ctx context.Context, config StdioConfig) (*StdioTransport, error) {
	if ctx == nil || strings.TrimSpace(config.Command) == "" {
		return nil, fmt.Errorf("arkea MCP stdio: context and executable command are required")
	}
	maxBytes := config.MaxMessageBytes
	if maxBytes == 0 {
		maxBytes = defaultMaxMessageBytes
	}
	if maxBytes < 1024 || maxBytes > 64*1024*1024 {
		return nil, fmt.Errorf("arkea MCP stdio: message limit must be between 1 KiB and 64 MiB")
	}
	cmd := exec.CommandContext(ctx, config.Command, config.Args...)
	cmd.Dir = config.Dir
	if len(config.Env) > 0 {
		cmd.Env = append(os.Environ(), config.Env...)
	}
	if config.Stderr != nil {
		cmd.Stderr = config.Stderr
	} else {
		cmd.Stderr = io.Discard
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("arkea MCP stdio: create stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("arkea MCP stdio: create stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("arkea MCP stdio: start %q: %w", config.Command, err)
	}
	transport := &StdioTransport{
		cmd: cmd, stdin: stdin, pending: make(map[uint64]stdioPending),
		maxBytes: maxBytes, waitDone: make(chan struct{}),
	}
	go transport.readLoop(stdout)
	go func() {
		err := cmd.Wait()
		if err != nil {
			transport.failPending(fmt.Errorf("arkea MCP stdio: server process exited: %v", err))
		}
		close(transport.waitDone)
	}()
	return transport, nil
}

func (t *StdioTransport) Request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if t == nil || ctx == nil || strings.TrimSpace(method) == "" {
		return nil, fmt.Errorf("arkea MCP stdio: context and method are required")
	}
	id := t.nextID.Add(1)
	pending := stdioPending{result: make(chan stdioReply, 1)}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil, fmt.Errorf("arkea MCP stdio: transport is closed")
	}
	t.pending[id] = pending
	t.mu.Unlock()

	request := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		request["params"] = params
	}
	if err := t.write(request); err != nil {
		t.removePending(id)
		return nil, err
	}
	select {
	case reply := <-pending.result:
		return reply.result, reply.err
	case <-ctx.Done():
		t.removePending(id)
		return nil, ctx.Err()
	}
}

func (t *StdioTransport) Notify(ctx context.Context, method string, params any) error {
	if t == nil || ctx == nil || strings.TrimSpace(method) == "" {
		return fmt.Errorf("arkea MCP stdio: context and notification method are required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	notification := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		notification["params"] = params
	}
	return t.write(notification)
}

func (t *StdioTransport) write(value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("arkea MCP stdio: encode request: %w", err)
	}
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	t.mu.Lock()
	closed := t.closed
	t.mu.Unlock()
	if closed {
		return fmt.Errorf("arkea MCP stdio: transport is closed")
	}
	if _, err := t.stdin.Write(append(encoded, '\n')); err != nil {
		return fmt.Errorf("arkea MCP stdio: write request: %w", err)
	}
	return nil
}

func (t *StdioTransport) readLoop(stdout io.Reader) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4096), t.maxBytes)
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(line, &envelope); err != nil {
			t.failPending(fmt.Errorf("arkea MCP stdio: malformed JSON-RPC response"))
			continue
		}
		var version string
		if err := json.Unmarshal(envelope["jsonrpc"], &version); err != nil || version != "2.0" {
			t.failPending(fmt.Errorf("arkea MCP stdio: invalid JSON-RPC version"))
			continue
		}
		rawID := envelope["id"]
		if len(rawID) == 0 {
			if len(envelope["method"]) > 0 {
				// Server notifications are valid JSON-RPC messages. This client
				// currently records no notification stream, so it safely ignores them.
				continue
			}
			t.failPending(fmt.Errorf("arkea MCP stdio: response is missing an ID"))
			continue
		}
		if len(envelope["method"]) > 0 {
			// Server-initiated requests use a separate ID space. Do not confuse
			// them with responses to client requests, even if numeric IDs collide.
			_ = t.write(map[string]any{
				"jsonrpc": "2.0", "id": rawID,
				"error": map[string]any{"code": -32601, "message": "Client method not supported"},
			})
			continue
		}
		var id uint64
		if err := json.Unmarshal(rawID, &id); err != nil || id == 0 {
			t.failPending(fmt.Errorf("arkea MCP stdio: invalid response ID"))
			continue
		}
		t.mu.Lock()
		pending, ok := t.pending[id]
		if ok {
			delete(t.pending, id)
		}
		t.mu.Unlock()
		if !ok {
			if len(envelope["method"]) > 0 {
				_ = t.write(map[string]any{
					"jsonrpc": "2.0", "id": rawID,
					"error": map[string]any{"code": -32601, "message": "Client method not supported"},
				})
			}
			continue
		}
		if rawError := envelope["error"]; len(rawError) > 0 && string(rawError) != "null" {
			var remoteError struct {
				Code    int
				Message string
			}
			_ = json.Unmarshal(rawError, &remoteError)
			pending.result <- stdioReply{err: fmt.Errorf("remote MCP error %d: %s", remoteError.Code, remoteError.Message)}
			continue
		}
		rawResult := envelope["result"]
		if len(rawResult) == 0 {
			pending.result <- stdioReply{err: fmt.Errorf("arkea MCP stdio: response has neither result nor error")}
			continue
		}
		pending.result <- stdioReply{result: append(json.RawMessage(nil), rawResult...)}
	}
	if err := scanner.Err(); err != nil {
		t.failPending(fmt.Errorf("arkea MCP stdio: read response: %w", err))
	} else {
		t.failPending(io.EOF)
	}
}

func (t *StdioTransport) removePending(id uint64) {
	t.mu.Lock()
	delete(t.pending, id)
	t.mu.Unlock()
}

func (t *StdioTransport) failPending(err error) {
	t.mu.Lock()
	pending := t.pending
	t.pending = make(map[uint64]stdioPending)
	t.mu.Unlock()
	for _, request := range pending {
		request.result <- stdioReply{err: err}
	}
}

// Close stops the child process and waits for its exit. It is safe to call more
// than once and serializes shutdown with pending request registration.
func (t *StdioTransport) Close() error {
	if t == nil {
		return nil
	}
	t.closeOnce.Do(func() {
		t.mu.Lock()
		t.closed = true
		t.mu.Unlock()
		_ = t.stdin.Close()
		select {
		case <-t.waitDone:
		case <-time.After(2 * time.Second):
			if t.cmd.Process != nil {
				_ = t.cmd.Process.Kill()
			}
			<-t.waitDone
		}
	})
	return nil
}
