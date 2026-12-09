package per

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"time"
)

// GlobalIPFS is a node-owned IPFS-global participant. Its implementation keeps
// content in that node's own Kubo repository, not in a commercial pinning API.
type GlobalIPFS interface {
	PutAndPinBlock(context.Context, string, []byte) error
	GetBlock(context.Context, string) ([]byte, error)
	PinBlock(context.Context, string) error
	VerifyPinnedBlock(context.Context, string) error
}

// AutonomousRetention bridges the existing local PER backup store to a
// separate node-owned IPFS-global Kubo repository. Neither path replaces the
// other, and retaining global content never writes it into the local backup.
type AutonomousRetention struct {
	local  *IPFSStore
	global GlobalIPFS
}

func NewAutonomousRetention(local *IPFSStore, global GlobalIPFS) (*AutonomousRetention, error) {
	if local == nil || global == nil {
		return nil, ErrInvalidConfig
	}
	return &AutonomousRetention{local: local, global: global}, nil
}

// PublishLocalBlock publishes an already persisted local block into this
// node's own Kubo repository and verifies its local pin. It does not upload to
// a third-party pinning provider.
func (r *AutonomousRetention) PublishLocalBlock(ctx context.Context, contentCID string) error {
	if r == nil || r.local == nil || r.global == nil {
		return ErrInvalidConfig
	}
	content, err := r.local.GetBlock(ctx, contentCID)
	if err != nil {
		return err
	}
	if err := r.global.PutAndPinBlock(ctx, contentCID, content); err != nil {
		return err
	}
	return r.global.VerifyPinnedBlock(ctx, contentCID)
}

// RetainGlobalBlock fetches a block through IPFS global (Bitswap via Kubo),
// pins it in this node's own Kubo repository, and verifies local retention.
// The local PER backup store is deliberately not modified.
func (r *AutonomousRetention) RetainGlobalBlock(ctx context.Context, contentCID string) error {
	if r == nil || r.global == nil {
		return ErrInvalidConfig
	}
	content, err := r.global.GetBlock(ctx, contentCID)
	if err != nil {
		return err
	}
	actualCID, err := ContentCID(content)
	if err != nil || actualCID != contentCID {
		return fmt.Errorf("%w: fetched global block does not match CID", ErrCorruptRecord)
	}
	if err := r.global.PinBlock(ctx, contentCID); err != nil {
		return err
	}
	return r.global.VerifyPinnedBlock(ctx, contentCID)
}

