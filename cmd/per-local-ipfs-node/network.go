package main

import (
	"fmt"
	"strings"

	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

// parseRelayPeers accepts operator-trusted Circuit Relay v2 addresses separated
// by semicolons. It never discovers or trusts arbitrary public relays.
func parseRelayPeers(value string) ([]peer.AddrInfo, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	parts := strings.Split(value, ";")
	if len(parts) > 4 {
		return nil, fmt.Errorf("PER_PROVIDER_RELAY_PEERS accepts at most four trusted relay addresses")
	}
	peers := make([]peer.AddrInfo, 0, len(parts))
	seen := make(map[peer.ID]struct{}, len(parts))
	for _, part := range parts {
		address, err := ma.NewMultiaddr(strings.TrimSpace(part))
		if err != nil {
			return nil, fmt.Errorf("invalid relay multiaddress %q: %w", part, err)
		}
		info, err := peer.AddrInfoFromP2pAddr(address)
		if err != nil {
			return nil, fmt.Errorf("relay address must end in /p2p/<peer-id>: %w", err)
		}
		if _, ok := seen[info.ID]; ok {
			return nil, fmt.Errorf("duplicate relay PeerID %s", info.ID)
		}
		seen[info.ID] = struct{}{}
		peers = append(peers, *info)
	}
	return peers, nil
}
