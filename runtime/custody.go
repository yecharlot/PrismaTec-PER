package per

import (
	"context"
	"fmt"

	"github.com/libp2p/go-libp2p/core/peer"
)

// CustodyAuthorizer decides whether a transport identity is trusted to
// represent a particular persistent entity. Signature verification remains
// mandatory and is performed before this policy is consulted.
type CustodyAuthorizer interface {
	AuthorizeCustody(ctx context.Context, root RootCID, custodian peer.ID) error
}

// CustodyAuthorizerFunc adapts a function to CustodyAuthorizer.
type CustodyAuthorizerFunc func(context.Context, RootCID, peer.ID) error

func (f CustodyAuthorizerFunc) AuthorizeCustody(ctx context.Context, root RootCID, custodian peer.ID) error {
	if f == nil {
		return ErrInvalidConfig
	}
	return f(ctx, root, custodian)
}

// PeerIDAllowlist is an immutable allowlist policy. Construct a new policy
// when trust membership changes; callers should not mutate the source slice.
type PeerIDAllowlist struct {
	allowed map[peer.ID]struct{}
}

func NewPeerIDAllowlist(peers ...peer.ID) (*PeerIDAllowlist, error) {
	if len(peers) == 0 {
		return nil, ErrInvalidConfig
	}
	allowed := make(map[peer.ID]struct{}, len(peers))
	for _, id := range peers {
		if id == "" {
			return nil, ErrInvalidConfig
		}
		allowed[id] = struct{}{}
	}
	return &PeerIDAllowlist{allowed: allowed}, nil
}

func (a *PeerIDAllowlist) AuthorizeCustody(ctx context.Context, root RootCID, custodian peer.ID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a == nil || root == "" || custodian == "" {
		return ErrInvalidConfig
	}
	if _, ok := a.allowed[custodian]; !ok {
		return fmt.Errorf("%w: peer %s is not authorized for RootCID %s", ErrCustodyUnauthorized, custodian, root)
	}
	return nil
}

 
// RootScopedCustodyAllowlist authorizes custodians independently for each
// RootCID. Unlike PeerIDAllowlist, membership for one entity never grants
// custody authority over another entity. The policy is immutable after creation.
type RootScopedCustodyAllowlist struct {
	allowed map[RootCID]map[peer.ID]struct{}
}

// NewRootScopedCustodyAllowlist defensively copies the supplied per-entity
// membership. Every root must have at least one non-empty custodian identity.
func NewRootScopedCustodyAllowlist(members map[RootCID][]peer.ID) (*RootScopedCustodyAllowlist, error) {
	if len(members) == 0 {
		return nil, ErrInvalidConfig
	}
	allowed := make(map[RootCID]map[peer.ID]struct{}, len(members))
	for root, peers := range members {
		if root == "" || len(peers) == 0 {
			return nil, ErrInvalidConfig
		}
		rootPeers := make(map[peer.ID]struct{}, len(peers))
		for _, id := range peers {
			if id == "" {
				return nil, ErrInvalidConfig
			}
			rootPeers[id] = struct{}{}
		}
		allowed[root] = rootPeers
	}
	return &RootScopedCustodyAllowlist{allowed: allowed}, nil
}

// AuthorizeCustody requires an explicit membership entry for this RootCID.
func (a *RootScopedCustodyAllowlist) AuthorizeCustody(ctx context.Context, root RootCID, custodian peer.ID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a == nil || root == "" || custodian == "" {
		return ErrInvalidConfig
	}
	peers, exists := a.allowed[root]
	if !exists {
		return fmt.Errorf("%w: no custody policy for RootCID %s", ErrCustodyUnauthorized, root)
	}
	if _, ok := peers[custodian]; !ok {
		return fmt.Errorf("%w: peer %s is not authorized for RootCID %s", ErrCustodyUnauthorized, custodian, root)
	}
	return nil
}
