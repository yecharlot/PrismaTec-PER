package main

import "testing"

func TestParseRelayPeers(t *testing.T) {
	if peers, err := parseRelayPeers(""); err != nil || len(peers) != 0 {
		t.Fatalf("empty relay list = %v, %v; want no relays and no error", peers, err)
	}
	if _, err := parseRelayPeers("/ip4/127.0.0.1/tcp/4001"); err == nil {
		t.Fatal("relay without PeerID must be rejected")
	}
	if _, err := parseRelayPeers("not-a-multiaddress"); err == nil {
		t.Fatal("malformed relay address must be rejected")
	}
}

func TestNodeListenAddresses(t *testing.T) {
	tests := []struct {
		name    string
		port    string
		want    []string
		wantErr bool
	}{
		{name: "default ephemeral", port: "", want: []string{"/ip4/0.0.0.0/tcp/0", "/ip4/0.0.0.0/udp/0/quic-v1"}},
		{name: "stable VPS port", port: "4001", want: []string{"/ip4/0.0.0.0/tcp/4001", "/ip4/0.0.0.0/udp/4001/quic-v1"}},
		{name: "zero", port: "0", want: []string{"/ip4/0.0.0.0/tcp/0", "/ip4/0.0.0.0/udp/0/quic-v1"}},
		{name: "negative", port: "-1", wantErr: true},
		{name: "too high", port: "65536", wantErr: true},
		{name: "not a port", port: "abc", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := nodeListenAddresses(tt.port)
			if (err != nil) != tt.wantErr {
				t.Fatalf("nodeListenAddresses(%q) error = %v, wantErr %v", tt.port, err, tt.wantErr)
			}
			if err == nil && (len(got) != len(tt.want) || got[0] != tt.want[0] || got[1] != tt.want[1]) {
				t.Fatalf("nodeListenAddresses(%q) = %v, want %v", tt.port, got, tt.want)
			}
		})
	}
}
