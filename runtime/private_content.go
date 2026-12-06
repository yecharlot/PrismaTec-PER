package per

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"time"

	datastore "github.com/ipfs/go-datastore"
	"github.com/ipfs/go-datastore/query"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
)

const (
	privateBlockEnvelopeVersion = byte(1)
	privateBlockNonceSize       = 12
	privateBlockKeySize         = 32
	maxCapabilityTokenSize      = 16 << 10

	CapabilityRead      = "read"
	CapabilityWrite     = "write"
	CapabilityReplicate = "replicate"
)

var privateBlockMagic = [4]byte{'P', 'E', 'R', 'P'}

// PrivateBlockMetadata is stored atomically with the ciphertext CID. It contains
// scope metadata only; encryption keys are never persisted in IPFSStore.
type PrivateBlockMetadata struct {
	RootCID   RootCID `json:"root_cid"`
	Namespace string  `json:"namespace"`
}

// PrivateBlockKey is a 256-bit content-encryption key. Applications own its
// lifecycle and must not persist it beside the ciphertext blocks.
type PrivateBlockKey [privateBlockKeySize]byte

// GeneratePrivateBlockKey creates a cryptographically random AES-256 key.
func GeneratePrivateBlockKey() (PrivateBlockKey, error) {
	var key PrivateBlockKey
	if _, err := io.ReadFull(rand.Reader, key[:]); err != nil {
		return PrivateBlockKey{}, fmt.Errorf("per: generate private content key: %w", err)
	}
	return key, nil
}

// PrivateBlockStore encrypts plaintext before content addressing and stores
// ciphertext plus its scope marker in the durable IPFSStore.
type PrivateBlockStore struct {
	store *IPFSStore
}

func NewPrivateBlockStore(store *IPFSStore) (*PrivateBlockStore, error) {
	if store == nil {
		return nil, ErrInvalidConfig
	}
	return &PrivateBlockStore{store: store}, nil
}

// Put encrypts a block using AES-256-GCM. RootCID and namespace are
// authenticated as associated data, preventing ciphertext relocation.
func (s *PrivateBlockStore) Put(ctx context.Context, root RootCID, namespace string, plaintext []byte, key PrivateBlockKey) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if s == nil || s.store == nil || root == "" || namespace == "" {
		return "", ErrInvalidConfig
	}
	if len(plaintext) > maxExchangeBlockSize-aes.BlockSize-privateBlockNonceSize-5 {
		return "", fmt.Errorf("%w: private block exceeds exchange size limit", ErrInvalidConfig)
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("per: generate private block nonce: %w", err)
	}
	ciphertext := aead.Seal(nil, nonce, plaintext, privateBlockAAD(root, namespace))
	envelope := make([]byte, 0, len(privateBlockMagic)+1+len(nonce)+len(ciphertext))
	envelope = append(envelope, privateBlockMagic[:]...)
	envelope = append(envelope, privateBlockEnvelopeVersion)
	envelope = append(envelope, nonce...)
	envelope = append(envelope, ciphertext...)
	return s.store.PutPrivateBlock(ctx, root, namespace, envelope)
}

// Get checks the stored scope and CID, then authenticates and decrypts the
// envelope. A wrong key, wrong scope, malformed envelope, or tampering fails closed.
func (s *PrivateBlockStore) Get(ctx context.Context, root RootCID, namespace, contentCID string, key PrivateBlockKey) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.store == nil || root == "" || namespace == "" {
		return nil, ErrInvalidConfig
	}
	metadata, err := s.store.PrivateBlockMetadata(ctx, contentCID)
	if err != nil {
		return nil, err
	}
	if metadata.RootCID != root || metadata.Namespace != namespace {
		return nil, ErrPrivateContentAccessDenied
	}
	envelope, err := s.store.GetBlock(ctx, contentCID)
	if err != nil {
		return nil, err
	}
	minimum := len(privateBlockMagic) + 1 + privateBlockNonceSize + 16
	if len(envelope) < minimum || string(envelope[:4]) != string(privateBlockMagic[:]) ||
		envelope[4] != privateBlockEnvelopeVersion {
		return nil, ErrCorruptRecord
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonceStart := len(privateBlockMagic) + 1
	nonceEnd := nonceStart + aead.NonceSize()
	if len(envelope) < nonceEnd+aead.Overhead() {
		return nil, ErrCorruptRecord
	}
	plaintext, err := aead.Open(nil, envelope[nonceStart:nonceEnd], envelope[nonceEnd:], privateBlockAAD(root, namespace))
	if err != nil {
		return nil, ErrPrivateContentAccessDenied
	}
	return plaintext, nil
}

