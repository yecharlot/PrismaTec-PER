package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
)

type fakeTransport struct {
	mu        sync.Mutex
	responses map[string]json.RawMessage
	sequences map[string][]json.RawMessage
	requests  []string
	closed    bool
	notifyErr error
}

func (f *fakeTransport) Request(_ context.Context, method string, _ any) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, method)
	if queue := f.sequences[method]; len(queue) > 0 {
		response := queue[0]
		f.sequences[method] = queue[1:]
		return append(json.RawMessage(nil), response...), nil
	}
	response, ok := f.responses[method]
	if !ok {
		return nil, errors.New("unexpected method: " + method)
	}
	return append(json.RawMessage(nil), response...), nil
}

func (f *fakeTransport) Notify(_ context.Context, method string, _ any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, method)
	return f.notifyErr
}

func (f *fakeTransport) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	return nil
}

func validFakeTransport() *fakeTransport {
	return &fakeTransport{responses: map[string]json.RawMessage{
		"initialize": json.RawMessage(`{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"research-source","version":"1.2.0"}}`),
		"tools/list": json.RawMessage(`{"tools":[{"name":"lookup","description":"Read-only lookup","inputSchema":{"type":"object","properties":{"query":{"type":"string"}},"required":["query"],"additionalProperties":false}}]}`),
		"tools/call": json.RawMessage(`{"content":[{"type":"text","text":"untrusted result"}],"structuredContent":{"value":"candidate"},"isError":false}`),
	}}
}

