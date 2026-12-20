package main

import (
	"fmt"
	"strconv"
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

// renderWebSocketListenConfig exposes the libp2p WebSocket transport through
// Render's public HTTPS/WebSocket listener. TLS terminates at Render's edge;
// libp2p receives the upgraded HTTP connection on PORT.
func renderWebSocketListenConfig(portValue, hostname string) ([]string, string, error) {
	portValue = strings.TrimSpace(portValue)
	port, err := strconv.Atoi(portValue)
	if err != nil || port < 1 || port > 65535 {
		return nil, "", fmt.Errorf("Render PORT must be an integer from 1 to 65535")
	}
	hostname = strings.TrimSpace(hostname)
	if hostname == "" || strings.ContainsAny(hostname, "/:") {
		return nil, "", fmt.Errorf("RENDER_EXTERNAL_HOSTNAME is missing or invalid")
	}
	publicAddress, err := ma.NewMultiaddr(fmt.Sprintf("/dns4/%s/tcp/443/wss", hostname))
	if err != nil {
		return nil, "", fmt.Errorf("invalid Render public hostname %q: %w", hostname, err)
	}
	return []string{fmt.Sprintf("/ip4/0.0.0.0/tcp/%d/ws", port)}, publicAddress.String(), nil
}

// nodeListenAddresses returns matching TCP and QUIC listen sockets. Port 0
// preserves the laptop launcher's ephemeral-port behavior; VPS deployments
// can set a stable port and open it in their host/cloud firewalls.
func nodeListenAddresses(value string) ([]string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		value = "0"
	}
	port, err := strconv.Atoi(value)
	if err != nil || port < 0 || port > 65535 {
		return nil, fmt.Errorf("PER_PROVIDER_LISTEN_PORT must be an integer from 0 to 65535")
	}
	return []string{
		fmt.Sprintf("/ip4/0.0.0.0/tcp/%d", port),
		fmt.Sprintf("/ip4/0.0.0.0/udp/%d/quic-v1", port),
	}, nil
}
