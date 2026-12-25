package nodeadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestComputationalInferenceEndpointEvaluatesWithoutCommitting(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "inference-endpoint"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	rootValue, err := per.ContentCID([]byte("nodeadmin-computational-inference-endpoint"))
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
		ID:            "inference-endpoint-model",
		Revision:      1,
		Nodes: []per.ComputationalNode{
			{ID: "input", Role: per.ComputationalInput, Activation: per.ActivationIdentity},
			{ID: "output", Role: per.ComputationalOutput, Activation: per.ActivationSigmoid},
		},
		Synapses: []per.ComputationalSynapse{{ID: "edge", From: "input", To: "output", Weight: 0.5}},
	})
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := per.NewComputationalModelProposal(model)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, per.TransitionRequest{
		ID: "persist-inference-model", ActorID: "model-owner", Capability: per.ComputationalModelCapability,
		ExpectedVersion: 0, Operation: proposal,
	}); err != nil {
		t.Fatal(err)
	}

	body, err := json.Marshal(computationalModelInferenceRequest{
		RootCID: string(root), ModelID: model.ID, Inputs: map[string]float64{"input": 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/computational-models/evaluate", bytes.NewReader(body))
	recorder := httptest.NewRecorder()
	server := &Server{cfg: Config{Store: store}}
	server.handleComputationalModelEvaluate(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("inference status = %d, body=%s", recorder.Code, recorder.Body.String())
	}
	var response computationalModelInferenceResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	want := 1 / (1 + math.Exp(-1))
	if response.RootCID != string(root) || response.AuthorityVerification != "legacy-integrity-only" || response.EntityVersion != 1 ||
		math.Abs(response.Result.Outputs["output"]-want) > 1e-12 || response.Result.Digest == "" {
		t.Fatalf("unexpected inference response: %+v", response)
	}
	manifest, err := store.EntityManifest(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Version != 1 {
		t.Fatalf("read-only inference changed entity version to %d", manifest.Version)
	}

	badBody, _ := json.Marshal(computationalModelInferenceRequest{
		RootCID: string(root), ModelID: model.ID, Inputs: map[string]float64{"input": 2, "extra": 1},
	})
	badRequest := httptest.NewRequest(http.MethodPost, "/api/v1/computational-models/evaluate", bytes.NewReader(badBody))
	badRecorder := httptest.NewRecorder()
	server.handleComputationalModelEvaluate(badRecorder, badRequest)
	if badRecorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid inference input status = %d, want 422", badRecorder.Code)
	}
}