func TestClientDiscoversAndInvokesOnlyGrantedTools(t *testing.T) {
	client := NewClient()
	transport := validFakeTransport()
	descriptor, err := client.RegisterServer(context.Background(), "catalog", transport, []ToolGrant{
		{ServerID: "catalog", ToolName: "lookup"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if descriptor.Name != "research-source" || len(descriptor.Tools) != 1 {
		t.Fatalf("unexpected discovery descriptor: %+v", descriptor)
	}
	observation, err := client.CallTool(context.Background(), "catalog", "lookup", json.RawMessage(`{"query":"test"}`))
	if err != nil {
		t.Fatal(err)
	}
	if observation.ServerID != "catalog" || observation.ServerName != "research-source" ||
		observation.ToolName != "lookup" || observation.IsError || observation.InvocationID == "" {
		t.Fatalf("unexpected observation metadata: %+v", observation)
	}
	var content []map[string]any
	if err := json.Unmarshal(observation.Content, &content); err != nil || len(content) != 1 {
		t.Fatalf("expected preserved content array, got %s (%v)", observation.Content, err)
	}
	var structured map[string]any
	if err := json.Unmarshal(observation.Structured, &structured); err != nil || structured["value"] != "candidate" {
		t.Fatalf("expected preserved structured content, got %s (%v)", observation.Structured, err)
	}
}

func TestClientRejectsUnGrantedToolAndInvalidArguments(t *testing.T) {
	client := NewClient()
	if _, err := client.RegisterServer(context.Background(), "catalog", validFakeTransport(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := client.CallTool(context.Background(), "catalog", "lookup", json.RawMessage(`{"query":"test"}`)); err == nil {
		t.Fatal("expected invocation without explicit grant to fail")
	}
	if _, err := client.CallTool(context.Background(), "catalog", "lookup", json.RawMessage(`["not","an","object"]`)); err == nil {
		t.Fatal("expected non-object arguments to fail")
	}
	if _, err := client.CallTool(context.Background(), "catalog", "lookup", json.RawMessage(`{invalid}`)); err == nil {
		t.Fatal("expected malformed JSON arguments to fail")
	}
	if _, err := client.CallTool(context.Background(), "catalog", "lookup", json.RawMessage(`{}`)); err == nil {
		t.Fatal("expected missing required argument to fail")
	}
	if _, err := client.CallTool(context.Background(), "catalog", "lookup", json.RawMessage(`{"query":7}`)); err == nil {
		t.Fatal("expected argument type mismatch to fail")
	}
	if _, err := client.CallTool(context.Background(), "catalog", "lookup", json.RawMessage(`{"query":"ok","unexpected":true}`)); err == nil {
		t.Fatal("expected undeclared argument to fail")
	}
}

func TestClientRejectsMalformedDiscoveryAndUnsupportedProtocol(t *testing.T) {
	t.Run("unsupported protocol", func(t *testing.T) {
		transport := validFakeTransport()
		transport.responses["initialize"] = json.RawMessage(`{"protocolVersion":"1900-01-01","capabilities":{},"serverInfo":{"name":"x","version":"1"}}`)
		client := NewClient()
		if _, err := client.RegisterServer(context.Background(), "bad", transport, nil); err == nil {
			t.Fatal("expected unsupported protocol to fail")
		}
		if len(client.Servers()) != 0 {
			t.Fatal("failed discovery must not register the server")
		}
	})
	t.Run("malformed schema", func(t *testing.T) {
		transport := validFakeTransport()
		transport.responses["tools/list"] = json.RawMessage(`{"tools":[{"name":"lookup","inputSchema":{"type":"string"}}]}`)
		client := NewClient()
		if _, err := client.RegisterServer(context.Background(), "bad", transport, nil); err == nil {
			t.Fatal("expected non-object schema to fail")
		}
		if len(client.Servers()) != 0 {
			t.Fatal("failed discovery must not register the server")
		}
	})
	t.Run("grant for unknown tool", func(t *testing.T) {
		client := NewClient()
		_, err := client.RegisterServer(context.Background(), "catalog", validFakeTransport(), []ToolGrant{
			{ServerID: "catalog", ToolName: "admin.delete"},
		})
		if err == nil {
			t.Fatal("expected grant for undiscovered tool to fail")
		}
	})
}

func TestClientSerializesCallsAndClosesTransports(t *testing.T) {
	client := NewClient()
	transport := validFakeTransport()
	if _, err := client.RegisterServer(context.Background(), "catalog", transport, []ToolGrant{
		{ServerID: "catalog", ToolName: "lookup"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	if !transport.closed {
		t.Fatal("expected registered transport to be closed")
	}
	if len(client.Servers()) != 0 {
		t.Fatal("expected close to clear registry")
	}
	rejectedTransport := validFakeTransport()
	if _, err := client.RegisterServer(context.Background(), "late", rejectedTransport, nil); err == nil {
		t.Fatal("expected registration after client close to fail")
	}
	if rejectedTransport.closed {
		t.Fatal("failed registration must leave transport ownership with caller")
	}
}

func TestClientHonorsAdvertisedToolCapability(t *testing.T) {
	transport := &fakeTransport{responses: map[string]json.RawMessage{
		"initialize": json.RawMessage(`{"protocolVersion":"2025-11-25","capabilities":{},"serverInfo":{"name":"resource-only","version":"1"}}`),
	}}
	client := NewClient()
	descriptor, err := client.RegisterServer(context.Background(), "resource-only", transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(descriptor.Tools) != 0 {
		t.Fatalf("server without tools capability must expose no tools: %+v", descriptor.Tools)
	}
	transport.mu.Lock()
	defer transport.mu.Unlock()
	for _, method := range transport.requests {
		if method == "tools/list" {
			t.Fatal("client requested tools/list without advertised tools capability")
		}
	}
}

func TestClientRejectsNonArrayToolContent(t *testing.T) {
	client := NewClient()
	transport := validFakeTransport()
	transport.responses["tools/call"] = json.RawMessage(`{"content":"not-an-array","isError":false}`)
	if _, err := client.RegisterServer(context.Background(), "catalog", transport, []ToolGrant{
		{ServerID: "catalog", ToolName: "lookup"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.CallTool(context.Background(), "catalog", "lookup", json.RawMessage(`{"query":"test"}`)); err == nil {
		t.Fatal("expected non-array MCP content to be rejected")
	}
}

func TestClientPaginatesToolDiscovery(t *testing.T) {
	transport := validFakeTransport()
	transport.sequences = map[string][]json.RawMessage{
		"tools/list": {
			json.RawMessage("{\"tools\":[{\"name\":\"lookup\",\"inputSchema\":{\"type\":\"object\"}}],\"nextCursor\":\"page-2\"}"),
			json.RawMessage("{\"tools\":[{\"name\":\"search\",\"inputSchema\":{\"type\":\"object\"}}]}"),
		},
	}
	client := NewClient()
	descriptor, err := client.RegisterServer(context.Background(), "catalog", transport, []ToolGrant{
		{ServerID: "catalog", ToolName: "search"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(descriptor.Tools) != 2 || descriptor.Tools[0].Name != "lookup" || descriptor.Tools[1].Name != "search" {
		t.Fatalf("expected tools from both pages, got %+v", descriptor.Tools)
	}
}

func TestClientRejectsRepeatedToolDiscoveryCursor(t *testing.T) {
	transport := validFakeTransport()
	page := json.RawMessage("{\"tools\":[],\"nextCursor\":\"same\"}")
	transport.sequences = map[string][]json.RawMessage{
		"tools/list": {page, page},
	}
	client := NewClient()
	if _, err := client.RegisterServer(context.Background(), "catalog", transport, nil); err == nil {
		t.Fatal("expected repeated pagination cursor to fail closed")
	}
}