func privateBlockAAD(root RootCID, namespace string) []byte {
	const domain = "PrismaTec-PER/private-block/v1"
	rootBytes, namespaceBytes := []byte(root), []byte(namespace)
	out := make([]byte, 0, len(domain)+8+len(rootBytes)+len(namespaceBytes))
	out = append(out, domain...)
	out = append(out, 0)
	var size [4]byte
	binary.BigEndian.PutUint32(size[:], uint32(len(rootBytes)))
	out = append(out, size[:]...)
	out = append(out, rootBytes...)
	binary.BigEndian.PutUint32(size[:], uint32(len(namespaceBytes)))
	out = append(out, size[:]...)
	out = append(out, namespaceBytes...)
	return out
}

// ContentCapability is a signed, narrowly scoped grant for one encrypted CID.
// The token never carries the content-encryption key.
type ContentCapability struct {
	SchemaVersion int       `json:"schema_version"`
	RootCID       RootCID   `json:"root_cid"`
	Namespace     string    `json:"namespace"`
	ContentCID    string    `json:"content_cid"`
	SubjectPeerID string    `json:"subject_peer_id"`
	IssuerPeerID  string    `json:"issuer_peer_id"`
	Operations    []string  `json:"operations"`
	Serial        string    `json:"serial"`
	NotBefore     time.Time `json:"not_before"`
	ExpiresAt     time.Time `json:"expires_at"`
	Signature     []byte    `json:"signature"`
}

type capabilitySigningPayload struct {
	SchemaVersion int       `json:"schema_version"`
	RootCID       RootCID   `json:"root_cid"`
	Namespace     string    `json:"namespace"`
	ContentCID    string    `json:"content_cid"`
	SubjectPeerID string    `json:"subject_peer_id"`
	IssuerPeerID  string    `json:"issuer_peer_id"`
	Operations    []string  `json:"operations"`
	Serial        string    `json:"serial"`
	NotBefore     time.Time `json:"not_before"`
	ExpiresAt     time.Time `json:"expires_at"`
}

func capabilitySigningBytes(capability ContentCapability) ([]byte, error) {
	operations := append([]string(nil), capability.Operations...)
	sort.Strings(operations)
	return json.Marshal(capabilitySigningPayload{
		SchemaVersion: capability.SchemaVersion,
		RootCID:       capability.RootCID,
		Namespace:     capability.Namespace,
		ContentCID:    capability.ContentCID,
		SubjectPeerID: capability.SubjectPeerID,
		IssuerPeerID:  capability.IssuerPeerID,
		Operations:    operations,
		Serial:        capability.Serial,
		NotBefore:     capability.NotBefore.UTC(),
		ExpiresAt:     capability.ExpiresAt.UTC(),
	})
}

