package nodeadmin

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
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

	execution, err := per.SealComputationalExecution(per.ComputationalExecution{
		SchemaVersion: per.ComputationalExecutionSchemaVersion,
		ID:            "inspection-run", Revision: 1, Step: 0, Status: per.ExecutionRunning,
		Neurons: []per.ComputationalNeuronState{
			{NodeID: "input", Threshold: 1, LeakRate: 0},
			{NodeID: "output", Threshold: 0.5, LeakRate: 0},
		},
		Synapses: []per.ComputationalSynapseState{{SynapseID: "input-output"}},
		PendingPulses: []per.ComputationalPulse{{
			ID: "seed-pulse", RequestID: "request-inspection", OriginPeerID: "peer:origin",
			SourceNodeID: "input", TargetNodeID: "output", Intensity: 0.6, TTL: 2,
		}},
	}, model)
	if err != nil {
		t.Fatal(err)
	}
	executionProposal, err := per.NewComputationalExecutionProposal(execution, model)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, per.TransitionRequest{
		ID: "inspection-execution-create", ActorID: "graph-owner",
		Capability: per.ComputationalExecutionCapability, ExpectedVersion: entity.Snapshot().Version,
		Operation: executionProposal,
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
		result.ObjectCount != 1 || len(result.ComputationalModels) != 1 || len(result.ComputationalExecutions) != 1 {
		t.Fatalf("unexpected ARKEA graph inspection: %+v", result)
	}
	if result.GraphEventCount != 1 || result.GraphEventsTruncated || len(result.GraphEvents) != 1 {
		t.Fatalf("unexpected graph audit event count: %+v", result.GraphEvents)
	}
	graphEvent := result.GraphEvents[0]
	if graphEvent.Sequence != 1 || graphEvent.Kind != "graph.delta.appended" ||
		graphEvent.EventID == "" || graphEvent.EventCID == "" || graphEvent.ObjectCount != 1 {
		t.Fatalf("graph audit event summary is incomplete: %+v", graphEvent)
	}
	summary := result.ComputationalModels[0]
	if summary.ID != model.ID || summary.ModelRevision != model.Revision ||
		summary.NodeCount != 2 || summary.SynapseCount != 1 ||
		summary.ContentDigest != model.ContentDigest {
		t.Fatalf("unexpected computational model summary: %+v", summary)
	}

	executionSummary := result.ComputationalExecutions[0]
	if executionSummary.ID != execution.ID || executionSummary.ModelID != model.ID ||
		executionSummary.Step != 0 || executionSummary.Revision != 1 ||
		executionSummary.PendingPulseCount != 1 {
		t.Fatalf("unexpected computational execution summary: %+v", executionSummary)
	}

	beforePreview, err := store.EntityManifest(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	previewBody, _ := json.Marshal(map[string]string{"root_cid": string(root), "execution_id": execution.ID})
	previewRequest := httptest.NewRequest(http.MethodPost, "/api/v1/arkea/execution/preview-step", bytes.NewReader(previewBody))
	previewResponse := httptest.NewRecorder()
	server.handleARKEAExecutionPreviewStep(previewResponse, previewRequest)
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("preview status=%d body=%s", previewResponse.Code, previewResponse.Body.String())
	}
	var preview computationalExecutionPreview
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Source != "local-persisted-checkpoint" || preview.AuthorityVerification != "legacy-integrity-only" || preview.NextExecution.Step != 1 ||
		len(preview.StepResult.FiredNodeIDs) != 1 || preview.StepResult.FiredNodeIDs[0] != "output" {
		t.Fatalf("unexpected persisted execution preview: %+v", preview)
	}

	// A second preview can continue from the returned in-memory checkpoint without
	// pretending that the first preview was committed to PER.
	nextBody, _ := json.Marshal(map[string]any{"execution": preview.NextExecution})
	nextRequest := httptest.NewRequest(http.MethodPost, "/api/v1/arkea/execution/preview-step", bytes.NewReader(nextBody))
	nextResponse := httptest.NewRecorder()
	server.handleARKEAExecutionPreviewStep(nextResponse, nextRequest)
	if nextResponse.Code != http.StatusOK {
		t.Fatalf("second preview status=%d body=%s", nextResponse.Code, nextResponse.Body.String())
	}
	var nextPreview computationalExecutionPreview
	if err := json.Unmarshal(nextResponse.Body.Bytes(), &nextPreview); err != nil {
		t.Fatal(err)
	}
	if nextPreview.Source != "supplied-checkpoint" || nextPreview.AuthorityVerification != "caller-supplied-checkpoint-unverified" || nextPreview.NextExecution.Step != 2 {
		t.Fatalf("unexpected chained preview: %+v", nextPreview)
	}

	encodedRoot, _ := json.Marshal(string(root))
	encodedExecutionID, _ := json.Marshal(execution.ID)
	mcpPreview, err := server.callNodeTool(ctx, "per.arkea.execution.preview_step", map[string]json.RawMessage{
		"root_cid": encodedRoot, "execution_id": encodedExecutionID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if mcpValue, ok := mcpPreview.(computationalExecutionPreview); !ok || mcpValue.NextExecution.Step != 1 {
		t.Fatalf("unexpected MCP execution preview: %#v", mcpPreview)
	}

	afterPreview, err := store.EntityManifest(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if afterPreview.Version != beforePreview.Version || afterPreview.HeadCommitCID != beforePreview.HeadCommitCID {
		t.Fatal("execution preview changed the persisted PER entity")
	}
	after, err := store.EntityManifest(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if after.Version != before.Version || after.HeadCommitCID != before.HeadCommitCID {
		t.Fatal("read-only ARKEA inspection changed the PER entity")
	}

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

func TestARKEAGraphInspectionListsModelsBeforeARKEAProjection(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "arkea-model-catalog"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	rootValue, err := per.ContentCID([]byte("nodeadmin-model-catalog-without-projection"))
	if err != nil {
		t.Fatal(err)
	}
	root := per.RootCID(rootValue)
	entity, err := per.NewEntity(per.Config{
		Identity:      per.Identity{RootCID: root, NodeID: "node:test", PeerID: "peer:test"},
		Authority:     per.NewAuthority("model-owner", nil),
		Authenticator: arkeaGraphTestAuthenticator{},
		Persister:     store,
		Outbox:        store,
	})
	if err != nil {
		t.Fatal(err)
	}
	model, err := per.SealComputationalModel(per.ComputationalModel{
		SchemaVersion: per.ComputationalModelSchemaVersion,
		ID:            "unprojected-model",
		Revision:      1,
		Nodes: []per.ComputationalNode{
			{ID: "input", Role: per.ComputationalInput, Activation: per.ActivationIdentity},
			{ID: "output", Role: per.ComputationalOutput, Activation: per.ActivationSigmoid},
		},
		Synapses:     []per.ComputationalSynapse{{ID: "edge", From: "input", To: "output", Weight: 0.25}},
		EvidenceCIDs: []string{"bafk-test-model-catalog-evidence"},
	})
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := per.NewComputationalModelProposal(model)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, per.TransitionRequest{
		ID: "create-unprojected-model", ActorID: "model-owner",
		Capability: per.ComputationalModelCapability, ExpectedVersion: 0,
		Operation: proposal,
	}); err != nil {
		t.Fatal(err)
	}

	server := &Server{cfg: Config{Store: store}}
	result, err := server.inspectARKEAGraph(ctx, string(root))
	if err != nil {
		t.Fatal(err)
	}
	if result.ObjectCount != 0 || len(result.ComputationalModels) != 1 || len(result.ComputationalModelDetails) != 1 {
		t.Fatalf("model catalog unexpectedly depends on ARKEA projection: %+v", result)
	}
	if result.ComputationalModels[0].ID != model.ID || result.ComputationalModels[0].GraphVersion != 0 ||
		result.ComputationalModelDetails[0].ContentDigest != model.ContentDigest {
		t.Fatalf("unexpected unprojected model catalog: %+v", result)
	}
}

func TestReadOnlyInspectionRequiresAndVerifiesRootAuthorityTrust(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "strict-authority-inspection"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authenticator, err := per.NewEd25519TransitionAuthenticator(map[string]ed25519.PublicKey{"owner": publicKey})
	if err != nil {
		t.Fatal(err)
	}
	rootValue, err := per.ContentCID([]byte("strict-authority-inspection-root"))
	if err != nil {
		t.Fatal(err)
	}
	root := per.RootCID(rootValue)
	config := per.Config{
		Identity:  per.Identity{RootCID: root, NodeID: "node:test", PeerID: "peer:test"},
		Authority: per.NewAuthority("owner", nil), Authenticator: authenticator,
		Persister: store, Outbox: store, RequireSignedTransitions: true,
	}
	entity, err := per.NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	operation := per.BootstrapRootAuthorityOperation{
		RootCID: root, EffectiveVersion: 1, OwnerActorID: "owner", OwnerPublicKey: publicKey,
	}
	request := per.TransitionRequest{
		ID: "bootstrap-strict-inspection", ActorID: "owner", Capability: per.RootAuthorityBootstrapCapability,
		ExpectedVersion: 0, Operation: operation,
	}
	request.ExpectedStateHash, err = per.ExpectedTransitionStateHash(nil, operation)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := per.TransitionSigningBytes(root, request)
	if err != nil {
		t.Fatal(err)
	}
	request.AuthorizationSignature = ed25519.Sign(privateKey, payload)
	evidence, err := entity.RequestTransition(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	encodedState, exists := entity.Snapshot().Value(per.RootAuthorityStateKey)
	if !exists {
		t.Fatal("bootstrap did not persist RootAuthorityState")
	}
	var authorityState per.RootAuthorityState
	if err := json.Unmarshal([]byte(encodedState), &authorityState); err != nil {
		t.Fatal(err)
	}
	anchor, err := per.NewRootAuthorityAnchor(root, evidence, authorityState)
	if err != nil {
		t.Fatal(err)
	}

	withoutTrust := &Server{cfg: Config{Store: store}}
	if _, _, _, _, err := withoutTrust.recoverReadOnlyEntity(ctx, string(root)); err == nil ||
		!strings.Contains(err.Error(), "PER_TRANSITION_TRUSTED_KEYS_FILE") {
		t.Fatalf("strict inspection without trust config = %v, want explicit trust-config error", err)
	}

	server := &Server{cfg: Config{
		Store: store, TransitionAuthenticator: authenticator,
		RootAuthorityAnchors: map[string]per.RootAuthorityAnchor{string(root): anchor},
	}}
	recovered, manifest, recoveredRoot, authorityStatus, err := server.recoverReadOnlyEntity(ctx, string(root))
	if err != nil {
		t.Fatal(err)
	}
	if recoveredRoot != root || manifest.Version != 1 || recovered.Snapshot().Version != 1 ||
		authorityStatus != "strict-cryptographically-verified" {
		t.Fatalf("strict read-only recovery status=%q manifest=%d root=%s", authorityStatus, manifest.Version, recoveredRoot)
	}
	inspection, err := server.inspectARKEAGraph(ctx, string(root))
	if err != nil {
		t.Fatal(err)
	}
	if inspection.AuthorityVerification != "strict-cryptographically-verified" || inspection.RootAuthority == nil ||
		inspection.RootAuthority.OwnerActorID != "owner" || inspection.RootAuthority.OwnerEpoch != 1 ||
		inspection.RootAuthority.BootstrappedAtVersion != 1 {
		t.Fatalf("panel did not expose verified RootCID owner state: %+v", inspection)
	}
	if _, err := recovered.RequestTransition(ctx, per.TransitionRequest{ID: "read-only-write-attempt", ActorID: "owner"}); err == nil {
		t.Fatal("strict read-only recovered entity accepted a mutation")
	}
}
