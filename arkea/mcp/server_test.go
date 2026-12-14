package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestServeInitializesAndListsTools(t *testing.T) {
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	}, "\n")
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil { t.Fatal(err) }
	lines := strings.Split(strings.TrimSpace(output.String()),"\n")
	if len(lines)!=2 { t.Fatalf("responses=%d, want initialize and tools/list",len(lines)) }
	var init map[string]any
	if err:=json.Unmarshal([]byte(lines[0]),&init); err!=nil { t.Fatal(err) }
	result:=init["result"].(map[string]any)
	if result["protocolVersion"]!=ProtocolVersion { t.Fatalf("unexpected protocol: %v",result["protocolVersion"]) }
	var listed map[string]any
	if err:=json.Unmarshal([]byte(lines[1]),&listed); err!=nil { t.Fatal(err) }
	tools:=listed["result"].(map[string]any)["tools"].([]any)
	if len(tools)!=3 { t.Fatalf("tools=%d, want 3 read/proposal tools",len(tools)) }
	for _, raw:=range tools {
		name:=raw.(map[string]any)["name"].(string)
		if strings.Contains(name,"commit") || strings.Contains(name,"custody") { t.Fatalf("unsafe authority tool exposed: %s",name) }
	}
}

func TestCallDescribeReturnsAuthorityBoundary(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":"d","method":"tools/call","params":{"name":"arkea.describe","arguments":{}}}`
	var output bytes.Buffer
	if err:=NewServer().Serve(context.Background(),strings.NewReader(input),&output); err!=nil { t.Fatal(err) }
	var response map[string]any
	if err:=json.Unmarshal(bytes.TrimSpace(output.Bytes()),&response); err!=nil { t.Fatal(err) }
	content:=response["result"].(map[string]any)["structuredContent"].(map[string]any)
	if content["isLLM"]!=false || content["authority"]=="" { t.Fatalf("unexpected description: %+v",content) }
}

func TestUnknownToolIsRejected(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"per.commit","arguments":{}}}`
	var output bytes.Buffer
	if err:=NewServer().Serve(context.Background(),strings.NewReader(input),&output); err!=nil { t.Fatal(err) }
	var response map[string]any
	if err:=json.Unmarshal(bytes.TrimSpace(output.Bytes()),&response); err!=nil { t.Fatal(err) }
	if response["error"]==nil { t.Fatal("unknown tool was not rejected") }
}
