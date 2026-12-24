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

func TestRenderWebSocketListenConfig(t *testing.T) {
	tests := []struct {
		name     string
		port     string
		hostname string
		want     []string
		announce string
		wantErr  bool
	}{
		{
			name:     "Render public WSS",
			port:     "10000",
			hostname: "per-render-node.onrender.com",
			want:     []string{"/ip4/0.0.0.0/tcp/10000/ws"},
			announce: "/dns4/per-render-node.onrender.com/tcp/443/wss",
		},
		{name: "missing hostname", port: "10000", wantErr: true},
		{name: "invalid hostname", port: "10000", hostname: "bad/host", wantErr: true},
		{name: "invalid port", port: "0", hostname: "per-render-node.onrender.com", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			listen, announce, err := renderWebSocketListenConfig(tt.port, tt.hostname)
			if (err != nil) != tt.wantErr {
				t.Fatalf("renderWebSocketListenConfig(%q, %q) error = %v, wantErr %v", tt.port, tt.hostname, err, tt.wantErr)
			}
			if err == nil {
				if len(listen) != len(tt.want) || listen[0] != tt.want[0] {
					t.Fatalf("listen = %v, want %v", listen, tt.want)
				}
				if announce != tt.announce {
					t.Fatalf("announce = %q, want %q", announce, tt.announce)
				}
			}
		})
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
