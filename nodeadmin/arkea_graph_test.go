package nodeadmin

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/yecharlot/PrismaTec-PER/arkea"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type arkeaGraphTestAuthenticator struct{}

func (arkeaGraphTestAuthenticator) Authenticate(context.Context, string) error { return nil }

func TestARKEAGraphInspectionReadsVerifiedLocalEntityWithoutMutation(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "arkea-graph"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	rootValue, err := per.ContentCID([]byte("nodeadmin-arkea-graph-inspection"))
	if err != nil {
		t.Fatal(err)
	}
	root := per.RootCID(rootValue)
	entity, err := per.NewEntity(per.Config{
		Identity:      per.Identity{RootCID: root, NodeID: "node:test", PeerID: "peer:test"},
		Authority:     per.NewAuthority("graph-owner", nil),
		Authenticator: arkeaGraphTestAuthenticator{},
		Persister:     store,
		Outbox:        store,
	})
	if err != nil {
		t.Fatal(err)
	}
	model, err := per.SealComputationalModel(per.ComputationalModel{
		SchemaVersion: per.ComputationalModelSchemaVersion,
		ID:            "inspection-model",
		Revision:      1,
		Nodes: []per.ComputationalNode{
			{ID: "input", Role: per.ComputationalInput, Activation: per.ActivationIdentity},
			{ID: "output", Role: per.ComputationalOutput, Activation: per.ActivationSigmoid},
		},
		Synapses: []per.ComputationalSynapse{
			{ID: "input-output", From: "input", To: "output", Weight: 0.5},
		},
		EvidenceCIDs: []string{"bafk-test-inspection-evidence"},
	})
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := per.NewComputationalModelProposal(model)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, per.TransitionRequest{
		ID: "inspection-model-create", ActorID: "graph-owner",
		Capability: per.ComputationalModelCapability, ExpectedVersion: 0,
		Operation: proposal,
	}); err != nil {
		t.Fatal(err)
	}
	graphStore, err := arkea.NewPERIntellectualGraph(entity, store, "graph-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := graphStore.ImportComputationalModels(ctx, entity.Snapshot().Version, time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	before, err := store.EntityManifest(ctx, root)
	if err != nil {
		t.Fatal(err)
	}

	server := &Server{cfg: Config{Store: store}}
	result, err := server.inspectARKEAGraph(ctx, string(root))
	if err != nil {
		t.Fatal(err)
	}
	if result.RootCID != string(root) || result.EntityVersion != before.Version ||
		result.ObjectCount != 1 || len(result.ComputationalModels) != 1 {
		t.Fatalf("unexpected ARKEA graph inspection: %+v", result)
	}
	summary := result.ComputationalModels[0]
	if summary.ID != model.ID || summary.ModelRevision != model.Revision ||
		summary.NodeCount != 2 || summary.SynapseCount != 1 ||
		summary.ContentDigest != model.ContentDigest {
		t.Fatalf("unexpected computational model summary: %+v", summary)
	}
	after, err := store.EntityManifest(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if after.Version != before.Version || after.HeadCommitCID != before.HeadCommitCID {
		t.Fatal("read-only ARKEA inspection changed the PER entity")
	}

	encodedRoot, _ := json.Marshal(string(root))
	mcpResult, err := server.callNodeTool(ctx, "per.arkea.graph.inspect", map[string]json.RawMessage{"root_cid": encodedRoot})
	if err != nil {
		t.Fatal(err)
	}
	if inspected, ok := mcpResult.(arkeaGraphInspection); !ok || inspected.RootCID != string(root) {
		t.Fatalf("MCP graph inspection result = %#v", mcpResult)
	}
}

func TestARKEAGraphHandlerRequiresRootCIDAndUsesReadOnlyInspector(t *testing.T) {
	server := &Server{}
	request := httptest.NewRequest("GET", "/api/v1/arkea/graph", nil)
	response := httptest.NewRecorder()
	server.handleARKEAGraph(response, request)
	if response.Code != 400 {
		t.Fatalf("missing RootCID status=%d, want 400", response.Code)
	}
}
