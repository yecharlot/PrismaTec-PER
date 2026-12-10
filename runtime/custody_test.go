package per

import (
	"context"
	"errors"
	"testing"

	"github.com/libp2p/go-libp2p/core/peer"
)

func TestPeerIDAllowlistAuthorizesOnlyConfiguredCustodians(t *testing.T) {
	allowed := peer.ID("12D3KooWAllowed")
	denied := peer.ID("12D3KooWDenied")
	policy, err := NewPeerIDAllowlist(allowed)
	if err != nil {
		t.Fatal(err)
	}
	if err := policy.AuthorizeCustody(context.Background(), RootCID("root-a"), allowed); err != nil {
		t.Fatalf("configured custodian rejected: %v", err)
	}
	if err := policy.AuthorizeCustody(context.Background(), RootCID("root-a"), denied); !errors.Is(err, ErrCustodyUnauthorized) {
		t.Fatalf("unauthorized peer error=%v, want ErrCustodyUnauthorized", err)
	}
}

func TestPeerIDAllowlistRejectsInvalidAndCanceledRequests(t *testing.T) {
	if _, err := NewPeerIDAllowlist(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("empty allowlist error=%v, want ErrInvalidConfig", err)
	}
	if _, err := NewPeerIDAllowlist(""); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("empty peer ID error=%v, want ErrInvalidConfig", err)
	}
	policy, err := NewPeerIDAllowlist(peer.ID("12D3KooWAllowed"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := policy.AuthorizeCustody(ctx, RootCID("root-a"), peer.ID("12D3KooWAllowed")); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context error=%v, want context.Canceled", err)
	}
}

 
func TestRootScopedCustodyAllowlistDoesNotCrossAuthorizeEntities(t *testing.T) {
	peerA := peer.ID("12D3KooWPeerA")
	peerB := peer.ID("12D3KooWPeerB")
	members := map[RootCID][]peer.ID{
		RootCID("root-a"): {peerA},
		RootCID("root-b"): {peerB},
	}
	policy, err := NewRootScopedCustodyAllowlist(members)
	if err != nil {
		t.Fatal(err)
	}
	// Mutating caller-owned configuration after construction must not change policy.
	members[RootCID("root-a")][0] = peerB
	members[RootCID("root-c")] = []peer.ID{peerA}

	if err := policy.AuthorizeCustody(context.Background(), RootCID("root-a"), peerA); err != nil {
		t.Fatalf("root-a custodian rejected: %v", err)
	}
	if err := policy.AuthorizeCustody(context.Background(), RootCID("root-b"), peerB); err != nil {
		t.Fatalf("root-b custodian rejected: %v", err)
	}
	for _, request := range []struct {
		root RootCID
		peer peer.ID
	}{
		{RootCID("root-a"), peerB},
		{RootCID("root-b"), peerA},
		{RootCID("root-c"), peerA},
	} {
		if err := policy.AuthorizeCustody(context.Background(), request.root, request.peer); !errors.Is(err, ErrCustodyUnauthorized) {
			t.Errorf("cross-scope request (%s, %s) error=%v, want ErrCustodyUnauthorized", request.root, request.peer, err)
		}
	}
}

func TestRootScopedCustodyAllowlistRejectsInvalidPoliciesAndRequests(t *testing.T) {
	for _, members := range []map[RootCID][]peer.ID{
		nil,
		{},
		{RootCID(""): {peer.ID("12D3KooWPeerA")}},
		{RootCID("root-a"): nil},
		{RootCID("root-a"): {peer.ID("")}},
	} {
		if _, err := NewRootScopedCustodyAllowlist(members); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("invalid policy %v error=%v, want ErrInvalidConfig", members, err)
		}
	}
	policy, err := NewRootScopedCustodyAllowlist(map[RootCID][]peer.ID{
		RootCID("root-a"): {peer.ID("12D3KooWPeerA")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := policy.AuthorizeCustody(context.Background(), RootCID(""), peer.ID("12D3KooWPeerA")); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("empty root error=%v, want ErrInvalidConfig", err)
	}
	if err := policy.AuthorizeCustody(context.Background(), RootCID("root-a"), peer.ID("")); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("empty peer error=%v, want ErrInvalidConfig", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := policy.AuthorizeCustody(ctx, RootCID("root-a"), peer.ID("12D3KooWPeerA")); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context error=%v, want context.Canceled", err)
	}
}
