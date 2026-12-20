package per

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func testComputationalModel() ComputationalModel {
	model, err := SealComputationalModel(ComputationalModel{
		SchemaVersion: ComputationalModelSchemaVersion,
		ID:            "classifier",
		Revision:      1,
		Nodes: []ComputationalNode{
			{ID: "input", Role: ComputationalInput, Activation: ActivationIdentity},
			{ID: "hidden", Role: ComputationalHidden, Activation: ActivationSigmoid},
			{ID: "output", Role: ComputationalOutput, Activation: ActivationSigmoid},
		},
		Synapses: []ComputationalSynapse{
			{ID: "s1", From: "input", To: "hidden", Weight: 0.4},
			{ID: "s2", From: "hidden", To: "output", Weight: 0.7},
		},
	})
	if err != nil {
		panic(err)
	}
	return model
}

func TestComputationalModelSealIsCanonicalAndTamperEvident(t *testing.T) {
	model := testComputationalModel()
	reordered, err := SealComputationalModel(ComputationalModel{
		SchemaVersion: ComputationalModelSchemaVersion,
		ID:            model.ID,
		Revision:      1,
		Nodes:         []ComputationalNode{model.Nodes[2], model.Nodes[0], model.Nodes[1]},
		Synapses:      []ComputationalSynapse{model.Synapses[1], model.Synapses[0]},
	})
	if err != nil {
		t.Fatal(err)
	}
	if model.ContentDigest != reordered.ContentDigest {
		t.Fatal("canonical order changed the model digest")
	}
	model.Synapses[0].Weight = 0.9
	if err := model.Validate(); err == nil {
		t.Fatal("tampered model passed digest validation")
	}
}

func TestComputationalModelRejectsInvalidTopologyAndWeights(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*ComputationalModel)
	}{
		{"dangling endpoint", func(m *ComputationalModel) { m.Synapses[0].To = "missing" }},
		{"output as source", func(m *ComputationalModel) { m.Synapses[0].From = "output" }},
		{"input as target", func(m *ComputationalModel) { m.Synapses[0].To = "input" }},
		{"out of range weight", func(m *ComputationalModel) { m.Synapses[0].Weight = 1.1 }},
		{"non finite weight", func(m *ComputationalModel) { m.Synapses[0].Weight = math.NaN() }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model := testComputationalModel()
			tc.mutate(&model)
			if err := model.Validate(); err == nil {
				t.Fatal("invalid model passed validation")
			}
		})
	}
}

func TestComputationalModelChangesOnlyThroughPERTransition(t *testing.T) {
	fixture := newTestFixture(t, nil)
	model := testComputationalModel()
	proposal, err := NewComputationalModelProposal(model)
	if err != nil {
		t.Fatal(err)
	}
	request := TransitionRequest{
		ID:              "create-model",
		ActorID:         "worker",
		Capability:      ComputationalModelCapability,
		ExpectedVersion: 0,
		Operation:       proposal,
	}
	if _, err := fixture.entity.RequestTransition(context.Background(), request); err == nil {
		t.Fatal("model transition succeeded without an explicit model capability")
	}

	auth := &testAuthenticator{}
	outbox := newTestOutbox()
	store := &testPersister{outbox: outbox}
	entity, err := NewEntity(Config{
		Identity:      Identity{RootCID: "root:model-test", NodeID: "node:test", PeerID: "peer:test"},
		Authority:     NewAuthority("owner", map[string][]string{"worker": {ComputationalModelCapability}}),
		Authenticator: auth,
		Persister:     store,
		Outbox:        outbox,
	})
	if err != nil {
		t.Fatal(err)
	}
	request.ExpectedVersion = 0
	if _, err := entity.RequestTransition(context.Background(), request); err != nil {
		t.Fatalf("create model: %v", err)
	}
	loaded, ok, err := LoadComputationalModel(entity.Snapshot(), model.ID)
	if err != nil || !ok || loaded.ContentDigest != model.ContentDigest {
		t.Fatalf("load model = (%v,%v,%v)", loaded, ok, err)
	}

	updated := model
	updated.Revision = 2
	updated.PreviousDigest = model.ContentDigest
	updated.Synapses = append([]ComputationalSynapse(nil), model.Synapses...)
	updated.Synapses[0].Weight = 0.6
	updated, err = SealComputationalModel(updated)
	if err != nil {
		t.Fatal(err)
	}
	updateProposal, err := NewComputationalModelProposal(updated)
	if err != nil {
		t.Fatal(err)
	}
	request.ID = "update-model"
	request.ExpectedVersion = 1
	request.Operation = updateProposal
	if _, err := entity.RequestTransition(context.Background(), request); err != nil {
		t.Fatalf("update model: %v", err)
	}

	stale, err := NewComputationalModelProposal(model)
	if err != nil {
		t.Fatal(err)
	}
	request.ID = "stale-model"
	request.ExpectedVersion = 2
	request.Operation = stale
	if _, err := entity.RequestTransition(context.Background(), request); err == nil || !strings.Contains(err.Error(), "lineage is stale") {
		t.Fatalf("stale model update error = %v", err)
	}
	if entity.Snapshot().Version != 2 {
		t.Fatal("rejected stale model changed the entity version")
	}
}

func TestListComputationalModelsReturnsSortedValidatedSnapshot(t *testing.T) {
	first := testComputationalModel()
	first.ID = "z-model"
	first, err := SealComputationalModel(first)
	if err != nil {
		t.Fatal(err)
	}
	second := testComputationalModel()
	second.ID = "a-model"
	second, err = SealComputationalModel(second)
	if err != nil {
		t.Fatal(err)
	}
	firstJSON, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	secondJSON, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{values: map[string]string{
		computationalModelStatePrefix + first.ID:  string(firstJSON),
		computationalModelStatePrefix + second.ID: string(secondJSON),
		"unrelated.state":                         "preserved",
	}}
	models, err := ListComputationalModels(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 || models[0].ID != "a-model" || models[1].ID != "z-model" {
		t.Fatalf("models were not returned in stable ID order: %+v", models)
	}
	models[0].Nodes[0].ID = "mutated-copy"
	again, err := ListComputationalModels(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if again[0].Nodes[0].ID == "mutated-copy" {
		t.Fatal("returned model aliases the immutable snapshot")
	}
}

func TestListComputationalModelsRejectsCorruptState(t *testing.T) {
	snapshot := Snapshot{values: map[string]string{
		computationalModelStatePrefix + "classifier": "{invalid",
	}}
	if _, err := ListComputationalModels(snapshot); err == nil {
		t.Fatal("corrupt computational model state was silently ignored")
	}
}
