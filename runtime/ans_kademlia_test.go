package per

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	datastore "github.com/ipfs/go-datastore"
	dssync "github.com/ipfs/go-datastore/sync"
	"github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestANSKademliaValidatorChecksNamespaceSignatureAndName(t *testing.T) {
	_, privateKey := newTestANSRegistry(t)
	record := signedTestANSRecord(t, privateKey, ANSScopeGlobal, "", 1, []byte("content"))
	value, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	validator := ansKademliaValidator{}
	if err := validator.Validate("/ans/"+record.Name, value); err != nil {
		t.Fatalf("valid signed record rejected: %v", err)
	}
	if err := validator.Validate("/ipns/"+record.Name, value); !errors.Is(err, ErrANSInvalidRecord) {
		t.Fatalf("expected namespace rejection, got %v", err)
	}
	if err := validator.Validate("/ans/other.app.ans", value); !errors.Is(err, ErrANSInvalidRecord) {
		t.Fatalf("expected key/name mismatch rejection, got %v", err)
	}
	record.ContentCID = "tampered"
	value, _ = json.Marshal(record)
	if err := validator.Validate("/ans/"+record.Name, value); err == nil {
		t.Fatal("tampered record was accepted")
	}
}

func TestANSKademliaSelectPrefersHighestVersionAndRejectsForks(t *testing.T) {
	_, privateKey := newTestANSRegistry(t)
	v1 := signedTestANSRecord(t, privateKey, ANSScopeGlobal, "", 1, []byte("v1"))
	v2 := signedTestANSRecord(t, privateKey, ANSScopeGlobal, "", 2, []byte("v2"))
	b1, _ := json.Marshal(v1)
	b2, _ := json.Marshal(v2)
	validator := ansKademliaValidator{}
	selected, err := validator.Select("/ans/"+v1.Name, [][]byte{b1, b2})
	if err != nil || selected != 1 {
		t.Fatalf("expected v2 selection, index=%d err=%v", selected, err)
	}
	fork, err := SignANSRecord(ANSRecord{
		Scope: ANSScopeGlobal, Name: v2.Name, RootCID: v2.RootCID,
		Version: 2, UpdatedAt: time.Date(2026, 12, 9, 14, 0, 0, 0, time.UTC),
		ContentCID: v1.ContentCID,
	}, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	bFork, _ := json.Marshal(fork)
	if _, err := validator.Select("/ans/"+v1.Name, [][]byte{b2, bFork}); !errors.Is(err, ErrANSConflict) {
		t.Fatalf("expected same-version fork conflict, got %v", err)
	}
}

func waitForANSKademliaRoutingTable(t *testing.T, ctx context.Context, router *ANSKademliaRouter) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if router.dht.RoutingTable().Size() > 0 {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for Kademlia routing table peer: %v", ctx.Err())
		case <-ticker.C:
		}
	}
}

