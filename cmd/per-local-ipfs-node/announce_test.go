package main

import (
	"testing"

	ma "github.com/multiformats/go-multiaddr"
)

func TestParseProviderAnnounceAddresses(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    int
		wantErr bool
	}{
		{name: "empty uses discovery", value: "", want: 0},
		{name: "public IPv4 TCP", value: "/ip4/203.0.113.10/tcp/4001", want: 1},
		{name: "DNS TCP and QUIC", value: "/dns4/per.example.net/tcp/4001;/dns4/per.example.net/udp/4001/quic-v1", want: 2},
		{name: "Render secure WebSocket", value: "/dns4/per.example.net/tcp/443/wss", want: 1},
		{name: "whitespace", value: " /ip4/203.0.113.10/tcp/4001 ; /ip4/203.0.113.11/udp/4001/quic-v1 ", want: 2},
		{name: "malformed", value: "not-a-multiaddress", wantErr: true},
		{name: "missing transport", value: "/ip4/203.0.113.10", wantErr: true},
		{name: "peer ID is appended by libp2p", value: "/ip4/203.0.113.10/tcp/4001/p2p/12D3KooW9q1M4E49EtVYrh519cjaeTS7E2CudmfTDPcnaVyvC7iN", wantErr: true},
		{name: "duplicate", value: "/ip4/203.0.113.10/tcp/4001;/ip4/203.0.113.10/tcp/4001", wantErr: true},
		{name: "empty segment", value: "/ip4/203.0.113.10/tcp/4001;", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseProviderAnnounceAddresses(tt.value)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseProviderAnnounceAddresses(%q) error = %v, wantErr %v", tt.value, err, tt.wantErr)
			}
			if err == nil && len(got) != tt.want {
				t.Fatalf("parseProviderAnnounceAddresses(%q) returned %d addresses, want %d", tt.value, len(got), tt.want)
			}
		})
	}
}

func TestAppendProviderAnnounceAddressesPreservesAndDeduplicates(t *testing.T) {
	discovered := []ma.Multiaddr{
		ma.StringCast("/ip4/192.0.2.20/tcp/4001"),
	}
	announced := []ma.Multiaddr{
		ma.StringCast("/ip4/203.0.113.10/tcp/4001"),
		ma.StringCast("/ip4/192.0.2.20/tcp/4001"),
		ma.StringCast("/dns4/per.example.net/udp/4001/quic-v1"),
	}

	got := appendProviderAnnounceAddresses(discovered, announced)
	if len(got) != 3 {
		t.Fatalf("got %d addresses, want 3: %v", len(got), got)
	}
	if got[0].String() != discovered[0].String() {
		t.Fatalf("discovered address was not preserved: %v", got)
	}
	if got[1].String() != announced[0].String() || got[2].String() != announced[2].String() {
		t.Fatalf("announced addresses were not appended in order: %v", got)
	}
	if len(discovered) != 1 {
		t.Fatalf("input discovered slice was mutated: %v", discovered)
	}
}

func TestProviderAnnounceAddressOption(t *testing.T) {
	if option, err := providerAnnounceAddressOption(""); err != nil || option != nil {
		t.Fatalf("empty override = (%v, %v), want (nil, nil)", option, err)
	}
	if option, err := providerAnnounceAddressOption("/ip4/203.0.113.10/tcp/4001"); err != nil || option == nil {
		t.Fatalf("valid override = (%v, %v), want non-nil option", option, err)
	}
	if _, err := providerAnnounceAddressOption("invalid"); err == nil {
		t.Fatal("invalid override must fail before host startup")
	}
}
