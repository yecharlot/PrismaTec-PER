package per

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
)

func TestAOSDefinitionBlockBindsManifestToEntityVersion(t *testing.T) {
	manifest := validAOSManifestFixture()
	previousCID, err := ContentCID([]byte("previous definition"))
	if err != nil {
		t.Fatal(err)
	}
	block, err := NewAOSDefinitionBlock(manifest, previousCID, 7)
	if err != nil {
		t.Fatal(err)
	}
	assembly, assemblyErr := AssembleAOSManifest(manifest)
	if assemblyErr != nil {
		t.Fatal(assemblyErr)
	}
	if block.RootCID != manifest.RootCID || block.EffectiveEntityVersion != 7 ||
		block.PreviousBlockCID != previousCID || block.AssemblyCID != assembly.AssemblyCID {
		t.Fatalf("definition lineage was not preserved: %+v", block)
	}
	payload, err := block.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	blockCID, err := block.BlockCID()
	if err != nil {
		t.Fatal(err)
	}
	actualCID, err := ContentCID(payload)
	if err != nil || actualCID != blockCID {
		t.Fatalf("block CID=%q actual=%q err=%v", blockCID, actualCID, err)
	}
	otherVersion, err := NewAOSDefinitionBlock(manifest, previousCID, 8)
	if err != nil {
		t.Fatal(err)
	}
	otherBlockCID, err := otherVersion.BlockCID()
	if err != nil {
		t.Fatal(err)
	}
	if otherVersion.DefinitionCID != block.DefinitionCID || otherBlockCID == blockCID {
		t.Fatal("entity-version binding did not change the block CID independently of manifest DefinitionCID")
	}
	decoded, err := DecodeAOSDefinitionBlock(payload)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip, err := decoded.CanonicalBytes()
	if err != nil || !bytes.Equal(payload, roundTrip) {
		t.Fatalf("definition block did not round-trip canonically: %v", err)
	}
}

func TestAOSDefinitionBlockRejectsIdentityAndContentSubstitution(t *testing.T) {
	manifest := validAOSManifestFixture()
	block, err := NewAOSDefinitionBlock(manifest, "", 1)
	if err != nil {
		t.Fatal(err)
	}

	foreignRoot := block
	foreignRoot.RootCID = "root:other-organism"
	if err := foreignRoot.Validate(); err == nil {
		t.Fatal("definition block accepted a RootCID different from its manifest")
	}

	changedManifest := block
	changedManifest.Manifest.Version = "2.0.0"
	if err := changedManifest.Validate(); err == nil {
		t.Fatal("definition block accepted manifest content under the old DefinitionCID")
	}

	wrongAssembly := block
	wrongAssembly.AssemblyCID = "bafkreiaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := wrongAssembly.Validate(); err == nil {
		t.Fatal("definition block accepted a substituted assembly CID")
	}

	zeroVersion := block
	zeroVersion.EffectiveEntityVersion = 0
	if err := zeroVersion.Validate(); err == nil {
		t.Fatal("definition block accepted an unbound entity version")
	}
}

func TestDecodeAOSDefinitionBlockRejectsTamperingAndNonCanonicalPayload(t *testing.T) {
	block, err := NewAOSDefinitionBlock(validAOSManifestFixture(), "", 1)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := block.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Replace(payload, []byte("warehouse-flow"), []byte("warehouse-fork"), 1)
	if _, err := DecodeAOSDefinitionBlock(tampered); err == nil {
		t.Fatal("tampered definition block was accepted")
	}
	nonCanonical := append([]byte(" "), payload...)
	if _, err := DecodeAOSDefinitionBlock(nonCanonical); err == nil {
		t.Fatal("non-canonical definition block was accepted")
	}
}

func TestIPFSStorePersistsAndVerifiesAOSDefinitionBlock(t *testing.T) {
	ctx := context.Background()
	store := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "aos-definition-store"))
	block, err := NewAOSDefinitionBlock(validAOSManifestFixture(), "", 4)
	if err != nil {
		t.Fatal(err)
	}
	blockCID, err := store.PutAOSDefinitionBlock(ctx, block)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := store.GetAOSDefinitionBlock(ctx, blockCID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.DefinitionCID != block.DefinitionCID ||
		loaded.RootCID != block.RootCID ||
		loaded.EffectiveEntityVersion != block.EffectiveEntityVersion {
		t.Fatalf("loaded definition differs from stored block: %+v", loaded)
	}
	if _, err := store.GetAOSDefinitionBlock(ctx, "not-a-cid"); err == nil {
		t.Fatal("invalid block CID was accepted")
	}
}
