package arkea

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func graphTestComputationalModel(t *testing.T, id string, revision uint64, previousDigest string, weight float64) per.ComputationalModel {
	t.Helper()
	model, err := per.SealComputationalModel(per.ComputationalModel{
		SchemaVersion:  per.ComputationalModelSchemaVersion,
		ID:             id,
		Revision:       revision,
		PreviousDigest: previousDigest,
		Nodes: []per.ComputationalNode{
			{ID: "input", Role: per.ComputationalInput, Activation: per.ActivationIdentity},
			{ID: "hidden", Role: per.ComputationalHidden, Activation: per.ActivationSigmoid},
			{ID: "output", Role: per.ComputationalOutput, Activation: per.ActivationSigmoid},
		},
		Synapses: []per.ComputationalSynapse{
			{ID: "s1", From: "input", To: "hidden", Weight: weight},
			{ID: "s2", From: "hidden", To: "output", Weight: 0.7},
		},
		EvidenceCIDs: []string{"bafk-test-model-evidence"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return model
}

func commitGraphTestModel(t *testing.T, entity *per.Entity, model per.ComputationalModel, expectedVersion uint64, id string) {
	t.Helper()
	proposal, err := per.NewComputationalModelProposal(model)
	if err != nil {
		t.Fatal(err)
	}
	_, err = entity.RequestTransition(context.Background(), per.TransitionRequest{
		ID: id, ActorID: "graph-owner", Capability: per.ComputationalModelCapability,
		ExpectedVersion: expectedVersion, Operation: proposal,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPERIntellectualGraphImportsComputationalModelsIncrementally(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "computational-model-graph"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	entity, err := per.NewEntity(graphPersistenceConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	graph, err := NewPERIntellectualGraph(entity, store, "graph-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	first := graphTestComputationalModel(t, "classifier", 1, "", 0.4)
	commitGraphTestModel(t, entity, first, 0, "model-create")

	imported, err := graph.ImportComputationalModels(ctx, entity.Snapshot().Version, now)
	if err != nil {
		t.Fatal(err)
	}
	if imported.Event == nil || imported.ImportedObjects != 1 || entity.Snapshot().Version != 2 {
		t.Fatalf("first model import = %+v, entity version=%d", imported, entity.Snapshot().Version)
	}
	projection, err := graph.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Objects) != 1 || projection.Objects[0].Kind != GraphObjectComputationalModel ||
		projection.Objects[0].Version != 1 || len(projection.Objects[0].EvidenceCIDs) != 1 {
		t.Fatalf("unexpected computational model projection: %+v", projection.Objects)
	}
	var payload computationalModelGraphPayload
	if err := json.Unmarshal(projection.Objects[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.SourceRootCID != entity.Identity().RootCID || payload.SourceEntityVersion != 1 ||
		payload.Model.ContentDigest != first.ContentDigest || payload.Model.Revision != 1 {
		t.Fatalf("projection lost PER/model lineage: %+v", payload)
	}

	repeated, err := graph.ImportComputationalModels(ctx, entity.Snapshot().Version, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if repeated.Event != nil || repeated.ImportedObjects != 0 || entity.Snapshot().Version != 2 {
		t.Fatalf("repeated import was not idempotent: %+v version=%d", repeated, entity.Snapshot().Version)
	}

	updated := graphTestComputationalModel(t, "classifier", 2, first.ContentDigest, 0.6)
	commitGraphTestModel(t, entity, updated, 2, "model-update")
	imported, err = graph.ImportComputationalModels(ctx, entity.Snapshot().Version, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if imported.Event == nil || imported.ImportedObjects != 1 || entity.Snapshot().Version != 4 {
		t.Fatalf("updated model import = %+v version=%d", imported, entity.Snapshot().Version)
	}
	projection, err = graph.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var versions []GraphObject
	for _, object := range projection.Objects {
		if object.ID == computationalModelObjectPrefix+"classifier" {
			versions = append(versions, object)
		}
	}
	if len(versions) != 2 || versions[0].Version != 1 || versions[1].Version != 2 {
		t.Fatalf("model projection history = %+v", versions)
	}
	if err := projection.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestPERIntellectualGraphComputationalModelImportRejectsStaleSnapshot(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "computational-model-stale"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entity, err := per.NewEntity(graphPersistenceConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	graph, err := NewPERIntellectualGraph(entity, store, "graph-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	model := graphTestComputationalModel(t, "classifier", 1, "", 0.4)
	commitGraphTestModel(t, entity, model, 0, "model-create-stale")
	if _, err := graph.ImportComputationalModels(ctx, 0, time.Now().UTC()); err != per.ErrStaleVersion {
		t.Fatalf("stale import error = %v, want ErrStaleVersion", err)
	}
	projection, err := graph.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Objects) != 0 || entity.Snapshot().Version != 1 {
		t.Fatal("stale model import changed graph or PER entity state")
	}
}
