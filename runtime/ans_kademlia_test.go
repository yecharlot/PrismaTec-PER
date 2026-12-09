package per

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	datastore "github.com/ipfs/go-datastore"
	dssync "github.com/ipfs/go-datastore/sync"
	pebbleds "github.com/ipfs/go-ds-pebble"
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

// The publisher and resolver use separate hosts, DHT instances, and durable
// datastore instances. This exercises the actual libp2p Kademlia ValueStore,
// not an in-memory ANSValueRouter substitute.
func TestANSKademliaTwoNodeColdStartResolution(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	newNode := func() (host.Host, *ANSKademliaRouter) {
		t.Helper()
		h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Close() })
		router, err := NewANSKademliaRouter(ctx, ANSKademliaConfig{
			Host:      h,
			Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
			Mode:      dht.ModeServer,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = router.Close() })
		return h, router
	}

	publisherHost, publisherRouter := newNode()
	resolverHost, resolverRouter := newNode()
	if err := resolverHost.Connect(ctx, peer.AddrInfo{
		ID: publisherHost.ID(), Addrs: publisherHost.Addrs(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := publisherHost.Connect(ctx, peer.AddrInfo{
		ID: resolverHost.ID(), Addrs: resolverHost.Addrs(),
	}); err != nil {
		t.Fatal(err)
	}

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
		t.Fatalf("cold-start resolve through Kademlia: %v", err)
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
	bootstrap := make([]peer.AddrInfo, 0, len(nodes)-1)
	for i := range nodes {
		bootstrap = append(bootstrap, peer.AddrInfo{ID: nodes[i].h.ID(), Addrs: nodes[i].h.Addrs()})
	}
	for i := range nodes {
		peers := make([]peer.AddrInfo, 0, len(nodes)-1)
		for j, info := range bootstrap {
			if j != i {
				peers = append(peers, info)
			}
		}
		router, err := NewANSKademliaRouter(ctx, ANSKademliaConfig{
			Host: nodes[i].h, Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
			BootstrapPeers: peers, Mode: dht.ModeServer,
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

	for i := range nodes {
		if err := nodes[i].router.Bootstrap(ctx); err != nil {
			t.Fatalf("bootstrap node %d: %v", i, err)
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


// Restarting a PER DHT router with the same durable datastore must retain its
// signed ANS value and allow a separate node to resolve it again.
func TestANSKademliaDurableDatastoreSurvivesRouterRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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

	path := filepath.Join(t.TempDir(), "ans-dht")
	openDatastore := func() datastore.Batching {
		t.Helper()
		db, err := pebbleds.NewDatastore(path)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	publisherDB := openDatastore()
	publisherRouter, err := NewANSKademliaRouter(ctx, ANSKademliaConfig{
		Host: publisherHost, Datastore: publisherDB, Mode: dht.ModeServer,
	})
	if err != nil {
		t.Fatal(err)
	}

	resolverRouter, err := NewANSKademliaRouter(ctx, ANSKademliaConfig{
		Host: resolverHost,
		Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
		BootstrapPeers: []peer.AddrInfo{{ID: publisherHost.ID(), Addrs: publisherHost.Addrs()}},
		Mode: dht.ModeServer,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer resolverRouter.Close()
	if err := resolverHost.Connect(ctx, peer.AddrInfo{
		ID: publisherHost.ID(), Addrs: publisherHost.Addrs(),
	}); err != nil {
		t.Fatal(err)
	}

	publisherRegistry, privateKey := newTestANSRegistry(t)
	publisher, err := NewANSGlobalDiscovery(publisherRegistry, publisherRouter)
	if err != nil {
		t.Fatal(err)
	}
	record := signedTestANSRecord(t, privateKey, ANSScopeGlobal, "", 4, []byte("durable ANS checkpoint"))
	if err := publisher.Publish(ctx, record); err != nil {
		t.Fatalf("publish before restart: %v", err)
	}
	if err := publisherRouter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := publisherDB.Close(); err != nil {
		t.Fatal(err)
	}

	publisherDB = openDatastore()
	publisherRouter, err = NewANSKademliaRouter(ctx, ANSKademliaConfig{
		Host: publisherHost, Datastore: publisherDB, Mode: dht.ModeServer,
	})
	if err != nil {
		t.Fatalf("reopen publisher DHT: %v", err)
	}
	defer publisherRouter.Close()
	defer publisherDB.Close()

	// Recreate the resolver DHT with a fresh empty datastore so it cannot
	// succeed from a value cached before the publisher restart.
	if err := resolverRouter.Close(); err != nil {
		t.Fatal(err)
	}
	resolverRouter, err = NewANSKademliaRouter(ctx, ANSKademliaConfig{
		Host: resolverHost,
		Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
		BootstrapPeers: []peer.AddrInfo{{ID: publisherHost.ID(), Addrs: publisherHost.Addrs()}},
		Mode: dht.ModeServer,
	})
	if err != nil {
		t.Fatalf("recreate cold resolver DHT: %v", err)
	}
	if err := resolverHost.Connect(ctx, peer.AddrInfo{
		ID: publisherHost.ID(), Addrs: publisherHost.Addrs(),
	}); err != nil {
		t.Fatalf("reconnect resolver to restarted publisher: %v", err)
	}

	// The resolver has an empty datastore. It must obtain the checkpoint
	// from the restarted publisher's durable DHT datastore.
	resolverRegistry, _ := newTestANSRegistry(t)
	resolver, err := NewANSGlobalDiscovery(resolverRegistry, resolverRouter)
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolver.Resolve(ctx, record.Name)
	if err != nil {
		t.Fatalf("resolve after publisher router restart: %v", err)
	}
	if got.Version != record.Version || got.RootCID != record.RootCID || got.ContentCID != record.ContentCID {
		t.Fatalf("resolved wrong checkpoint after restart: got=%+v want=%+v", got, record)
	}
}
