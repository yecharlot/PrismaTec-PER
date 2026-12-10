package per

import (
	"fmt"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

// PublicNetworkHostConfig opts a caller-owned PER libp2p host into the
// network-assistance mechanisms needed by nodes outside directly reachable
// networks. These options do not replace the caller's identity, listen
// addresses, transports, resource manager, or host lifecycle.
type PublicNetworkHostConfig struct {
	EnableAutoNATv2       bool
	EnableHolePunching    bool
	EnableNATPortMapping  bool
	// RelayPeers are operator-controlled or independently trusted Circuit Relay
	// v2 peers. When supplied, PER enables AutoRelay to reserve relay addresses.
	// No relay service or commercial provider is bundled or made mandatory.
	RelayPeers []peer.AddrInfo
}

// BuildPublicNetworkHostOptions returns additive go-libp2p options. The caller
// passes them to libp2p.New together with its persisted Identity, listen
// addresses, and any node-specific options. Static relays are optional; without
// them, AutoRelay cannot advertise a relay route for a NAT-restricted node.
func BuildPublicNetworkHostOptions(cfg PublicNetworkHostConfig) ([]libp2p.Option, error) {
	if len(cfg.RelayPeers) > 4 {
		return nil, fmt.Errorf("%w: at most four static relay candidates are allowed", ErrInvalidConfig)
	}
	seen := make(map[peer.ID]struct{}, len(cfg.RelayPeers))
	for _, relay := range cfg.RelayPeers {
		if relay.ID == "" || len(relay.Addrs) == 0 {
			return nil, fmt.Errorf("%w: every relay candidate needs a PeerID and at least one address", ErrInvalidConfig)
		}
		if _, exists := seen[relay.ID]; exists {
			return nil, fmt.Errorf("%w: duplicate relay candidate %s", ErrInvalidConfig, relay.ID)
		}
		seen[relay.ID] = struct{}{}
	}

	var options []libp2p.Option
	if cfg.EnableNATPortMapping {
		options = append(options, libp2p.NATPortMap())
	}
	if cfg.EnableAutoNATv2 {
		options = append(options, libp2p.EnableAutoNATv2())
	}
	if cfg.EnableHolePunching || len(cfg.RelayPeers) > 0 {
		options = append(options, libp2p.EnableRelay())
	}
	if cfg.EnableHolePunching {
		options = append(options, libp2p.EnableHolePunching())
	}
	if len(cfg.RelayPeers) > 0 {
		options = append(options, libp2p.EnableAutoRelayWithStaticRelays(append([]peer.AddrInfo(nil), cfg.RelayPeers...)))
	}
	return options, nil
}
