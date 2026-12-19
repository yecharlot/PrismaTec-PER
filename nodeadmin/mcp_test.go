package nodeadmin

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	arkeamcp "github.com/yecharlot/PrismaTec-PER/arkea/mcp"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func newTestControlEntity(t *testing.T) (*per.IPFSStore, *per.Entity) {
	t.Helper()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "blocks"))
	if err != nil {
		t.Fatal(err)
	}
	entity, err := RecoverControlEntity(context.Background(), store, "test-peer", "test-seed")
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	return store, entity
}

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
	for _, name := range []string{
		"arkea.reason", "arkea.interpret", "per.node.status",
		"per.node.connect_peer", "per.data.providers", "per.data.retrieve",
		"per.entity.inspect", "per.entity.provide", "per.entity.sync",
		"per.lispai.evaluate", "per.lispai.commit",
		"per.aos.stage", "per.aos.activate",
	} {
		if !found[name] {
			t.Errorf("MCP tool %q was not advertised", name)
		}
	}
}

func TestDispatchMCPExecutesLispAIAsDryRunAndCommitsThroughPER(t *testing.T) {
	store, entity := newTestControlEntity(t)
	defer store.Close()
	server := &Server{cfg: Config{Entity: entity, Store: store, ActorID: ControlActorID}}
	base := arkeamcp.NewServer()

	evaluateRequest := []byte(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"per.lispai.evaluate","arguments":{"source":"(recordar \"x\" \"y\")"}}}`)
	response, notification, err := server.dispatchMCP(context.Background(), evaluateRequest, base)
	if err != nil {
		t.Fatal(err)
	}
	if notification {
		t.Fatal("tool call unexpectedly treated as a notification")
	}
	var evaluated struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(response, &evaluated); err != nil {
		t.Fatal(err)
	}
	if len(evaluated.Result.Content) != 1 || !strings.Contains(evaluated.Result.Content[0].Text, `"committed":false`) {
		t.Fatalf("unexpected MCP LispAI evaluation result: %s", response)
	}
	if entity.Snapshot().Version != 0 {
		t.Fatal("dry-run LispAI unexpectedly changed the PER entity")
	}

	commitRequest := []byte(`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"per.lispai.commit","arguments":{"source":"(recordar \"x\" \"y\")","expected_version":0}}}`)
	committed, notification, err := server.dispatchMCP(context.Background(), commitRequest, base)
	if err != nil {
		t.Fatal(err)
	}
	if notification {
		t.Fatal("commit tool call unexpectedly treated as a notification")
	}
	var commitEnvelope struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(committed, &commitEnvelope); err != nil {
		t.Fatal(err)
	}
	if len(commitEnvelope.Result.Content) != 1 || !strings.Contains(commitEnvelope.Result.Content[0].Text, `"committed":true`) {
		t.Fatalf("unexpected MCP LispAI commit result: %s", committed)
	}
	if entity.Snapshot().Version != 1 {
		t.Fatalf("PER entity version=%d, want 1", entity.Snapshot().Version)
	}
}

func TestEntityMCPToolsInspectPublishAndRecoverRootCID(t *testing.T) {
	store, entity, manifest := newPersistedTestEntity(t)
	defer store.Close()
	fake := &fakeEntitySynchronizer{manifest: manifest}
	server := &Server{cfg: Config{Store: store, EntitySync: fake}}
	args := map[string]json.RawMessage{
		"root_cid": json.RawMessage("\"" + string(entity.Identity().RootCID) + "\""),
	}

	inspected, err := server.callNodeTool(context.Background(), "per.entity.inspect", args)
	if err != nil {
		t.Fatal(err)
	}
	if inspected.(map[string]any)["head_commit_cid"] != manifest.HeadCommitCID {
		t.Fatalf("unexpected inspected manifest: %#v", inspected)
	}
	published, err := server.callNodeTool(context.Background(), "per.entity.provide", args)
	if err != nil {
		t.Fatal(err)
	}
	if published.(map[string]any)["published"] != true || len(fake.provided) != 1 {
		t.Fatalf("entity was not published: result=%#v calls=%v", published, fake.provided)
	}
	recovered, err := server.callNodeTool(context.Background(), "per.entity.sync", args)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.(map[string]any)["atomic_install"] != true || len(fake.synced) != 1 {
		t.Fatalf("entity recovery was not reported: result=%#v calls=%v", recovered, fake.synced)
	}
}
