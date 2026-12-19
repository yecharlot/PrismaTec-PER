package nodeadmin

import (
	"context"
	"encoding/json"
	"testing"
	"strings"

	arkeamcp "github.com/yecharlot/PrismaTec-PER/arkea/mcp"
)

func TestDispatchMCPCombinesARKEAAndPERTools(t *testing.T) {
	server := &Server{}
	base := arkeamcp.NewServer()
	request := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	response, notification, err := server.dispatchMCP(context.Background(), request, base)
	if err != nil {
		t.Fatal(err)
	}
	if notification {
		t.Fatal("tools/list unexpectedly treated as a notification")
	}
	var envelope struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(response, &envelope); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, tool := range envelope.Result.Tools {
		found[tool.Name] = true
	}
	for _, name := range []string{"arkea.reason", "arkea.interpret", "per.node.status", "per.lispai.evaluate", "per.lispai.stage", "per.aos.stage"} {
		if !found[name] {
			t.Errorf("MCP tool %q was not advertised", name)
		}
	}
}

func TestDispatchMCPExecutesLispAIAsDryRun(t *testing.T) {
	server := &Server{}
	base := arkeamcp.NewServer()
	request := []byte(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"per.lispai.evaluate","arguments":{"source":"(recordar \"x\" \"y\")"}}}`)
	response, notification, err := server.dispatchMCP(context.Background(), request, base)
	if err != nil {
		t.Fatal(err)
	}
	if notification {
		t.Fatal("tool call unexpectedly treated as a notification")
	}
	var envelope struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(response, &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.Result.Content) != 1 || !strings.Contains(envelope.Result.Content[0].Text, `"committed":false`) {
		t.Fatalf("unexpected MCP LispAI result: %s", response)
	}
}