// The publisher and resolver use separate hosts, DHT instances, and durable
// datastore instances. This exercises the actual libp2p Kademlia ValueStore,
// not an in-memory ANSValueRouter substitute.
func TestANSKademliaTwoNodeColdStartResolution(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	publisherHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer publisherHost.Close()
	resolverHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer resolverHost.Close()

	publisherInfo := peer.AddrInfo{ID: publisherHost.ID(), Addrs: publisherHost.Addrs()}
	resolverInfo := peer.AddrInfo{ID: resolverHost.ID(), Addrs: resolverHost.Addrs()}
	publisherRouter, err := NewANSKademliaRouter(ctx, ANSKademliaConfig{
		Host: publisherHost, Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
		BootstrapPeers: []peer.AddrInfo{resolverInfo}, Mode: dht.ModeServer,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer publisherRouter.Close()
	resolverRouter, err := NewANSKademliaRouter(ctx, ANSKademliaConfig{
		Host: resolverHost, Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
		BootstrapPeers: []peer.AddrInfo{publisherInfo}, Mode: dht.ModeServer,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer resolverRouter.Close()

	// Establish the configured bootstrap relationship in both directions.
	// Bootstrap starts DHT maintenance; waiting for populated routing tables
	// avoids a timing race where PutValue runs before either peer is usable.
	if err := publisherHost.Connect(ctx, resolverInfo); err != nil {
		t.Fatalf("connect publisher to resolver bootstrap peer: %v", err)
	}
	if err := resolverHost.Connect(ctx, publisherInfo); err != nil {
		t.Fatalf("connect resolver to publisher bootstrap peer: %v", err)
	}
	if err := publisherRouter.Bootstrap(ctx); err != nil {
		t.Fatalf("bootstrap publisher: %v", err)
	}
	if err := resolverRouter.Bootstrap(ctx); err != nil {
		t.Fatalf("bootstrap resolver: %v", err)
	}
	waitForANSKademliaRoutingTable(t, ctx, publisherRouter)
	waitForANSKademliaRoutingTable(t, ctx, resolverRouter)

	publisherRegistry, privateKey := newTestANSRegistry(t)
	publisher, err := NewANSGlobalDiscovery(publisherRegistry, publisherRouter)
	if err != nil {
		t.Fatal(err)
	}
	resolverRegistry, _ := newTestANSRegistry(t)
	resolver, err := NewANSGlobalDiscovery(resolverRegistry, resolverRouter)
	if err != nil {
		t.Fatal(err)
	}

	record := signedTestANSRecord(t, privateKey, ANSScopeGlobal, "", 2, []byte("published checkpoint"))
	if err := publisher.Publish(ctx, record); err != nil {
		t.Fatalf("publish through Kademlia: %v", err)
	}
	got, err := resolver.Resolve(ctx, record.Name)
	if err != nil {
		t.Fatalf("cold-start resolve through bootstrap Kademlia: %v", err)
	}
	if got.Version != record.Version || got.RootCID != record.RootCID || got.ContentCID != record.ContentCID {
		t.Fatalf("resolved wrong checkpoint: got=%+v want=%+v", got, record)
	}
}

// A publisher may go offline after its signed ANS value has been replicated.
// The third node must resolve through the remaining DHT, not a cached local
// registry entry or a direct connection to the original publisher.
func TestANSKademliaThreeNodeResolveAfterPublisherOffline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	type node struct {
		h      host.Host
		router *ANSKademliaRouter
	}
	nodes := make([]node, 3)
	for i := range nodes {
		h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
		if err != nil {
			t.Fatal(err)
		}
		nodes[i].h = h
		t.Cleanup(func() { _ = h.Close() })
	}
	for i := range nodes {
		router, err := NewANSKademliaRouter(ctx, ANSKademliaConfig{
			Host: nodes[i].h, Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
			Mode: dht.ModeServer,
		})
		if err != nil {
			t.Fatal(err)
		}
		nodes[i].router = router
		t.Cleanup(func() { _ = router.Close() })
	}
	// Build a deterministic chain (A-B-C). This avoids simultaneous
	// bidirectional dials while ensuring C reaches A through B.
	for _, edge := range [][2]int{{0, 1}, {1, 2}} {
		i, j := edge[0], edge[1]
		if err := nodes[i].h.Connect(ctx, peer.AddrInfo{
			ID: nodes[j].h.ID(), Addrs: nodes[j].h.Addrs(),
		}); err != nil {
			t.Fatalf("connect node %d to %d: %v", i, j, err)
		}
	}

	publisherRegistry, privateKey := newTestANSRegistry(t)
	publisher, err := NewANSGlobalDiscovery(publisherRegistry, nodes[0].router)
	if err != nil {
		t.Fatal(err)
	}
	record := signedTestANSRecord(t, privateKey, ANSScopeGlobal, "", 3, []byte("replicated checkpoint"))
	if err := publisher.Publish(ctx, record); err != nil {
		t.Fatalf("publish from node A: %v", err)
	}

	// Verify the intermediate node can obtain the value before A is removed.
	if _, err := nodes[1].router.GetValue(ctx, "/ans/"+record.Name); err != nil {
		t.Fatalf("intermediate node B did not receive replicated value: %v", err)
	}
	if err := nodes[0].router.Close(); err != nil {
		t.Fatalf("close publisher DHT: %v", err)
	}
	if err := nodes[0].h.Close(); err != nil {
		t.Fatalf("close publisher host: %v", err)
	}

	resolverRegistry, _ := newTestANSRegistry(t)
	resolver, err := NewANSGlobalDiscovery(resolverRegistry, nodes[2].router)
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolver.Resolve(ctx, record.Name)
	if err != nil {
		t.Fatalf("node C could not resolve after publisher went offline: %v", err)
	}
	if got.Version != record.Version || got.RootCID != record.RootCID || got.ContentCID != record.ContentCID {
		t.Fatalf("node C resolved wrong checkpoint: got=%+v want=%+v", got, record)
	}
}
