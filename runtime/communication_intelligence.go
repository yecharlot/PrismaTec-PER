package per

import (
	"context"
	"fmt"
	"time"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
	"github.com/libp2p/go-libp2p/core/routing"
)

const (
	defaultCommunicationProbeTimeout  = 5 * time.Second
	defaultCommunicationMaxProviders  = 8
	defaultCommunicationCapabilityTTL = 30 * time.Second
)

// The native codec currently implements only the Bitswap 1.2.0 wire format.
var bitswapProtocolIDs = []protocol.ID{
	"/ipfs/bitswap/1.2.0",
}

// CommunicationTransport is a per-operation choice. It never grants entity
// authority; it only selects a data path for already-authorized public content.
type CommunicationTransport string

const (
	TransportLocal       CommunicationTransport = "local"
	TransportBitswap     CommunicationTransport = "bitswap"
	TransportPERPeer     CommunicationTransport = "per-peer"
	TransportPERPrivate  CommunicationTransport = "per-private-peer"
	TransportUnavailable CommunicationTransport = "unavailable"
)

// CommunicationCapabilities is an expiring observation for one public CID.
// Discovery, reachability and protocol compatibility are deliberately separate.
type CommunicationCapabilities struct {
	ContentCID             string
	ObservedAt             time.Time
	ExpiresAt              time.Time
	IPFSProviderRecords    int
	ProviderRecordPeers    []peer.ID
	ReachableProviders     int
	ReachableProviderPeers []peer.ID
	BitswapProviders       []peer.ID
	PERProviders           []peer.ID
	PrivatePERProviders    []peer.ID
	GlobalDiscovery        bool
	GlobalExchange         bool
	BitswapEngineReady     bool
	PublicBitswapAvailable bool
}

// CommunicationIntelligence inspects real provider discovery and negotiated
// peer capabilities. The supplied host and routing service remain caller-owned.
type CommunicationIntelligence struct {
	host     host.Host
	routing  routing.ContentRouting
	probeTTL time.Duration
	maxPeers int
}

func NewCommunicationIntelligence(h host.Host, contentRouting routing.ContentRouting) (*CommunicationIntelligence, error) {
	if h == nil || contentRouting == nil {
		return nil, ErrInvalidConfig
	}
	return &CommunicationIntelligence{
		host: h, routing: contentRouting,
		probeTTL: defaultCommunicationCapabilityTTL,
		maxPeers: defaultCommunicationMaxProviders,
	}, nil
}

// ProbePublicCID requires an actual public CID provider lookup and a successful
// authenticated libp2p connection. Internet access, bootstrap connectivity, or
// PER ANS discovery alone can never make this probe report IPFS global exchange.
func (i *CommunicationIntelligence) ProbePublicCID(ctx context.Context, contentCID string) (CommunicationCapabilities, error) {
	if i == nil || i.host == nil || i.routing == nil || ctx == nil {
		return CommunicationCapabilities{}, ErrInvalidConfig
	}
	decoded, err := decodeRawCID(contentCID)
	if err != nil {
		return CommunicationCapabilities{}, err
	}
	probeCtx, cancel := context.WithTimeout(ctx, defaultCommunicationProbeTimeout)
	defer cancel()

	result := CommunicationCapabilities{
		ContentCID: contentCID,
		ObservedAt: time.Now().UTC(),
		ExpiresAt:  time.Now().UTC().Add(i.probeTTL),
	}
	providers := i.routing.FindProvidersAsync(probeCtx, decoded, i.maxPeers)
	seen := make(map[peer.ID]struct{})
	for {
		select {
		case <-probeCtx.Done():
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			// A bounded lookup timeout is an observation of degraded discovery,
			// not a fatal error for the PER node.
			result.GlobalDiscovery = result.IPFSProviderRecords > 0
			result.GlobalExchange = result.ReachableProviders > 0
			result.PublicBitswapAvailable = result.BitswapEngineReady && len(result.BitswapProviders) > 0
			return result, nil
		case provider, ok := <-providers:
			if !ok {
				result.GlobalDiscovery = result.IPFSProviderRecords > 0
				result.GlobalExchange = result.ReachableProviders > 0
				result.PublicBitswapAvailable = result.BitswapEngineReady && len(result.BitswapProviders) > 0
				return result, nil
			}
			if provider.ID == "" || provider.ID == i.host.ID() {
				continue
			}
			if _, exists := seen[provider.ID]; exists {
				continue
			}
			seen[provider.ID] = struct{}{}
			result.IPFSProviderRecords++
			result.ProviderRecordPeers = append(result.ProviderRecordPeers, provider.ID)
			connectCtx, connectCancel := context.WithTimeout(probeCtx, defaultCommunicationProbeTimeout)
			connectErr := i.host.Connect(connectCtx, provider)
			connectCancel()
			if connectErr != nil {
				continue
			}
			result.ReachableProviders++
			result.ReachableProviderPeers = append(result.ReachableProviderPeers, provider.ID)
			if probePeerProtocol(probeCtx, i.host, provider.ID, bitswapProtocolIDs...) {
				result.BitswapProviders = append(result.BitswapProviders, provider.ID)
			}
			if probePeerProtocol(probeCtx, i.host, provider.ID, blockExchangeProtocol) {
				result.PERProviders = append(result.PERProviders, provider.ID)
			}
			if probePeerProtocol(probeCtx, i.host, provider.ID, privateBlockExchangeProtocol) {
				result.PrivatePERProviders = append(result.PrivatePERProviders, provider.ID)
			}
		}
	}
}

