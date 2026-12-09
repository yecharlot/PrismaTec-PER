package per

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"path/filepath"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestANSNetworkReplicatesLocalAndGlobalNamesOverSharedRouter(t *testing.T) {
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

	storeA, err := OpenIPFSStore(filepath.Join(t.TempDir(), "a"))
	if err != nil {
		t.Fatal(err)
	}
	defer storeA.Close()
	storeB, err := OpenIPFSStore(filepath.Join(t.TempDir(), "b"))
	if err != nil {
		t.Fatal(err)
	}
	defer storeB.Close()
	registryA, _ := NewANSRegistry(storeA)
	registryB, _ := NewANSRegistry(storeB)

	busA, err := NewEntityEventBus(ctx, a, storeA, "ans-network-test")
	if err != nil {
		t.Fatal(err)
	}
	defer busA.Close()
	busB, err := NewEntityEventBus(ctx, b, storeB, "ans-network-test")
	if err != nil {
		t.Fatal(err)
	}
	defer busB.Close()
	ansA, err := NewANSNetworkWithRouter(ctx, busA.GossipSubRouter(), registryA, "ans-network-test")
	if err != nil {
		t.Fatal(err)
	}
	defer ansA.Close()
	ansB, err := NewANSNetworkWithRouter(ctx, busB.GossipSubRouter(), registryB, "ans-network-test")
	if err != nil {
		t.Fatal(err)
	}
	defer ansB.Close()

	if err := b.Connect(ctx, peer.AddrInfo{ID: a.ID(), Addrs: a.Addrs()}); err != nil {
		t.Fatal(err)
	}
	waitForANS := func(description string, condition func() bool) {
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
	waitForANS("local and global ANS topics", func() bool {
		return len(ansA.topics[ANSScopeLocal].ListPeers()) > 0 &&
			len(ansB.topics[ANSScopeLocal].ListPeers()) > 0 &&
			len(ansA.topics[ANSScopeGlobal].ListPeers()) > 0 &&
			len(ansB.topics[ANSScopeGlobal].ListPeers()) > 0
	})

	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	local := signedTestANSRecord(t, privateKey, ANSScopeLocal, "ans-network-test", 1, []byte("local app"))
	if err := ansA.Publish(ctx, local); err != nil {
		t.Fatal(err)
	}
	waitForANS("local ANS record replication", func() bool {
		_, err := registryB.Resolve(ctx, ANSScopeLocal, "ans-network-test", "sales.app.ans")
		return err == nil
	})

	global := signedTestANSRecord(t, privateKey, ANSScopeGlobal, "", 1, []byte("global app"))
	if err := ansA.Publish(ctx, global); err != nil {
		t.Fatal(err)
	}
	waitForANS("global ANS record replication", func() bool {
		_, err := registryB.Resolve(ctx, ANSScopeGlobal, "", "sales.app.ans")
		return err == nil
	})
}
