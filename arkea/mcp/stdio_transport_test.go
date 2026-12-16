package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestStdioTransportHelperProcess(t *testing.T) {
	if os.Getenv("ARKEA_MCP_HELPER") != "1" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	writer := bufio.NewWriter(os.Stdout)
	for scanner.Scan() {
		var request map[string]json.RawMessage
		if json.Unmarshal(scanner.Bytes(), &request) != nil {
			os.Exit(2)
		}
		method := ""
		_ = json.Unmarshal(request["method"], &method)
		if len(request["id"]) == 0 {
			continue
		}
		if method == "initialize" {
			_, _ = fmt.Fprintln(writer, `{"jsonrpc":"2.0","method":"notifications/message","params":{}}`)
			_ = writer.Flush()
		}
		var result any
		switch method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": ClientProtocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]string{"name": "stdio-helper", "version": "0.1"},
			}
		case "tools/list":
			result = map[string]any{"tools": []any{
				map[string]any{"name": "echo", "inputSchema": map[string]any{
					"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}},
					"required": []string{"text"}, "additionalProperties": false,
				}},
			}}
		case "tools/call":
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "echoed"}}, "isError": false}
		default:
			result = map[string]any{}
		}
		encoded, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": request["id"], "result": result})
		if err != nil {
			os.Exit(3)
		}
		if _, err := fmt.Fprintln(writer, string(encoded)); err != nil {
			os.Exit(4)
		}
		if err := writer.Flush(); err != nil {
			os.Exit(5)
		}
	}
	os.Exit(0)
}

func TestClientDiscoversAndInvokesThroughRealStdioProcess(t *testing.T) {
	ctx := context.Background()
	transport, err := NewStdioTransport(ctx, StdioConfig{
		Command: os.Args[0],
		Args:    []string{"-test.run=TestStdioTransportHelperProcess"},
		Env:     []string{"ARKEA_MCP_HELPER=1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	descriptor, err := client.RegisterServer(ctx, "local-helper", transport, []ToolGrant{
		{ServerID: "local-helper", ToolName: "echo"},
	})
	if err != nil {
		_ = transport.Close()
		t.Fatal(err)
	}
	if descriptor.Name != "stdio-helper" {
		t.Fatalf("unexpected helper identity: %+v", descriptor)
	}
	observation, err := client.CallTool(ctx, "local-helper", "echo", json.RawMessage("{\"text\":\"hello\"}"))
	if err != nil {
		_ = client.Close()
		t.Fatal(err)
	}
	if observation.ServerName != "stdio-helper" || observation.ToolName != "echo" || observation.IsError {
		t.Fatalf("unexpected stdio observation: %+v", observation)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestStdioTransportRejectsInvalidConfigurationAndClosedUse(t *testing.T) {
	if _, err := NewStdioTransport(context.Background(), StdioConfig{}); err == nil {
		t.Fatal("expected empty command to fail")
	}
	if _, err := NewStdioTransport(context.Background(), StdioConfig{Command: os.Args[0], MaxMessageBytes: 512}); err == nil {
		t.Fatal("expected too-small message limit to fail")
	}
	transport, err := NewStdioTransport(context.Background(), StdioConfig{
		Command: os.Args[0],
		Args:    []string{"-test.run=TestStdioTransportHelperProcess"},
		Env:     []string{"ARKEA_MCP_HELPER=1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := transport.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := transport.Request(context.Background(), "ping", nil); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("expected request after close to fail, got %v", err)
	}
}
