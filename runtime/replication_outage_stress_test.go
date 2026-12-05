package per

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestHTTPOutboxSurvivesExtendedNetworkOutageAndRestart(t *testing.T) {
	ctx := context.Background()
	sourceStore, records := newHTTPTestEntity(t, filepath.Join(t.TempDir(), "source.journal"))
	defer sourceStore.Close()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }

	offline := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
	}))
	offlineURL := offline.URL
	offline.Close()

	outboxPath := filepath.Join(t.TempDir(), "source.outbox")
	outboxA, err := OpenFileOutbox(outboxPath)
	if err != nil { t.Fatal(err) }
	offlineReplicator := newHTTPTestReplicator(t, offlineURL+ReplicationHTTPPath, "node:source", privateKey)
	durableA, err := NewFileOutboxReplicator(outboxA, offlineReplicator)
	if err != nil { t.Fatal(err) }
	for _, record := range records {
		if err := durableA.Replicate(ctx, record); err == nil {
			t.Fatalf("delivery %s unexpectedly succeeded while destination was offline", record.Evidence.TransitionID)
		}
	}
	pending, err := outboxA.Pending(ctx)
	if err != nil { t.Fatal(err) }
	if len(pending) != len(records) {
		t.Fatalf("pending after outage=%d, want all %d records", len(pending), len(records))
	}
	if err := outboxA.Close(); err != nil { t.Fatal(err) }

	targetStore, err := OpenFileStore(filepath.Join(t.TempDir(), "target.journal"))
	if err != nil { t.Fatal(err) }
	defer targetStore.Close()
	publicKey := privateKey.Public().(ed25519.PublicKey)
	receiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store: targetStore, TrustedNodeKeys: map[NodeID]ed25519.PublicKey{"node:source":publicKey},
	})
	if err != nil { t.Fatal(err) }
	online := httptest.NewServer(receiver)
	defer online.Close()

	// Reopen durable state as a new process would, then retry the entire journal.
	outboxB, err := OpenFileOutbox(outboxPath)
	if err != nil { t.Fatalf("reopen outbox after outage: %v", err) }
	defer outboxB.Close()
	onlineReplicator := newHTTPTestReplicator(t, online.URL+ReplicationHTTPPath, "node:source", privateKey)
	durableB, err := NewFileOutboxReplicator(outboxB, onlineReplicator)
	if err != nil { t.Fatal(err) }
	if err := durableB.Reconcile(ctx, records); err != nil {
		t.Fatalf("reconcile after destination recovered: %v", err)
	}
	pending, err = outboxB.Pending(ctx)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending after recovery=%d err=%v; want empty", len(pending), err)
	}
	received, err := targetStore.Load(ctx, records[0].Identity.RootCID)
	if err != nil { t.Fatal(err) }
	if len(received) != len(records) {
		t.Fatalf("destination received %d records after recovery; want %d", len(received), len(records))
	}
	for i := range records {
		if !recordsEqual(records[i], received[i]) {
			t.Fatalf("destination record %d differs after outage recovery", i)
		}
	}
}