// NewCapabilitySerial returns an unpredictable identifier suitable for
// revocation indexing. It is not a secret or an authorization credential.
func NewCapabilitySerial() (string, error) {
	var serial [24]byte
	if _, err := io.ReadFull(rand.Reader, serial[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", serial[:]), nil
}

// SignContentCapability binds a grant to the signing host's Ed25519 PeerID.
func SignContentCapability(h host.Host, capability *ContentCapability) error {
	if h == nil || capability == nil {
		return ErrInvalidConfig
	}
	privateKey := h.Peerstore().PrivKey(h.ID())
	if privateKey == nil || privateKey.Type() != crypto.Ed25519 {
		return fmt.Errorf("%w: capability issuer must have an Ed25519 host identity", ErrInvalidConfig)
	}
	capability.SchemaVersion = 1
	capability.IssuerPeerID = h.ID().String()
	if err := validateCapability(*capability); err != nil {
		return err
	}
	payload, err := capabilitySigningBytes(*capability)
	if err != nil {
		return err
	}
	signature, err := privateKey.Sign(payload)
	if err != nil {
		return fmt.Errorf("per: sign content capability: %w", err)
	}
	capability.Signature = signature
	return nil
}

func validateCapability(capability ContentCapability) error {
	if capability.SchemaVersion != 1 || capability.RootCID == "" || capability.Namespace == "" || capability.Serial == "" ||
		capability.SubjectPeerID == "" || capability.IssuerPeerID == "" ||
		capability.NotBefore.IsZero() || capability.ExpiresAt.IsZero() ||
		!capability.ExpiresAt.After(capability.NotBefore) {
		return ErrInvalidCapability
	}
	if _, err := decodeRawCID(capability.ContentCID); err != nil {
		return ErrInvalidCapability
	}
	if _, err := peer.Decode(capability.SubjectPeerID); err != nil {
		return ErrInvalidCapability
	}
	if _, err := peer.Decode(capability.IssuerPeerID); err != nil {
		return ErrInvalidCapability
	}
	if len(capability.Operations) == 0 {
		return ErrInvalidCapability
	}
	seen := make(map[string]struct{}, len(capability.Operations))
	for _, operation := range capability.Operations {
		if operation != CapabilityRead && operation != CapabilityWrite && operation != CapabilityReplicate {
			return ErrInvalidCapability
		}
		if _, ok := seen[operation]; ok {
			return ErrInvalidCapability
		}
		seen[operation] = struct{}{}
	}
	return nil
}

type CapabilityRevocationStore interface {
	IsCapabilityRevoked(context.Context, string, string) (bool, error)
}

type CapabilityKeyResolver interface {
	PublicKey(context.Context, peer.ID) (crypto.PubKey, error)
}

// StaticCapabilityKeyResolver is an immutable mapping of trusted issuer PeerIDs
// to their Ed25519 public keys. Unknown issuers fail closed.
type StaticCapabilityKeyResolver struct {
	keys map[peer.ID]crypto.PubKey
}

func NewStaticCapabilityKeyResolver(keys map[peer.ID]crypto.PubKey) (*StaticCapabilityKeyResolver, error) {
	if len(keys) == 0 {
		return nil, ErrInvalidConfig
	}
	copied := make(map[peer.ID]crypto.PubKey, len(keys))
	for id, key := range keys {
		if id == "" || key == nil || key.Type() != crypto.Ed25519 {
			return nil, ErrInvalidConfig
		}
		derived, err := peer.IDFromPublicKey(key)
		if err != nil || derived != id {
			return nil, ErrInvalidConfig
		}
		copied[id] = key
	}
	return &StaticCapabilityKeyResolver{keys: copied}, nil
}

func (r *StaticCapabilityKeyResolver) PublicKey(ctx context.Context, issuer peer.ID) (crypto.PubKey, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r == nil || issuer == "" {
		return nil, ErrInvalidConfig
	}
	key := r.keys[issuer]
	if key == nil {
		return nil, ErrPrivateContentAccessDenied
	}
	return key, nil
}

// VerifyContentCapability checks issuer trust/signature, requester binding,
// exact CID and namespace scope, operation, validity interval, and revocation.
func VerifyContentCapability(ctx context.Context, capability ContentCapability, requester peer.ID, root RootCID, namespace, contentCID, operation string, issuerKey crypto.PubKey, revocations CapabilityRevocationStore, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if issuerKey == nil || issuerKey.Type() != crypto.Ed25519 || requester == "" ||
		root == "" || namespace == "" || contentCID == "" || operation == "" || revocations == nil {
		return ErrInvalidCapability
	}
	if err := validateCapability(capability); err != nil {
		return err
	}
	issuerID, err := peer.IDFromPublicKey(issuerKey)
	if err != nil || issuerID.String() != capability.IssuerPeerID {
		return ErrPrivateContentAccessDenied
	}
	if capability.SubjectPeerID != requester.String() || capability.RootCID != root ||
		capability.Namespace != namespace || capability.ContentCID != contentCID {
		return ErrPrivateContentAccessDenied
	}
	allowed := false
	for _, candidate := range capability.Operations {
		if candidate == operation {
			allowed = true
			break
		}
	}
	if !allowed || now.Before(capability.NotBefore) || !now.Before(capability.ExpiresAt) {
		return ErrPrivateContentAccessDenied
	}
	payload, err := capabilitySigningBytes(capability)
	if err != nil {
		return err
	}
	valid, err := issuerKey.Verify(payload, capability.Signature)
	if err != nil || !valid {
		return ErrPrivateContentAccessDenied
	}
	if revocations != nil {
		revoked, err := revocations.IsCapabilityRevoked(ctx, capability.IssuerPeerID, capability.Serial)
		if err != nil {
			return err
		}
		if revoked {
			return ErrPrivateContentAccessDenied
		}
	}
	return nil
}

// SignedCapabilityAuthorizer enforces read grants before a private block is
// served. Trust resolution and revocation persistence are supplied explicitly.
type SignedCapabilityAuthorizer struct {
	keys        CapabilityKeyResolver
	revocations CapabilityRevocationStore
}

func NewSignedCapabilityAuthorizer(keys CapabilityKeyResolver, revocations CapabilityRevocationStore) (*SignedCapabilityAuthorizer, error) {
	if keys == nil || revocations == nil {
		return nil, ErrInvalidConfig
	}
	return &SignedCapabilityAuthorizer{keys: keys, revocations: revocations}, nil
}

func (a *SignedCapabilityAuthorizer) AuthorizeBlock(ctx context.Context, requester peer.ID, root RootCID, namespace, contentCID string, token []byte) error {
	if a == nil || a.keys == nil || requester == "" || len(token) == 0 || len(token) > maxCapabilityTokenSize {
		return ErrPrivateContentAccessDenied
	}
	var capability ContentCapability
	if err := json.Unmarshal(token, &capability); err != nil {
		return ErrPrivateContentAccessDenied
	}
	issuer, err := peer.Decode(capability.IssuerPeerID)
	if err != nil {
		return ErrPrivateContentAccessDenied
	}
	key, err := a.keys.PublicKey(ctx, issuer)
	if err != nil {
		return err
	}
	return VerifyContentCapability(ctx, capability, requester, root, namespace, contentCID, CapabilityRead, key, a.revocations, time.Now())
}

var _ CapabilityRevocationStore = (*IPFSStore)(nil)

// CapabilityRevocation is a durable revocation fact that can be replayed to
// peers after reconnecting. It contains no capability token or encryption key.
type CapabilityRevocation struct {
	IssuerPeerID string    `json:"issuer_peer_id"`
	Serial       string    `json:"serial"`
	RecordedAt   time.Time `json:"recorded_at"`
	Signature    []byte    `json:"signature,omitempty"`
}

type capabilityRevocationSigningPayload struct {
	IssuerPeerID string    `json:"issuer_peer_id"`
	Serial       string    `json:"serial"`
	RecordedAt   time.Time `json:"recorded_at"`
}

// SignCapabilityRevocation creates an issuer-authenticated revocation fact.
// The signature survives relaying, so a peer can replay another issuer's
// revocation without impersonating that issuer at the GossipSub layer.
func SignCapabilityRevocation(h host.Host, serial string) (CapabilityRevocation, error) {
	if h == nil || serial == "" || len(serial) > 256 {
		return CapabilityRevocation{}, ErrInvalidCapability
	}
	privateKey := h.Peerstore().PrivKey(h.ID())
	if privateKey == nil || privateKey.Type() != crypto.Ed25519 {
		return CapabilityRevocation{}, ErrInvalidConfig
	}
	revocation := CapabilityRevocation{
		IssuerPeerID: h.ID().String(), Serial: serial, RecordedAt: time.Now().UTC(),
	}
	payload, err := capabilityRevocationSigningBytes(revocation)
	if err != nil {
		return CapabilityRevocation{}, err
	}
	revocation.Signature, err = privateKey.Sign(payload)
	if err != nil {
		return CapabilityRevocation{}, err
	}
	return revocation, nil
}

func capabilityRevocationSigningBytes(revocation CapabilityRevocation) ([]byte, error) {
	return json.Marshal(capabilityRevocationSigningPayload{
		IssuerPeerID: revocation.IssuerPeerID,
		Serial: revocation.Serial,
		RecordedAt: revocation.RecordedAt.UTC(),
	})
}

// VerifyCapabilityRevocation verifies the self-certifying Ed25519 PeerID
// against the issuer's signature. A transport relay cannot forge the fact.
func VerifyCapabilityRevocation(revocation CapabilityRevocation) error {
	if revocation.IssuerPeerID == "" || revocation.Serial == "" ||
		len(revocation.Serial) > 256 || revocation.RecordedAt.IsZero() || len(revocation.Signature) == 0 {
		return ErrInvalidCapability
	}
	issuer, err := peer.Decode(revocation.IssuerPeerID)
	if err != nil {
		return ErrInvalidCapability
	}
	publicKey, err := issuer.ExtractPublicKey()
	if err != nil || publicKey == nil || publicKey.Type() != crypto.Ed25519 {
		return ErrInvalidCapability
	}
	payload, err := capabilityRevocationSigningBytes(revocation)
	if err != nil {
		return err
	}
	valid, err := publicKey.Verify(payload, revocation.Signature)
	if err != nil || !valid {
		return ErrPrivateContentAccessDenied
	}
	return nil
}

func capabilityRevocationKey(issuer, serial string) datastore.Key {
	return datastore.NewKey("/per/capabilities/revoked/" + idKey(issuer+"\x00"+serial))
}

func capabilityRevocationEventKey(issuer, serial string) datastore.Key {
	return datastore.NewKey("/per/capabilities/revocation-events/" + idKey(issuer+"\x00"+serial))
}

// RevokeCapability persists a local legacy marker. New distributed revocations
// should use RevokeCapabilitySigned so relays can prove issuer authority.
func (s *IPFSStore) RevokeCapability(ctx context.Context, issuer, serial string) error {
	return s.storeCapabilityRevocation(ctx, CapabilityRevocation{
		IssuerPeerID: issuer, Serial: serial, RecordedAt: time.Now().UTC(),
	})
}

// RevokeCapabilitySigned verifies the issuer's signature before persisting a
// replayable revocation. Repeated delivery is idempotent by issuer and serial.
func (s *IPFSStore) RevokeCapabilitySigned(ctx context.Context, revocation CapabilityRevocation) error {
	if err := VerifyCapabilityRevocation(revocation); err != nil {
		return err
	}
	return s.storeCapabilityRevocation(ctx, revocation)
}

func (s *IPFSStore) storeCapabilityRevocation(ctx context.Context, record CapabilityRevocation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil || s.db == nil || record.IssuerPeerID == "" || record.Serial == "" ||
		len(record.IssuerPeerID) > 256 || len(record.Serial) > 256 {
		return ErrInvalidCapability
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	encoded, err := json.Marshal(record)
	if err != nil {
		return err
	}
	batch, err := s.db.Batch(ctx)
	if err != nil {
		return err
	}
	if err := batch.Put(ctx, capabilityRevocationKey(record.IssuerPeerID, record.Serial), []byte("revoked")); err != nil {
		return err
	}
	if err := batch.Put(ctx, capabilityRevocationEventKey(record.IssuerPeerID, record.Serial), encoded); err != nil {
		return err
	}
	return batch.Commit(ctx)
}

// ListCapabilityRevocations returns a stable snapshot of locally known
// revocations. Gossip transports these facts; this store remains authoritative.
func (s *IPFSStore) ListCapabilityRevocations(ctx context.Context) ([]CapabilityRevocation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.db == nil {
		return nil, ErrInvalidConfig
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	results, err := s.db.Query(ctx, query.Query{Prefix: "/per/capabilities/revocation-events"})
	if err != nil {
		return nil, err
	}
	defer results.Close()
	entries, err := results.Rest()
	if err != nil {
		return nil, err
	}
	revocations := make([]CapabilityRevocation, 0, len(entries))
	for _, entry := range entries {
		var revocation CapabilityRevocation
		if err := json.Unmarshal(entry.Value, &revocation); err != nil ||
			revocation.IssuerPeerID == "" || revocation.Serial == "" {
			return nil, ErrCorruptRecord
		}
		revocations = append(revocations, revocation)
	}
	sort.Slice(revocations, func(i, j int) bool {
		if revocations[i].IssuerPeerID == revocations[j].IssuerPeerID {
			return revocations[i].Serial < revocations[j].Serial
		}
		return revocations[i].IssuerPeerID < revocations[j].IssuerPeerID
	})
	return revocations, nil
}

func (s *IPFSStore) IsCapabilityRevoked(ctx context.Context, issuer, serial string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if s == nil || s.db == nil || issuer == "" || serial == "" {
		return false, ErrInvalidCapability
	}
	_, err := s.db.Get(ctx, capabilityRevocationKey(issuer, serial))
	if errors.Is(err, datastore.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
