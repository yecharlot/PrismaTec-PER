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
