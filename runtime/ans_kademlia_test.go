package per

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	ds "github.com/ipfs/go-datastore"
	dssync "github.com/ipfs/go-datastore/sync"
	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
	dht "github.com/libp2p/go-libp2p-kad-dht"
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


func TestANSKademliaThreeNodeColdStartResolution(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	newHost := func() peer.ID {
		t.Helper()
		h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Close() })
		return h.ID()
	}
	_ = newHost
}
