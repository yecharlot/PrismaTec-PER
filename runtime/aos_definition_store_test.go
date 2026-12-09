package per

import (
	"context"
	"path/filepath"
	"testing"
)

func TestIPFSDefinitionCommitSurvivesRecoveryAndCarriesForward(t *testing.T) {
	ctx := context.Background()
	store := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "aos-entity-store"))
	entity, err := NewEntity(ipfsConfig(store))
	if err != nil {
		t.Fatal(err)
	}

	manifest := validAOSManifestFixture()
	manifest.RootCID = entity.Identity().RootCID
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "aos-definition-v1", ActorID: "owner", Capability: "aos:define", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
		AOSDefinition: &manifest,
	}); err != nil {
		t.Fatal(err)
	}
	definitionCID := entity.AOSDefinitionCID()
	if definitionCID == "" {
		t.Fatal("definition CID was not committed")
	}

	manifest.Version = "2.0.0"
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "aos-definition-v2", ActorID: "owner", Capability: "aos:define", ExpectedVersion: 1,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "2")
			return nil
		}),
		AOSDefinition: &manifest,
	}); err != nil {
		t.Fatal(err)
	}
	secondDefinitionCID := entity.AOSDefinitionCID()
	if secondDefinitionCID == "" || secondDefinitionCID == definitionCID {
		t.Fatal("new manifest version did not create a new definition block")
	}

	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "aos-follow-up", ActorID: "owner", Capability: "write", ExpectedVersion: 2,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "3")
			return nil
		}),
	}); err != nil {
		t.Fatal(err)
	}

	records, err := store.LoadRecords(ctx, entity.Identity().RootCID)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 || records[0].AOSDefinition == nil ||
		records[0].AOSDefinitionCID != definitionCID || records[1].AOSDefinition == nil ||
		records[1].AOSDefinitionCID != secondDefinitionCID || records[2].AOSDefinitionCID != secondDefinitionCID {
		t.Fatalf("definition lineage not present in commit history: %+v", records)
	}
	loaded, err := store.GetAOSDefinitionBlock(ctx, secondDefinitionCID)
	if err != nil || loaded.EffectiveEntityVersion != 2 || loaded.PreviousBlockCID != definitionCID {
		t.Fatalf("definition block lineage recovery: %+v err=%v", loaded, err)
	}

	recovered, err := RecoverEntity(ctx, ipfsConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	if recovered.AOSDefinitionCID() != secondDefinitionCID {
		t.Fatalf("recovered definition CID=%q, want %q", recovered.AOSDefinitionCID(), secondDefinitionCID)
	}
}
