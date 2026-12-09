package per

import (
	"context"
	"errors"
	"fmt"

	datastore "github.com/ipfs/go-datastore"
)

// PublicBitswapFetcher is the narrow runtime port implemented by the Boxo
// Bitswap adapter. It deliberately exposes no private-content operation.
type PublicBitswapFetcher interface {
	GetBlock(context.Context, string) ([]byte, error)
}

// PublicPeerBlockFetcher is PER's public peer-exchange fallback port.
type PublicPeerBlockFetcher interface {
	FetchBlock(context.Context, string) ([]byte, error)
}

// AdaptivePublicBlockFetcher chooses the available public data plane without
// changing PER's authority or persistence rules. Local durable content always
// wins; Bitswap is attempted only with a fresh capability snapshot and a ready
// engine; the existing PER peer protocol remains the fallback.
type AdaptivePublicBlockFetcher struct {
	store        *IPFSStore
	bitswap      PublicBitswapFetcher
	peerExchange PublicPeerBlockFetcher
	capabilities func(context.Context, string) (CommunicationCapabilities, error)
}

func NewAdaptivePublicBlockFetcher(
	store *IPFSStore,
	bitswap PublicBitswapFetcher,
	peerExchange PublicPeerBlockFetcher,
	capabilities func(context.Context, string) (CommunicationCapabilities, error),
) (*AdaptivePublicBlockFetcher, error) {
	if store == nil || peerExchange == nil || capabilities == nil {
		return nil, ErrInvalidConfig
	}
	return &AdaptivePublicBlockFetcher{
		store: store, bitswap: bitswap, peerExchange: peerExchange,
		capabilities: capabilities,
	}, nil
}

// GetPublicBlock retrieves a public block. Every network result is CID-checked
// before persistence. A privacy marker is terminal: it can never fall through
// to public Bitswap or public PER exchange.
func (f *AdaptivePublicBlockFetcher) GetPublicBlock(ctx context.Context, contentCID string) ([]byte, CommunicationTransport, error) {
	if f == nil || f.store == nil || f.peerExchange == nil || f.capabilities == nil || ctx == nil {
		return nil, TransportUnavailable, ErrInvalidConfig
	}
	if content, err := f.store.GetPublicBlock(ctx, contentCID); err == nil {
		return content, TransportLocal, nil
	} else if errors.Is(err, ErrPrivateBlockRequired) {
		return nil, TransportUnavailable, err
	} else if !errors.Is(err, datastore.ErrNotFound) {
		return nil, TransportUnavailable, err
	}

	capabilities, err := f.capabilities(ctx, contentCID)
	if err == nil && capabilities.ContentCID == contentCID {
		if validationErr := ValidateCommunicationCapabilities(capabilities); validationErr == nil {
			if SelectCommunicationTransport(capabilities, false, false) == TransportBitswap && f.bitswap != nil {
				content, fetchErr := f.bitswap.GetBlock(ctx, contentCID)
				if fetchErr == nil {
					if actualCID, cidErr := ContentCID(content); cidErr != nil || actualCID != contentCID {
						return nil, TransportBitswap, fmt.Errorf("%w: Bitswap returned content with an invalid CID", ErrCorruptRecord)
					}
					storedCID, putErr := f.store.PutBlock(ctx, content)
					if putErr != nil {
						return nil, TransportBitswap, putErr
					}
					if storedCID != contentCID {
						return nil, TransportBitswap, fmt.Errorf("%w: persisted Bitswap CID mismatch", ErrCorruptRecord)
					}
					return content, TransportBitswap, nil
				}
			}
		}
	}

	content, peerErr := f.peerExchange.FetchBlock(ctx, contentCID)
	if peerErr != nil {
		return nil, TransportUnavailable, peerErr
	}
	if actualCID, cidErr := ContentCID(content); cidErr != nil || actualCID != contentCID {
		return nil, TransportPERPeer, fmt.Errorf("%w: PER peer returned content with an invalid CID", ErrCorruptRecord)
	}
	return content, TransportPERPeer, nil
}
