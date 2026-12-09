package per

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
)

// AtomicCommitScope describes the largest unit for which a backend guarantees
// atomic transition + outbox commits. It does not imply distributed consensus.
type AtomicCommitScope string

const (
	AtomicCommitStore AtomicCommitScope = "store"
	AtomicCommitRoot  AtomicCommitScope = "root"
)

// PersistenceCapabilities is a declaration made by an adapter and checked when
// the runtime opens it. A provider must not claim guarantees it cannot enforce.
type PersistenceCapabilities struct {
	AtomicCommitScope      AtomicCommitScope
	DurableWrites          bool
	ContentAddressedBlocks bool
	CIDVerification        bool
	EntityHistoryRecovery  bool
	OutboxLeasing          bool
	PrivateBlockIsolation  bool
	VerifiedBackupRestore  bool
	AOSDefinitionBlocks    bool
	EvidenceBlockChecks    bool
	CapabilityRevocations  bool
	EntityDAGSync          bool
	CrossRootAtomicity     bool
	// MaxBlockBytes is zero when the backend has no adapter-imposed limit.
	MaxBlockBytes int64
}

// PersistenceCapabilityProvider exposes the guarantees of an adapter.
type PersistenceCapabilityProvider interface {
	Capabilities() PersistenceCapabilities
}

// ContentBlockStore stores immutable blocks addressed and verified by CID.
type ContentBlockStore interface {
	PutBlock(context.Context, []byte) (string, error)
	GetBlock(context.Context, string) ([]byte, error)
	GetPublicBlock(context.Context, string) ([]byte, error)
	HasBlock(context.Context, string) (bool, error)
	Pin(context.Context, string) error
}

// PrivateBlockStore keeps encrypted blocks scoped to a RootCID and namespace.
type PrivateBlockPersistence interface {
	PutPrivateBlock(context.Context, RootCID, string, []byte) (string, error)
	PrivateBlockMetadata(context.Context, string) (PrivateBlockMetadata, error)
	IsPrivateBlock(context.Context, string) (bool, error)
	GetPublicBlock(context.Context, string) ([]byte, error)
}

// PrivateBlockExchangeStore is the narrow persistence port used by private peer exchange.
type PrivateBlockExchangeStore interface {
	ContentBlockStore
	PrivateBlockPersistence
}

// EntityManifestReader is the read-only entity-head port used by event replication.
type EntityManifestReader interface {
	EntityManifest(context.Context, RootCID) (EntityManifest, error)
}

// EntityDAGInstaller atomically validates and installs a complete entity DAG.
type EntityDAGInstaller interface {
	InstallEntityDAG(context.Context, EntityManifest, map[string][]byte) error
}

// EntitySyncPersistence is the provider-neutral port required for entity
// publication and recovery. InstallEntityDAG must not expose a partial head.
type EntitySyncPersistence interface {
	ContentBlockStore
	EntityManifestReader
	EntityDAGInstaller
}

// VerifiedBackupStore exports and restores a semantically verified PER store.
type VerifiedBackupStore interface {
	ExportBackup(context.Context, io.Writer) (BackupManifest, error)
	RestoreBackup(context.Context, io.Reader) (BackupManifest, error)
}

// AOSDefinitionBlockStore persists and retrieves immutable declarative definitions.
type AOSDefinitionBlockStore interface {
	PutAOSDefinitionBlock(context.Context, AOSDefinitionBlock) (string, error)
	GetAOSDefinitionBlock(context.Context, string) (AOSDefinitionBlock, error)
}

// EvidenceBlockVerifier validates content referenced by cognitive evidence.
type EvidenceBlockVerifier interface {
	VerifyCoreBeliefEvidence(context.Context, CoreBelief) error
	VerifyCoreBeliefsEvidence(context.Context, []CoreBelief) error
	VerifyCognitiveRecordBlocks(context.Context, CognitiveRecord) error
}

// CapabilityRevocationRepository durably records and queries signed revocations.
type CapabilityRevocationRepository interface {
	RevokeCapability(context.Context, string, string) error
	RevokeCapabilitySigned(context.Context, CapabilityRevocation) error
	ListCapabilityRevocations(context.Context) ([]CapabilityRevocation, error)
	IsCapabilityRevoked(context.Context, string, string) (bool, error)
}

// EntityManifestStore supports authenticated entity DAG exchange.
type EntityManifestStore interface {
	EntityManifest(context.Context, RootCID) (EntityManifest, error)
	InstallEntityDAG(context.Context, EntityManifest, map[string][]byte) error
}

// PersistenceStore is the complete durable boundary required by the PER runtime.
// Providers implement this contract; the runtime retains identity and transition authority.
type PersistenceStore interface {
	AtomicOutboxPersister
	OutboxStore
	RecordLoader
	ContentBlockStore
	PrivateBlockPersistence
	VerifiedBackupStore
	AOSDefinitionBlockStore
	EvidenceBlockVerifier
	CapabilityRevocationRepository
	EntitySyncPersistence
	PersistenceCapabilityProvider
	io.Closer
}