// RetentionReceipt is a signed proof that one PER node verified a CID as
// pinned in its own Kubo repository at VerifiedAt. The receipt is evidence,
// not consensus and not proof of future uptime.
type RetentionReceipt struct {
	SchemaVersion int       \`json:"schema_version"\`
	ContentCID    string    \`json:"content_cid"\`
	NodeID        NodeID    \`json:"node_id"\`
	PeerID        PeerID    \`json:"peer_id"\`
	VerifiedAt    time.Time \`json:"verified_at"\`
	OwnerKey      []byte    \`json:"owner_key"\`
	Signature     []byte    \`json:"signature"\`
}

type retentionSigningPayload struct {
	SchemaVersion int       \`json:"schema_version"\`
	ContentCID    string    \`json:"content_cid"\`
	NodeID        NodeID    \`json:"node_id"\`
	PeerID        PeerID    \`json:"peer_id"\`
	VerifiedAt    time.Time \`json:"verified_at"\`
	OwnerKey      []byte    \`json:"owner_key"\`
}

func (r RetentionReceipt) signingBytes() ([]byte, error) {
	return json.Marshal(retentionSigningPayload{
		SchemaVersion: r.SchemaVersion, ContentCID: r.ContentCID,
		NodeID: r.NodeID, PeerID: r.PeerID, VerifiedAt: r.VerifiedAt.UTC(),
		OwnerKey: r.OwnerKey,
	})
}

func SignRetentionReceipt(contentCID string, nodeID NodeID, peerID PeerID, verifiedAt time.Time, privateKey ed25519.PrivateKey) (RetentionReceipt, error) {
	if _, err := decodeRawCID(contentCID); err != nil || nodeID == "" || peerID == "" ||
		verifiedAt.IsZero() || len(privateKey) != ed25519.PrivateKeySize {
		return RetentionReceipt{}, ErrInvalidConfig
	}
	receipt := RetentionReceipt{
		SchemaVersion: 1, ContentCID: contentCID, NodeID: nodeID, PeerID: peerID,
		VerifiedAt: verifiedAt.UTC(),
		OwnerKey: append([]byte(nil), privateKey.Public().(ed25519.PublicKey)...),
	}
	payload, err := receipt.signingBytes()
	if err != nil {
		return RetentionReceipt{}, err
	}
	receipt.Signature = ed25519.Sign(privateKey, payload)
	return receipt, nil
}

func VerifyRetentionReceipt(receipt RetentionReceipt) error {
	if receipt.SchemaVersion != 1 || receipt.NodeID == "" || receipt.PeerID == "" ||
		receipt.VerifiedAt.IsZero() || len(receipt.OwnerKey) != ed25519.PublicKeySize ||
		len(receipt.Signature) != ed25519.SignatureSize {
		return ErrCorruptRecord
	}
	if _, err := decodeRawCID(receipt.ContentCID); err != nil {
		return err
	}
	payload, err := receipt.signingBytes()
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(receipt.OwnerKey), payload, receipt.Signature) {
		return ErrANSUnauthorized
	}
	return nil
}

// RetainAndAttest retains a block in this node's Kubo repository and signs a
// receipt only after Kubo confirms a local pin and CID-verified read.
func (r *AutonomousRetention) RetainAndAttest(ctx context.Context, contentCID string, nodeID NodeID, peerID PeerID, privateKey ed25519.PrivateKey) (RetentionReceipt, error) {
	if err := r.RetainGlobalBlock(ctx, contentCID); err != nil {
		return RetentionReceipt{}, err
	}
	return SignRetentionReceipt(contentCID, nodeID, peerID, time.Now().UTC(), privateKey)
}

type RetentionPolicy struct {
	MinimumReplicas int
	DistinctNodeIDs bool
	DistinctPeerIDs bool
}

// RetentionReceiptAuthorizer binds a signed receipt's claimed NodeID and
// PeerID to the actual PER node identity/custody registry before it counts.
type RetentionReceiptAuthorizer interface {
	AuthorizeRetentionReceipt(context.Context, RetentionReceipt) error
}

// ValidateRetentionSet counts only valid, identity-authorized, distinct
// receipts. It does not elect a leader or claim distributed consensus.
func ValidateRetentionSet(ctx context.Context, contentCID string, receipts []RetentionReceipt, policy RetentionPolicy, authorizer RetentionReceiptAuthorizer) error {
	if _, err := decodeRawCID(contentCID); err != nil {
		return err
	}
	if policy.MinimumReplicas < 1 || authorizer == nil {
		return ErrInvalidConfig
	}
	nodes := make(map[NodeID]struct{})
	peers := make(map[PeerID]struct{})
	valid := 0
	for _, receipt := range receipts {
		if receipt.ContentCID != contentCID || VerifyRetentionReceipt(receipt) != nil {
			continue
		}
		if err := authorizer.AuthorizeRetentionReceipt(ctx, receipt); err != nil {
			continue
		}
		if policy.DistinctNodeIDs {
			if _, exists := nodes[receipt.NodeID]; exists {
				continue
			}
		}
		if policy.DistinctPeerIDs {
			if _, exists := peers[receipt.PeerID]; exists {
				continue
			}
		}
		nodes[receipt.NodeID] = struct{}{}
		peers[receipt.PeerID] = struct{}{}
		valid++
	}
	if valid < policy.MinimumReplicas {
		return fmt.Errorf("per: retention threshold not met: have %d verified replicas, require %d", valid, policy.MinimumReplicas)
	}
	return nil
}
