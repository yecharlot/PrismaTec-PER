package per

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	cid "github.com/ipfs/go-cid"
	datastore "github.com/ipfs/go-datastore"
)

// ANSScope separates names that are visible only inside one PER network from
// names intended for the global PER network. A local name is never implicitly
// promoted to global scope.
type ANSScope string

const (
	ANSScopeLocal  ANSScope = "local"
	ANSScopeGlobal ANSScope = "global"
)

var (
	ErrANSInvalidRecord = errors.New("per: invalid ANS record")
	ErrANSNotFound      = errors.New("per: ANS name not found")
	ErrANSConflict      = errors.New("per: ANS record conflicts with the current owner or version")
	ErrANSUnauthorized  = errors.New("per: ANS signature is not authorized")
)

// ANSProvider identifies a node that currently offers the application's
// content. Provider locations are hints; the CID and PER authorization remain
// authoritative.
type ANSProvider struct {
	NodeID NodeID `json:"node_id"`
	PeerID PeerID `json:"peer_id"`
}

// ANSRecord binds a human-readable ANS name to a persistent PER organism and
// one immutable application content version. Version is the ANS name revision;
// EntityVersion is the PER organism snapshot whose owner key authorized it.
// They are independent counters. Local records require NetworkID; global
// records use the global namespace. The owner signs every mutation.
type ANSRecord struct {
	Scope         ANSScope      `json:"scope"`
	NetworkID     string        `json:"network_id,omitempty"`
	Name          string        `json:"name"`
	RootCID       RootCID       `json:"root_cid"`
	Version       uint64        `json:"version"`
	EntityVersion uint64        `json:"entity_version,omitempty"`
	ContentCID    string        `json:"content_cid"`
	Providers     []ANSProvider `json:"providers,omitempty"`
	OwnerKey      []byte        `json:"owner_key"`
	UpdatedAt     time.Time     `json:"updated_at"`
	Tombstone     bool          `json:"tombstone,omitempty"`
	Signature     []byte        `json:"signature"`
}

type ansSigningPayload struct {
	Scope         ANSScope      `json:"scope"`
	NetworkID     string        `json:"network_id,omitempty"`
	Name          string        `json:"name"`
	RootCID       RootCID       `json:"root_cid"`
	Version       uint64        `json:"version"`
	EntityVersion uint64        `json:"entity_version,omitempty"`
	ContentCID    string        `json:"content_cid,omitempty"`
	Providers     []ANSProvider `json:"providers,omitempty"`
	OwnerKey      []byte        `json:"owner_key"`
	UpdatedAt     time.Time     `json:"updated_at"`
	Tombstone     bool          `json:"tombstone,omitempty"`
}

// ANSRegistry stores signed ANS records in PER's existing local IPFS datastore.
// It does not replace that local backup store with IPFS global. Global
// propagation is an explicit network operation performed after registration.
type ANSRegistry struct {
	store      *IPFSStore
	authorizer ANSRecordAuthorizer
	mu         sync.Mutex
}

func NewANSRegistry(store *IPFSStore) (*ANSRegistry, error) {
	if store == nil || store.db == nil {
		return nil, ErrInvalidConfig
	}
	return &ANSRegistry{store: store}, nil
}

// NewANSRegistryWithAuthorizer requires RootCID ownership validation for every
// registration. It is the production constructor; the basic constructor is
// retained for isolated registry use and compatibility tests.
func NewANSRegistryWithAuthorizer(store *IPFSStore, authorizer ANSRecordAuthorizer) (*ANSRegistry, error) {
	if store == nil || store.db == nil || authorizer == nil {
		return nil, ErrInvalidConfig
	}
	return &ANSRegistry{store: store, authorizer: authorizer}, nil
}

func (r *ANSRegistry) authorizeRecord(ctx context.Context, record ANSRecord) error {
	if err := verifyANSRecord(record); err != nil {
		return err
	}
	if r != nil && r.authorizer != nil {
		return r.authorizer.AuthorizeANSRecord(ctx, record)
	}
	return nil
}

