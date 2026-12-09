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
