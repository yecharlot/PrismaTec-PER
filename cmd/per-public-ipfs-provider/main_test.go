package main

import (
	"testing"

	"github.com/libp2p/go-libp2p/core/peer"
)

func TestIdentityFromSeedIsStableAndDistinct(t *testing.T) {
	first, err := identityFromSeed("render-generated-secret-one")
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := identityFromSeed("render-generated-secret-one")
	if err != nil {
		t.Fatal(err)
	}
	other, err := identityFromSeed("render-generated-secret-two")
	if err != nil {
		t.Fatal(err)
	}
	firstID, err := peer.IDFromPrivateKey(first)
	if err != nil {
		t.Fatal(err)
	}
	repeatedID, err := peer.IDFromPrivateKey(repeated)
	if err != nil {
		t.Fatal(err)
	}
	otherID, err := peer.IDFromPrivateKey(other)
	if err != nil {
		t.Fatal(err)
	}
	if firstID != repeatedID {
		t.Fatalf("same secret produced different identities: %s != %s", firstID, repeatedID)
	}
	if firstID == otherID {
		t.Fatalf("different secrets produced the same identity: %s", firstID)
	}
}
