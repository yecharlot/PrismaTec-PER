package per

import (
	"context"
	"path/filepath"
	"testing"
)

func TestNativePersistenceRegistryDefaultsToNative(t *testing.T) {
	registry := NewDefaultPersistenceRegistry()
	store, err := registry.Open(context.Background(), PersistenceConfig{
		LocalPath: filepath.Join(t.TempDir(), "per-store"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if got := store.Capabilities().AtomicCommitScope; got != AtomicCommitStore {
		t.Fatalf("atomic commit scope = %q, want %q", got, AtomicCommitStore)
	}
	if err := validatePersistenceCapabilities(store.Capabilities()); err != nil {
		t.Fatalf("native adapter failed capability validation: %v", err)
	}
}

func TestPersistenceRegistryRejectsUnknownProvider(t *testing.T) {
	registry := NewDefaultPersistenceRegistry()
	_, err := registry.Open(context.Background(), PersistenceConfig{Provider: "not-installed"})
	if err == nil {
		t.Fatal("expected unknown provider error")
	}
}

func TestPersistenceRegistryRejectsDuplicateProvider(t *testing.T) {
	registry := NewPersistenceRegistry()
	factory := func(context.Context, PersistenceConfig) (PersistenceStore, error) {
		return nil, ErrInvalidConfig
	}
	if err := registry.Register("custom", factory); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("CUSTOM", factory); err == nil {
		t.Fatal("expected duplicate provider error")
	}
}

func TestPersistenceCapabilitiesRequireFullRuntimeGuarantees(t *testing.T) {
	capabilities := PersistenceCapabilities{
		AtomicCommitScope:      AtomicCommitRoot,
		DurableWrites:          true,
		ContentAddressedBlocks: true,
		CIDVerification:        true,
		EntityHistoryRecovery:  true,
		OutboxLeasing:          true,
		PrivateBlockIsolation:  true,
		VerifiedBackupRestore:  true,
		AOSDefinitionBlocks:    true,
		EvidenceBlockChecks:    true,
		CapabilityRevocations:  true,
		EntityDAGSync:          true,
	}
	if err := validatePersistenceCapabilities(capabilities); err != nil {
		t.Fatalf("complete capability set rejected: %v", err)
	}
	capabilities.OutboxLeasing = false
	if err := validatePersistenceCapabilities(capabilities); err == nil {
		t.Fatal("expected missing outbox leasing capability to be rejected")
	}
}
