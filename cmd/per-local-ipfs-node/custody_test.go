package main

import (
	"context"
	"crypto/rand"
	"strings"
	"testing"

	libcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func testCustodyPeer(t *testing.T) peer.ID {
	t.Helper()
	key, _, err := libcrypto.GenerateEd25519Key(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id, err := peer.IDFromPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestCustodyAuthorizerFromEnvFailsClosedWhenUnset(t *testing.T) {
	authorizer, err := custodyAuthorizerFromEnv("")
	if err != nil {
		t.Fatal(err)
	}
	id := testCustodyPeer(t)
	if err := authorizer.AuthorizeCustody(context.Background(), per.RootCID("root-a"), id); err == nil {
		t.Fatal("unset custody policy unexpectedly authorized a provider")
	}
}

func TestCustodyAuthorizerFromEnvIsRootScoped(t *testing.T) {
	id := testCustodyPeer(t)
	authorizer, err := custodyAuthorizerFromEnv("root-a=" + id.String())
	if err != nil {
		t.Fatal(err)
	}
	if err := authorizer.AuthorizeCustody(context.Background(), per.RootCID("root-a"), id); err != nil {
		t.Fatalf("configured provider was rejected: %v", err)
	}
	if err := authorizer.AuthorizeCustody(context.Background(), per.RootCID("root-b"), id); err == nil {
		t.Fatal("provider authorized for another RootCID")
	}
}

func TestCustodyAuthorizerFromEnvRejectsMalformedEntries(t *testing.T) {
	for _, raw := range []string{"root-a", "root-a=", "=12D3KooWTest", "root-a=not-a-peer-id", "root-a=12D3KooWTest;root-a=12D3KooWTest"} {
		if _, err := custodyAuthorizerFromEnv(raw); err == nil {
			t.Errorf("malformed allowlist %q unexpectedly accepted", raw)
		}
	}
}

func TestCustodyAuthorizerFromEnvRejectsEmptyPeerItems(t *testing.T) {
	id := testCustodyPeer(t)
	if _, err := custodyAuthorizerFromEnv("root-a=" + id.String() + ","); err == nil || !strings.Contains(err.Error(), "invalid custody PeerID") {
		t.Fatalf("empty PeerID item error=%v", err)
	}
}