// PersistenceConfig is provider-neutral. Provider-specific values belong in Options;
// secrets must be supplied from a secret manager/environment and never logged.
type PersistenceConfig struct {
	Provider  string
	LocalPath string
	Endpoint  string
	Token     string
	Options   map[string]string
}

// PersistenceFactory opens one provider implementation.
type PersistenceFactory func(context.Context, PersistenceConfig) (PersistenceStore, error)

// PersistenceRegistry resolves provider names without coupling PER to provider SDKs.
type PersistenceRegistry struct {
	mu        sync.RWMutex
	factories map[string]PersistenceFactory
}

// NewPersistenceRegistry creates an empty, isolated provider registry.
func NewPersistenceRegistry() *PersistenceRegistry {
	return &PersistenceRegistry{factories: make(map[string]PersistenceFactory)}
}

// Register adds a provider once. Existing registrations cannot be silently replaced.
func (r *PersistenceRegistry) Register(name string, factory PersistenceFactory) error {
	if r == nil || factory == nil {
		return ErrInvalidConfig
	}
	name = normalizePersistenceProvider(name)
	if name == "" {
		return ErrInvalidConfig
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.factories[name]; exists {
		return fmt.Errorf("per: persistence provider %q already registered", name)
	}
	r.factories[name] = factory
	return nil
}

// Open constructs and validates a provider. An empty provider selects native storage.
func (r *PersistenceRegistry) Open(ctx context.Context, config PersistenceConfig) (PersistenceStore, error) {
	if r == nil {
		return nil, ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := normalizePersistenceProvider(config.Provider)
	if name == "" {
		name = "native"
	}
	r.mu.RLock()
	factory := r.factories[name]
	r.mu.RUnlock()
	if factory == nil {
		return nil, fmt.Errorf("per: persistence provider %q is not registered", name)
	}
	config.Provider = name
	config.Options = clonePersistenceOptions(config.Options)
	store, err := factory(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("per: open %q persistence: %w", name, err)
	}
	if store == nil {
		return nil, fmt.Errorf("per: provider %q returned a nil store", name)
	}
	if err := validatePersistenceCapabilities(store.Capabilities()); err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("per: provider %q does not satisfy runtime requirements: %w", name, err)
	}
	return store, nil
}

// NewDefaultPersistenceRegistry registers PER's native IPFS/Pebble implementation.
// External adapters are registered explicitly by the application composition root.
func NewDefaultPersistenceRegistry() *PersistenceRegistry {
	registry := NewPersistenceRegistry()
	_ = registry.Register("native", func(ctx context.Context, config PersistenceConfig) (PersistenceStore, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if strings.TrimSpace(config.LocalPath) == "" {
			return nil, ErrInvalidConfig
		}
		return OpenIPFSStore(config.LocalPath)
	})
	_ = registry.Register("cloudflare-do", func(ctx context.Context, config PersistenceConfig) (PersistenceStore, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		namespace := strings.TrimSpace(config.Options["namespace"])
		remote, err := NewCloudflareDatastore(config.Endpoint, config.Token, namespace)
		if err != nil {
			return nil, err
		}
		store, err := openIPFSStoreWithDatastore(ctx, remote)
		if err != nil {
			return nil, err
		}
		return &CloudflarePersistenceStore{IPFSStore: store, remote: remote}, nil
	})
	return registry
}

func normalizePersistenceProvider(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func clonePersistenceOptions(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	copied := make(map[string]string, len(values))
	for key, value := range values {
		copied[key] = value
	}
	return copied
}

func validatePersistenceCapabilities(capabilities PersistenceCapabilities) error {
	if capabilities.AtomicCommitScope != AtomicCommitStore &&
		capabilities.AtomicCommitScope != AtomicCommitRoot {
		return fmt.Errorf("atomic transition/outbox commit is required")
	}
	checks := []struct {
		name string
		ok   bool
	}{
		{"durable writes", capabilities.DurableWrites},
		{"content-addressed blocks", capabilities.ContentAddressedBlocks},
		{"CID verification", capabilities.CIDVerification},
		{"entity history recovery", capabilities.EntityHistoryRecovery},
		{"durable outbox leasing", capabilities.OutboxLeasing},
		{"private block isolation", capabilities.PrivateBlockIsolation},
		{"verified backup and restore", capabilities.VerifiedBackupRestore},
		{"AOS definition block storage", capabilities.AOSDefinitionBlocks},
		{"cognitive evidence block verification", capabilities.EvidenceBlockChecks},
		{"capability revocation persistence", capabilities.CapabilityRevocations},
		{"entity DAG synchronization storage", capabilities.EntityDAGSync},
	}
	for _, check := range checks {
		if !check.ok {
			return fmt.Errorf("%s is required", check.name)
		}
	}
	return nil
}

// Capabilities declares the guarantees of the native IPFS/Pebble store.
func (s *IPFSStore) Capabilities() PersistenceCapabilities {
	return PersistenceCapabilities{
		AtomicCommitScope:      AtomicCommitStore,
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
		CrossRootAtomicity:     false,
	}
}

var _ PersistenceStore = (*IPFSStore)(nil)
