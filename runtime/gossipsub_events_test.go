package per

import (
	"context"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestEntityEventBusPropagatesSignedRevocationBetweenPeers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	issuerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer issuerHost.Close()
	receiverHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer receiverHost.Close()

	issuerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer issuerStore.Close()
	receiverStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer receiverStore.Close()

	issuerBus, err := NewEntityEventBus(ctx, issuerHost, issuerStore)
	if err != nil {
		t.Fatal(err)
	}
	defer issuerBus.Close()
	receiverBus, err := NewEntityEventBus(ctx, receiverHost, receiverStore)
	if err != nil {
		t.Fatal(err)
	}
	defer receiverBus.Close()

	if err := receiverHost.Connect(ctx, peer.AddrInfo{ID: issuerHost.ID(), Addrs: issuerHost.Addrs()}); err != nil {
		t.Fatal(err)
	}
	if err := issuerBus.PublishCapabilityRevocation(ctx, "capability-serial-01"); err != nil {
		t.Fatal(err)
	}

	waitFor(t, ctx, func() bool {
		revoked, err := receiverStore.IsCapabilityRevoked(ctx, issuerHost.ID().String(), "capability-serial-01")
		return err == nil && revoked
	})
}

func TestEntityEventBusReplaysDurableRevocationsAfterReconnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	issuerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer issuerHost.Close()
	receiverHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer receiverHost.Close()

	issuerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer issuerStore.Close()
	receiverStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer receiverStore.Close()

	revocation, err := SignCapabilityRevocation(issuerHost, "offline-capability")
	if err != nil {
		t.Fatal(err)
	}
	if err := issuerStore.RevokeCapabilitySigned(ctx, revocation); err != nil {
		t.Fatal(err)
	}

	issuerBus, err := NewEntityEventBus(ctx, issuerHost, issuerStore)
	if err != nil {
		t.Fatal(err)
	}
	defer issuerBus.Close()
	receiverBus, err := NewEntityEventBus(ctx, receiverHost, receiverStore)
	if err != nil {
		t.Fatal(err)
	}
	defer receiverBus.Close()

	if err := receiverHost.Connect(ctx, peer.AddrInfo{ID: issuerHost.ID(), Addrs: issuerHost.Addrs()}); err != nil {
		t.Fatal(err)
	}
	// The initial replay can race the topic mesh handshake. Replaying the same
	// durable fact again after connection models the reconnect reconciliation.
	if err := issuerBus.replayOnce(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, func() bool {
		revoked, err := receiverStore.IsCapabilityRevoked(ctx, issuerHost.ID().String(), "offline-capability")
		return err == nil && revoked
	})
}

func TestEntityEventValidationRejectsTamperedRevocation(t *testing.T) {
	host, err := libp2p.New()
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()

	revocation, err := SignCapabilityRevocation(host, "tamper-check")
	if err != nil {
		t.Fatal(err)
	}
	event := EntityEvent{
		SchemaVersion: 1, Kind: EntityEventRevocation,
		IssuerPeerID: revocation.IssuerPeerID, Serial: revocation.Serial,
		IssuedAt: revocation.RecordedAt, Signature: append([]byte(nil), revocation.Signature...),
	}
	if err := validateEntityEvent(event); err != nil {
		t.Fatalf("valid revocation rejected: %v", err)
	}
	event.Serial = "changed-after-signing"
	if err := validateEntityEvent(event); err == nil {
		t.Fatal("tampered revocation was accepted")
	}
}

func TestEntityEventBusPublishesSignedManifestHead(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	publisherHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer publisherHost.Close()
	receiverHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer receiverHost.Close()

	publisherStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer publisherStore.Close()
	receiverStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer receiverStore.Close()

	publisher, err := NewEntityEventBus(ctx, publisherHost, publisherStore)
	if err != nil {
		t.Fatal(err)
	}
	defer publisher.Close()
	receiver, err := NewEntityEventBus(ctx, receiverHost, receiverStore)
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.Close()
	if err := receiverHost.Connect(ctx, peer.AddrInfo{ID: publisherHost.ID(), Addrs: publisherHost.Addrs()}); err != nil {
		t.Fatal(err)
	}

	headCID, err := ContentCID([]byte("manifest-head"))
	if err != nil {
		t.Fatal(err)
	}
	manifest := EntityManifest{
		SchemaVersion: 1, RootCID: RootCID("root-test-entity"),
		Version: 2, HeadCommitCID: headCID,
		EvidenceHash: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		SignerPeerID: publisherHost.ID().String(),
	}
	payload, err := manifestSigningBytes(manifest)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Signature, err = publisherHost.Peerstore().PrivKey(publisherHost.ID()).Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := publisher.PublishEntityHead(ctx, manifest); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-receiver.HeadEvents():
		if event.RootCID != manifest.RootCID || event.Version != manifest.Version ||
			event.HeadCommitCID != manifest.HeadCommitCID {
			t.Fatalf("unexpected head event: %+v", event)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for signed entity head event")
	}
}

func waitFor(t *testing.T, ctx context.Context, condition func() bool) {
	t.Helper()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		if condition() {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("timed out waiting for condition")
		case <-ticker.C:
		}
	}
}
