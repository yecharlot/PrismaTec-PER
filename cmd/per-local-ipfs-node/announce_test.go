package main

import (
	"testing"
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
		{name: "whitespace", value: " /ip4/203.0.113.10/tcp/4001 ; /ip4/203.0.113.11/udp/4001/quic-v1 ", want: 2},
		{name: "malformed", value: "not-a-multiaddress", wantErr: true},
		{name: "missing transport", value: "/ip4/203.0.113.10", wantErr: true},
		{name: "peer ID is appended by libp2p", value: "/ip4/203.0.113.10/tcp/4001/p2p/12D3KooWJ5fM6j8n8z3w3p3Y8V5d8v8x3g6J8c7w8n9m1p2q3r4s", wantErr: true},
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
