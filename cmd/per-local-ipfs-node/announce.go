package main

import (
	"fmt"
	"strings"

	libp2p "github.com/libp2p/go-libp2p"
	ma "github.com/multiformats/go-multiaddr"
)

// providerAnnounceAddressOption adds operator-supplied public addresses to
// libp2p's discovered addresses. Values are semicolon-separated multiaddresses
// without a trailing /p2p/<peer-id>; libp2p appends the node's current PeerID.
func providerAnnounceAddressOption(value string) (libp2p.Option, error) {
	addresses, err := parseProviderAnnounceAddresses(value)
	if err != nil {
		return nil, err
	}
	if len(addresses) == 0 {
		return nil, nil
	}

	return libp2p.AddrsFactory(func(discovered []ma.Multiaddr) []ma.Multiaddr {
		return appendProviderAnnounceAddresses(discovered, addresses)
	}), nil
}

// appendProviderAnnounceAddresses preserves discovered routes and appends
// configured routes once, without mutating the caller's slice.
func appendProviderAnnounceAddresses(discovered, announced []ma.Multiaddr) []ma.Multiaddr {
	result := append([]ma.Multiaddr(nil), discovered...)
	seen := make(map[string]struct{}, len(result)+len(announced))
	for _, address := range result {
		seen[address.String()] = struct{}{}
	}
	for _, address := range announced {
		if _, exists := seen[address.String()]; exists {
			continue
		}
		seen[address.String()] = struct{}{}
		result = append(result, address)
	}
	return result
}

func parseProviderAnnounceAddresses(value string) ([]ma.Multiaddr, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}

	parts := strings.Split(value, ";")
	addresses := make([]ma.Multiaddr, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("PER_PROVIDER_ANNOUNCE_ADDRS contains an empty address")
		}
		address, err := ma.NewMultiaddr(part)
		if err != nil {
			return nil, fmt.Errorf("invalid PER_PROVIDER_ANNOUNCE_ADDRS multiaddress %q: %w", part, err)
		}
		if _, err := address.ValueForProtocol(ma.P_P2P); err == nil {
			return nil, fmt.Errorf("PER_PROVIDER_ANNOUNCE_ADDRS must omit /p2p/<peer-id>; PER appends the current PeerID")
		}
		_, tcpErr := address.ValueForProtocol(ma.P_TCP)
		_, quicErr := address.ValueForProtocol(ma.P_QUIC_V1)
		hasTCP := tcpErr == nil
		hasQUIC := quicErr == nil
		if !hasTCP && !hasQUIC {
			return nil, fmt.Errorf("PER_PROVIDER_ANNOUNCE_ADDRS address %q must include /tcp/<port> or /udp/<port>/quic-v1", part)
		}
		if _, exists := seen[address.String()]; exists {
			return nil, fmt.Errorf("duplicate PER_PROVIDER_ANNOUNCE_ADDRS address %q", part)
		}
		seen[address.String()] = struct{}{}
		addresses = append(addresses, address)
	}
	return addresses, nil
}
