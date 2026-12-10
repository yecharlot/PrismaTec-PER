package per

import (
	"context"
	"errors"

	datastore "github.com/ipfs/go-datastore"
	cid "github.com/ipfs/go-cid"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/routing"
)

// PublicIPFSProviderRouting adapts an independently configured public IPFS
// ContentRouting implementation to PER's public-block policy. The wrapped
// router must use the public IPFS DHT namespace; a PER ANS router or a private
// overlay is not a substitute. PER owns this adapter and the IPFSStore, while
// the wrapped routing implementation remains caller-owned.
//
// The adapter deliberately exposes only raw CIDv1 public blocks. Provider
// records are discovery hints, never authority or proof that a peer has data.
type PublicIPFSProviderRouting struct {
	router       routing.ContentRouting
	store        *IPFSStore
	self         peer.ID
	maxProviders int
}

// NewPublicIPFSProviderRouting creates a policy boundary around a standard
// IPFS ContentRouting implementation. It does not create or own a DHT.
func NewPublicIPFSProviderRouting(
	router routing.ContentRouting,
	store *IPFSStore,
	self peer.ID,
	maxProviders int,
) (*PublicIPFSProviderRouting, error) {
	if router == nil || store == nil || self == "" {
		return nil, ErrInvalidConfig
	}
	if maxProviders <= 0 {
		maxProviders = defaultCommunicationMaxProviders
	}
	if maxProviders > defaultCommunicationMaxProviders {
		maxProviders = defaultCommunicationMaxProviders
	}
	return &PublicIPFSProviderRouting{
		router: router, store: store, self: self, maxProviders: maxProviders,
	}, nil
}

// Provide publishes only a block that is already present in PER's public
// namespace. A private marker is terminal and can never reach the DHT.
func (r *PublicIPFSProviderRouting) Provide(ctx context.Context, key cid.Cid, announce bool) error {
	if r == nil || r.router == nil || r.store == nil || ctx == nil || !key.Defined() {
		return ErrInvalidConfig
	}
	if !isSupportedPublicIPFSCID(key) {
		return ErrInvalidConfig
	}
	if _, err := r.store.GetPublicBlock(ctx, key.String()); err != nil {
		return err
	}
	return r.router.Provide(ctx, key, announce)
}

// FindProvidersAsync bounds and filters untrusted provider records. It does
// not dial peers: CommunicationIntelligence performs authenticated connection
// and Bitswap protocol negotiation before a provider is considered usable.
func (r *PublicIPFSProviderRouting) FindProvidersAsync(ctx context.Context, key cid.Cid, count int) <-chan peer.AddrInfo {
	if r == nil || r.router == nil || r.store == nil || ctx == nil || !key.Defined() || !isSupportedPublicIPFSCID(key) {
		out := make(chan peer.AddrInfo)
		close(out)
		return out
	}
	// Do not even disclose a locally known private CID to public routing.
	// A missing local block is expected during remote retrieval; other store
	// errors fail closed.
	if _, err := r.store.GetPublicBlock(ctx, key.String()); err != nil && !errors.Is(err, datastore.ErrNotFound) {
		out := make(chan peer.AddrInfo)
		close(out)
		return out
	}
	limit := r.maxProviders
	if count > 0 && count < limit {
		limit = count
	}
	out := make(chan peer.AddrInfo, limit)
	lookupCtx, cancel := context.WithCancel(ctx)
	upstream := r.router.FindProvidersAsync(lookupCtx, key, limit*2)
	if upstream == nil {
		cancel()
		close(out)
		return out
	}
	go func() {
		defer close(out)
		defer cancel()
		seen := make(map[peer.ID]struct{}, limit)
		for {
			select {
			case <-lookupCtx.Done():
				return
			case info, ok := <-upstream:
				if !ok {
					return
				}
				if info.ID == "" || info.ID == r.self {
					continue
				}
				if _, exists := seen[info.ID]; exists {
					continue
				}
				seen[info.ID] = struct{}{}
				select {
				case <-lookupCtx.Done():
					return
				case out <- info:
				}
				if len(seen) >= limit {
					return
				}
			}
		}
	}()
	return out
}

func isSupportedPublicIPFSCID(key cid.Cid) bool {
	return key.Defined() && key.Version() == 1 && key.Prefix().Codec == cid.Raw
}

// Compile-time contract: this adapter can be supplied directly to
// CommunicationIntelligence, without coupling PER to a specific DHT package.
var _ routing.ContentRouting = (*PublicIPFSProviderRouting)(nil)