// probePeerProtocol performs an actual libp2p multistream negotiation. Peerstore
// protocol advertisements are hints and are not sufficient evidence of support.
func probePeerProtocol(ctx context.Context, h host.Host, id peer.ID, wanted ...protocol.ID) bool {
	if ctx == nil || h == nil || id == "" || len(wanted) == 0 {
		return false
	}
	probeCtx, cancel := context.WithTimeout(ctx, defaultCommunicationProbeTimeout)
	defer cancel()
	stream, err := h.NewStream(probeCtx, id, wanted...)
	if err != nil {
		return false
	}
	selected := stream.Protocol()
	_ = stream.Reset()
	for _, candidate := range wanted {
		if selected == candidate {
			return true
		}
	}
	return false
}

// SelectCommunicationTransport is intentionally pure so policy can be tested
// independently. Private content never selects a public IPFS transport.
func SelectCommunicationTransport(capabilities CommunicationCapabilities, private bool, localAvailable bool) CommunicationTransport {
	if localAvailable {
		return TransportLocal
	}
	if time.Now().After(capabilities.ExpiresAt) {
		return TransportUnavailable
	}
	if private {
		if len(capabilities.PrivatePERProviders) > 0 {
			return TransportPERPrivate
		}
		return TransportUnavailable
	}
	if capabilities.BitswapEngineReady && capabilities.PublicBitswapAvailable && len(capabilities.BitswapProviders) > 0 {
		return TransportBitswap
	}
	if len(capabilities.PERProviders) > 0 {
		return TransportPERPeer
	}
	return TransportUnavailable
}

// ValidateCommunicationCapabilities rejects malformed or expired observations
// before callers expose them through status endpoints or policy decisions.
func ValidateCommunicationCapabilities(capabilities CommunicationCapabilities) error {
	if capabilities.ContentCID == "" || capabilities.ObservedAt.IsZero() ||
		capabilities.ExpiresAt.IsZero() || capabilities.ExpiresAt.Before(capabilities.ObservedAt) {
		return fmt.Errorf("%w: invalid communication capability snapshot", ErrInvalidConfig)
	}
	if _, err := decodeRawCID(capabilities.ContentCID); err != nil {
		return err
	}
	if capabilities.PublicBitswapAvailable && (!capabilities.BitswapEngineReady || len(capabilities.BitswapProviders) == 0) {
		return fmt.Errorf("%w: Bitswap marked available without a compatible provider", ErrInvalidConfig)
	}
	return nil
}
