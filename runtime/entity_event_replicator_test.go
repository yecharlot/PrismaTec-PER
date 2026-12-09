package per

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

type gossipEventTestReplicator struct {
	calls int
	err   error
}

func (r *gossipEventTestReplicator) Replicate(ctx context.Context, record Record) error {
	r.calls++
	return r.err
}

func TestOutboxDispatcherPublishesHeadHintAfterReplication(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	providerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerHost.Close()
	receiverHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer receiverHost.Close()

	providerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	receiverStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer receiverStore.Close()

	providerBus, err := NewEntityEventBus(ctx, providerHost, providerStore, "outbox-event-integration")
	if err != nil {
		t.Fatal(err)
	}
	defer providerBus.Close()
	receiverBus, err := NewEntityEventBus(ctx, receiverHost, receiverStore, "outbox-event-integration")
	if err != nil {
		t.Fatal(err)
	}
	defer receiverBus.Close()

	if err := receiverHost.Connect(ctx, peer.AddrInfo{ID: providerHost.ID(), Addrs: providerHost.Addrs()}); err != nil {
		t.Fatal(err)
	}
	waitForGossipPeer(t, ctx, providerBus, receiverHost.ID())

	entity, err := NewEntity(ipfsConfig(providerStore))
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "outbox-gossip-transition", ActorID: "owner", Capability: "write",
		ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if evidence.Hash == "" {
		t.Fatal("transition did not produce causal evidence")
	}

	downstream := &gossipEventTestReplicator{}
	publisher, err := NewEntityEventReplicator(downstream, providerStore, providerBus)
	if err != nil {
		t.Fatal(err)
	}
	dispatcher, err := NewOutboxDispatcher(providerStore, publisher)
	if err != nil {
		t.Fatal(err)
	}
	delivered, err := dispatcher.DispatchBatch(ctx, "gossip-worker", 10, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if delivered != 1 || downstream.calls != 1 {
		t.Fatalf("outbox delivery=%d downstream calls=%d, want 1 each", delivered, downstream.calls)
	}

	// The provider's local Pulse is emitted only after durable downstream
	// replication succeeds; the receiver gets the corresponding network hint.
	select {
	case event := <-providerBus.Pulses():
		if event.Target != string(entity.Identity().RootCID) || event.Type != "entity.head.committed" ||
			event.Data["version"] != "1" || event.Data["evidence_hash"] != evidence.Hash ||
			event.Data["commit_cid"] == "" || event.Sequence == 0 || event.ID == "" {
			t.Fatalf("unexpected provider-local committed pulse: %+v", event)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for provider-local committed pulse")
	}

	select {
	case event := <-receiverBus.Pulses():
		if event.Target != string(entity.Identity().RootCID) || event.Type != "entity.head.committed" ||
			event.Data["version"] != "1" || event.Data["evidence_hash"] != evidence.Hash ||
			event.Data["commit_cid"] == "" || event.Sequence == 0 || event.ID == "" {
			t.Fatalf("unexpected outbox-triggered head event: %+v", event)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for outbox-triggered head event")
	}
}

func TestEntityEventReplicatorDoesNotPublishAfterDownstreamFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	h, err := libp2p.New()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	bus, err := NewEntityEventBus(ctx, h, store, "failed-replication")
	if err != nil {
		t.Fatal(err)
	}
	defer bus.Close()

	downstream := &gossipEventTestReplicator{err: errors.New("replication unavailable")}
	publisher, err := NewEntityEventReplicator(downstream, store, bus)
	if err != nil {
		t.Fatal(err)
	}
	err = publisher.Replicate(ctx, Record{
		Identity: Identity{RootCID: "root:missing"},
		Snapshot: Snapshot{Version: 1},
	})
	if err == nil || downstream.calls != 1 {
		t.Fatalf("replicate error=%v downstream calls=%d, want downstream failure", err, downstream.calls)
	}
	select {
	case event := <-bus.HeadEvents():
		t.Fatalf("published event despite downstream failure: %+v", event)
	default:
	}
	select {
	case pulse := <-bus.Pulses():
		t.Fatalf("emitted Pulse despite downstream failure: %+v", pulse)
	default:
	}
}

func waitForGossipPeer(t *testing.T, ctx context.Context, bus *EntityEventBus, target peer.ID) {
	t.Helper()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		for _, candidate := range bus.topic.ListPeers() {
			if candidate == target {
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("timed out waiting for GossipSub peer")
		case <-ticker.C:
		}
	}
}


func TestEntityEventReplicatorDoesNotEmitPulseWhenHeadPublishFails(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	publishCtx, cancelPublish := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancelPublish()

	h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	bus, err := NewEntityEventBus(ctx, h, store, "failed-head-publication")
	if err != nil {
		t.Fatal(err)
	}
	defer bus.Close()

	entity, err := NewEntity(ipfsConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	_, err = entity.RequestTransition(context.Background(), TransitionRequest{
		ID: "publish-failure-transition", ActorID: "owner", Capability: "write",
		ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	records, err := store.LoadRecords(context.Background(), entity.Identity().RootCID)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("persisted records=%d, want 1", len(records))
	}

	publisher, err := NewEntityEventReplicator(&gossipEventTestReplicator{}, store, bus)
	if err != nil {
		t.Fatal(err)
	}
	if err := publisher.Replicate(publishCtx, records[0]); err == nil {
		t.Fatal("expected head publication to fail without a GossipSub peer")
	}
	select {
	case pulse := <-bus.Pulses():
		t.Fatalf("emitted local Pulse before successful head publication: %+v", pulse)
	default:
	}
}
