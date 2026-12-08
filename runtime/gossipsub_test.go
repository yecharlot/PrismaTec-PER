package per

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestCapabilityRevocationSignatureRejectsMutation(t *testing.T) {
	h, err := libp2p.New()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()

	revocation, err := SignCapabilityRevocation(h, "serial-original")
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyCapabilityRevocation(revocation); err != nil {
		t.Fatalf("valid issuer signature rejected: %v", err)
	}
	revocation.Serial = "serial-forged"
	if err := VerifyCapabilityRevocation(revocation); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("mutated revocation error=%v, want access denied", err)
	}
}

func TestGossipSubPersistsAndRelaysRevocationsAndHeadHints(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	newHost := func() host.Host {
		h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	a, b, c := newHost(), newHost(), newHost()
	defer a.Close()
	defer b.Close()
	defer c.Close()

	storeA, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer storeA.Close()
	storeB, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer storeB.Close()
	storeC, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer storeC.Close()

	busA, err := NewEntityEventBus(ctx, a, storeA, "gossipsub-integration")
	if err != nil {
		t.Fatal(err)
	}
	defer busA.Close()
	busB, err := NewEntityEventBus(ctx, b, storeB, "gossipsub-integration")
	if err != nil {
		t.Fatal(err)
	}
	defer busB.Close()
	busC, err := NewEntityEventBus(ctx, c, storeC, "gossipsub-integration")
	if err != nil {
		t.Fatal(err)
	}
	defer busC.Close()

	if err := b.Connect(ctx, peer.AddrInfo{ID: a.ID(), Addrs: a.Addrs()}); err != nil {
		t.Fatal(err)
	}
	if err := c.Connect(ctx, peer.AddrInfo{ID: b.ID(), Addrs: b.Addrs()}); err != nil {
		t.Fatal(err)
	}
	waitFor := func(description string, condition func() bool) {
		t.Helper()
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()
		for {
			if condition() {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("timed out waiting for %s: %v", description, ctx.Err())
			case <-ticker.C:
			}
		}
	}
	waitFor("GossipSub mesh membership", func() bool {
		return containsPeer(busA.topic.ListPeers(), b.ID()) &&
			containsPeer(busB.topic.ListPeers(), a.ID()) &&
			containsPeer(busB.topic.ListPeers(), c.ID()) &&
			containsPeer(busC.topic.ListPeers(), b.ID())
	})

	const serial = "revocation-relay-test"
	if err := busA.PublishCapabilityRevocation(ctx, serial); err != nil {
		t.Fatal(err)
	}
	waitFor("first-hop durable revocation", func() bool {
		revoked, err := storeB.IsCapabilityRevoked(ctx, a.ID().String(), serial)
		return err == nil && revoked
	})
	known, err := storeB.ListCapabilityRevocations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	foundSigned := false
	for _, item := range known {
		if item.IssuerPeerID == a.ID().String() && item.Serial == serial && len(item.Signature) != 0 {
			foundSigned = true
		}
	}
	if !foundSigned {
		t.Fatal("receiver did not persist the issuer signature for relay")
	}

	// B republishes A's signed fact using B's transport identity. C must validate
	// A's issuer signature rather than incorrectly requiring the relay to be A.
	if err := busB.replayOnce(); err != nil {
		t.Fatal(err)
	}
	waitFor("relayed durable revocation", func() bool {
		revoked, err := storeC.IsCapabilityRevoked(ctx, a.ID().String(), serial)
		return err == nil && revoked
	})

	headCID, err := ContentCID([]byte("immutable-head-locator"))
	if err != nil {
		t.Fatal(err)
	}
	if err := busA.PublishEntityHead(ctx, EntityManifest{
		RootCID: RootCID("root-gossip-head"), Version: 3,
		HeadCommitCID: headCID, EvidenceHash: strings.Repeat("a", 64),
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-busB.HeadEvents():
		if event.Kind != EntityEventHead || event.RootCID != RootCID("root-gossip-head") ||
			event.Version != 3 || event.HeadCommitCID != headCID {
			t.Fatalf("unexpected head hint: %+v", event)
		}
	case <-ctx.Done():
		t.Fatalf("head hint was not delivered: %v", ctx.Err())
	}
}

func containsPeer(peers []peer.ID, target peer.ID) bool {
	for _, candidate := range peers {
		if candidate == target {
			return true
		}
	}
	return false
}

func TestSignedCapabilityRevocationsSurviveStoreReopen(t *testing.T) {
	ctx := context.Background()
	h, err := libp2p.New()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()

	path := t.TempDir()
	store, err := OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := SignCapabilityRevocation(h, "durable-signed-serial")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RevokeCapabilitySigned(ctx, signed); err != nil {
		t.Fatal(err)
	}
	if err := store.RevokeCapability(ctx, h.ID().String(), "legacy-local-serial"); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()

	revoked, err := reopened.IsCapabilityRevoked(ctx, h.ID().String(), "durable-signed-serial")
	if err != nil || !revoked {
		t.Fatalf("signed revocation after reopen: revoked=%v err=%v", revoked, err)
	}
	revoked, err = reopened.IsCapabilityRevoked(ctx, h.ID().String(), "legacy-local-serial")
	if err != nil || !revoked {
		t.Fatalf("legacy local revocation after reopen: revoked=%v err=%v", revoked, err)
	}
	records, err := reopened.ListCapabilityRevocations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Serial != "durable-signed-serial" ||
		VerifyCapabilityRevocation(records[0]) != nil {
		t.Fatalf("unexpected replayable revocation index after reopen: %+v", records)
	}
}

func TestOfflineCustodianReceivesDurableRevocationAfterReconnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	newHost := func() host.Host {
		h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	a, b := newHost(), newHost()
	defer a.Close()
	defer b.Close()

	storeA, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer storeA.Close()
	storeB, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer storeB.Close()

	// A records the signed revocation while B is offline. The durable local
	// index, not GossipSub's transient message cache, is the replay source.
	const serial = "offline-custodian-revocation"
	signed, err := SignCapabilityRevocation(a, serial)
	if err != nil {
		t.Fatal(err)
	}
	if err := storeA.RevokeCapabilitySigned(ctx, signed); err != nil {
		t.Fatal(err)
	}

	busA, err := NewEntityEventBus(ctx, a, storeA, "offline-revocation-network")
	if err != nil {
		t.Fatal(err)
	}
	defer busA.Close()

	// B has no subscription while A starts. It joins later with an empty store.
	busB, err := NewEntityEventBus(ctx, b, storeB, "offline-revocation-network")
	if err != nil {
		t.Fatal(err)
	}
	defer busB.Close()
	if err := b.Connect(ctx, peer.AddrInfo{ID: a.ID(), Addrs: a.Addrs()}); err != nil {
		t.Fatal(err)
	}

	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		revoked, err := storeB.IsCapabilityRevoked(ctx, a.ID().String(), serial)
		if err == nil && revoked {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("offline custodian did not receive durable revocation after reconnect: %v", ctx.Err())
		case <-ticker.C:
		}
	}

	records, err := storeB.ListCapabilityRevocations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].IssuerPeerID != a.ID().String() ||
		records[0].Serial != serial || VerifyCapabilityRevocation(records[0]) != nil {
		t.Fatalf("reconnected custodian stored invalid revocation record: %+v", records)
	}
}