// SignANSRecord signs a record with the owner's Ed25519 key. Callers should set
// ANS Version, EntityVersion, UpdatedAt and the correct scope before signing.
func SignANSRecord(record ANSRecord, privateKey ed25519.PrivateKey) (ANSRecord, error) {
	if len(privateKey) != ed25519.PrivateKeySize {
		return ANSRecord{}, ErrANSInvalidRecord
	}
	record.OwnerKey = append([]byte(nil), privateKey.Public().(ed25519.PublicKey)...)
	record.Providers = canonicalANSProviders(record.Providers)
	payload, err := record.signingBytes()
	if err != nil {
		return ANSRecord{}, err
	}
	record.Signature = ed25519.Sign(privateKey, payload)
	return record, nil
}

func (r ANSRecord) signingBytes() ([]byte, error) {
	payload := ansSigningPayload{
		Scope: r.Scope, NetworkID: r.NetworkID, Name: r.Name,
		RootCID: r.RootCID, Version: r.Version, EntityVersion: r.EntityVersion, ContentCID: r.ContentCID,
		Providers: canonicalANSProviders(r.Providers), OwnerKey: r.OwnerKey,
		UpdatedAt: r.UpdatedAt.UTC(), Tombstone: r.Tombstone,
	}
	return json.Marshal(payload)
}

func canonicalANSProviders(providers []ANSProvider) []ANSProvider {
	out := append([]ANSProvider(nil), providers...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].NodeID == out[j].NodeID {
			return out[i].PeerID < out[j].PeerID
		}
		return out[i].NodeID < out[j].NodeID
	})
	return out
}

func validateANSRecord(record ANSRecord) error {
	if record.Scope != ANSScopeLocal && record.Scope != ANSScopeGlobal {
		return ErrANSInvalidRecord
	}
	if record.Scope == ANSScopeLocal && strings.TrimSpace(record.NetworkID) == "" {
		return fmt.Errorf("%w: local names require a network ID", ErrANSInvalidRecord)
	}
	if record.Scope == ANSScopeGlobal && record.NetworkID != "" {
		return fmt.Errorf("%w: global names cannot carry a local network ID", ErrANSInvalidRecord)
	}
	name := strings.TrimSuffix(record.Name, ".")
	if name != record.Name || len(name) == 0 || len(name) > 253 || name != strings.ToLower(name) || !strings.HasSuffix(name, ".ans") {
		return fmt.Errorf("%w: name must be a lowercase fully-qualified .ans name", ErrANSInvalidRecord)
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ErrANSInvalidRecord
		}
		for _, ch := range label {
			if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-') {
				return ErrANSInvalidRecord
			}
		}
	}
	if record.RootCID == "" || record.Version == 0 || len(record.OwnerKey) != ed25519.PublicKeySize ||
		len(record.Signature) != ed25519.SignatureSize || record.UpdatedAt.IsZero() {
		return ErrANSInvalidRecord
	}
	if record.Tombstone {
		if record.ContentCID != "" {
			return ErrANSInvalidRecord
		}
	} else {
		decoded, err := cid.Decode(record.ContentCID)
		if err != nil || decoded.Version() != 1 || decoded.Type() != cid.Raw {
			return fmt.Errorf("%w: content must be a CIDv1 raw block", ErrANSInvalidRecord)
		}
	}
	for _, provider := range record.Providers {
		if provider.NodeID == "" && provider.PeerID == "" {
			return ErrANSInvalidRecord
		}
	}
	return nil
}

func ansRecordKey(scope ANSScope, networkID, name string) datastore.Key {
	namespace := "global"
	if scope == ANSScopeLocal {
		sum := sha256.Sum256([]byte(networkID))
		namespace = "local/" + hex.EncodeToString(sum[:])
	}
	return datastore.NewKey("/per/ans/" + namespace + "/" + name)
}

func verifyANSRecord(record ANSRecord) error {
	if err := validateANSRecord(record); err != nil {
		return err
	}
	payload, err := record.signingBytes()
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(record.OwnerKey), payload, record.Signature) {
		return ErrANSUnauthorized
	}
	return nil
}

// Register validates the owner's signature and, when configured, the RootCID
// authority before persisting the record. Owner-key changes are accepted only
// by an authorized registry after a valid PER ownership transfer. Updates
// remain strictly versioned and RootCID-stable; this is not distributed consensus.
func (r *ANSRegistry) Register(ctx context.Context, record ANSRecord) error {
	return r.register(ctx, record, false)
}

