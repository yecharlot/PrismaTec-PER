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

func TestAOSDefinitionBlockReadsLegacyV1AndContinuesWithV2(t *testing.T) {
	ctx := context.Background()
	manifest := validAOSManifestFixture()
	definitionCID, err := manifest.DefinitionCID()
	if err != nil {
		t.Fatal(err)
	}
	assembly, err := AssembleAOSManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	legacy := AOSDefinitionBlock{
		SchemaVersion:          1,
		RootCID:                manifest.RootCID,
		DefinitionCID:          definitionCID,
		EffectiveEntityVersion: 4,
		Manifest:               cloneAOSManifest(manifest),
	}
	legacyPayload, err := legacy.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	legacyCID, err := ContentCID(legacyPayload)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeAOSDefinitionBlock(legacyPayload)
	if err != nil {
		t.Fatalf("legacy v1 block was not readable: %v", err)
	}
	if decoded.SchemaVersion != 1 || decoded.AssemblyCID != assembly.AssemblyCID {
		t.Fatalf("legacy v1 assembly was not recomputed: %+v", decoded)
	}
	if actual, err := decoded.BlockCID(); err != nil || actual != legacyCID {
		t.Fatalf("legacy block CID changed: actual=%q want=%q err=%v", actual, legacyCID, err)
	}

	store := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "legacy-aos-definition-store"))
	storedCID, err := store.PutBlock(ctx, legacyPayload)
	if err != nil || storedCID != legacyCID {
		t.Fatalf("store legacy v1 block: cid=%q err=%v", storedCID, err)
	}
	loaded, err := store.GetAOSDefinitionBlock(ctx, legacyCID)
	if err != nil || loaded.AssemblyCID != assembly.AssemblyCID {
		t.Fatalf("load legacy v1 block: block=%+v err=%v", loaded, err)
	}

	next, err := NewAOSDefinitionBlock(manifest, legacyCID, 5)
	if err != nil {
		t.Fatalf("new v2 definition could not link to legacy v1 CID: %v", err)
	}
	if next.SchemaVersion != AOSDefinitionBlockSchemaVersion || next.PreviousBlockCID != legacyCID ||
		next.AssemblyCID != assembly.AssemblyCID {
		t.Fatalf("v2 definition did not continue v1 lineage: %+v", next)
	}
}
