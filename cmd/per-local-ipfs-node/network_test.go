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