// RegisterDiscovered accepts an owner-signed global record as a first-seen
// checkpoint, even when its ANS version is greater than one. When this registry
// has a RootCID authorizer, the complete PER history is verified before the
// checkpoint is stored, including ownership transfers.
func (r *ANSRegistry) RegisterDiscovered(ctx context.Context, record ANSRecord) error {
	if record.Scope != ANSScopeGlobal || record.NetworkID != "" {
		return ErrANSInvalidRecord
	}
	return r.register(ctx, record, true)
}

func (r *ANSRegistry) register(ctx context.Context, record ANSRecord, allowInitialCheckpoint bool) error {
	if r == nil || r.store == nil || r.store.db == nil {
		return ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := r.authorizeRecord(ctx, record); err != nil {
		return err
	}
	record.Providers = canonicalANSProviders(record.Providers)
	r.mu.Lock()
	defer r.mu.Unlock()

	key := ansRecordKey(record.Scope, record.NetworkID, record.Name)
	previousBytes, err := r.store.db.Get(ctx, key)
	if err == nil {
		var previous ANSRecord
		if json.Unmarshal(previousBytes, &previous) != nil || verifyANSRecord(previous) != nil {
			return ErrCorruptRecord
		}
		if previous.RootCID != record.RootCID || record.Version < previous.Version {
			return ErrANSConflict
		}
		if !ed25519.PublicKey(previous.OwnerKey).Equal(ed25519.PublicKey(record.OwnerKey)) && r.authorizer == nil {
			return ErrANSConflict
		}
		if record.Version == previous.Version {
			current, _ := json.Marshal(previous)
			next, _ := json.Marshal(record)
			if string(current) == string(next) {
				return nil
			}
			return ErrANSConflict
		}
	} else if !errors.Is(err, datastore.ErrNotFound) {
		return err
	} else if record.Version != 1 && !allowInitialCheckpoint {
		return ErrANSConflict
	}

	encoded, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return r.store.db.Put(ctx, key, encoded)
}

// Resolve resolves only within the explicitly requested namespace. This
// prevents a local name from leaking into or shadowing the global namespace.
func (r *ANSRegistry) Resolve(ctx context.Context, scope ANSScope, networkID, name string) (ANSRecord, error) {
	if r == nil || r.store == nil || r.store.db == nil {
		return ANSRecord{}, ErrInvalidConfig
	}
	probe := ANSRecord{Scope: scope, NetworkID: networkID, Name: name}
	if scope != ANSScopeLocal && scope != ANSScopeGlobal {
		return ANSRecord{}, ErrANSInvalidRecord
	}
	if scope == ANSScopeLocal && strings.TrimSpace(networkID) == "" {
		return ANSRecord{}, ErrANSInvalidRecord
	}
	if scope == ANSScopeGlobal && networkID != "" {
		return ANSRecord{}, ErrANSInvalidRecord
	}
	if err := validateANSName(probe.Name); err != nil {
		return ANSRecord{}, err
	}
	encoded, err := r.store.db.Get(ctx, ansRecordKey(scope, networkID, name))
	if errors.Is(err, datastore.ErrNotFound) {
		return ANSRecord{}, ErrANSNotFound
	}
	if err != nil {
		return ANSRecord{}, err
	}
	var record ANSRecord
	if err := json.Unmarshal(encoded, &record); err != nil {
		return ANSRecord{}, ErrCorruptRecord
	}
	if err := verifyANSRecord(record); err != nil {
		return ANSRecord{}, fmt.Errorf("%w: stored record failed verification", ErrCorruptRecord)
	}
	if record.Tombstone {
		return ANSRecord{}, ErrANSNotFound
	}
	return record, nil
}

func validateANSName(name string) error {
	probe := ANSRecord{Scope: ANSScopeGlobal, Name: name, RootCID: "validation", Version: 1,
		ContentCID: "bafkqaaa", OwnerKey: make([]byte, ed25519.PublicKeySize),
		UpdatedAt: time.Unix(1, 0), Signature: make([]byte, ed25519.SignatureSize)}
	return validateANSRecord(probe)
}
