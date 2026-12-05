package per

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type failingReplicator struct { err error; calls []string }
func (r *failingReplicator) Replicate(_ context.Context, record Record) error {
	r.calls = append(r.calls, record.Evidence.TransitionID)
	return r.err
}

func durableRecords(t *testing.T) (*FileStore, []Record) {
	t.Helper()
	store, err := OpenFileStore(filepath.Join(t.TempDir(), "entity.journal"))
	if err != nil { t.Fatal(err) }
	auth := &testAuthenticator{}
	replica := &testReplicator{}
	entity, err := NewEntity(Config{
		Identity: Identity{RootCID:"root:outbox", NodeID:"node:a", PeerID:"peer:a"},
		Authority: NewAuthority("owner", map[string][]string{"worker":{"write"}}),
		Initial: map[string]string{"value":"initial"}, Authenticator:auth,
		Persister:store, Replicator:replica,
	})
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(context.Background(), validRequest("outbox-1", 0, setValue("value","next"))); err != nil { t.Fatal(err) }
	records, err := store.Load(context.Background(), "root:outbox")
	if err != nil { t.Fatal(err) }
	return store, records
}

func TestFileOutboxPersistsPendingAndAcknowledgedState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "replication.outbox")
	outbox, err := OpenFileOutbox(path)
	if err != nil { t.Fatal(err) }
	store, records := durableRecords(t)
	defer store.Close()
	record := records[1]
	if err := outbox.Enqueue(context.Background(), record); err != nil { t.Fatal(err) }
	pending, err := outbox.Pending(context.Background())
	if err != nil || len(pending) != 1 { t.Fatalf("pending = %d, err = %v; want 1", len(pending), err) }
	if err := outbox.Close(); err != nil { t.Fatal(err) }

	reopened, err := OpenFileOutbox(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	pending, err = reopened.Pending(context.Background())
	if err != nil || len(pending) != 1 || pending[0].Evidence.Hash != record.Evidence.Hash {
		t.Fatalf("recovered pending = %#v, err = %v", pending, err)
	}
	if err := reopened.Acknowledge(context.Background(), record); err != nil { t.Fatal(err) }
	if err := reopened.Close(); err != nil { t.Fatal(err) }
	reopened, err = OpenFileOutbox(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	pending, err = reopened.Pending(context.Background())
	if err != nil || len(pending) != 0 { t.Fatalf("pending after recovered ack = %d, err = %v", len(pending), err) }
	if err := reopened.Enqueue(context.Background(), record); err != nil { t.Fatalf("enqueue acknowledged record: %v", err) }
}

func TestOutboxReplicatorRetriesAfterRestart(t *testing.T) {
	store, records := durableRecords(t)
	defer store.Close()
	path := filepath.Join(t.TempDir(), "replication.outbox")
	outboxA, err := OpenFileOutbox(path)
	if err != nil { t.Fatal(err) }
	failed := &failingReplicator{err: errors.New("temporary network failure")}
	replicatorA, err := NewFileOutboxReplicator(outboxA, failed)
	if err != nil { t.Fatal(err) }
	if err := replicatorA.Replicate(context.Background(), records[1]); err == nil {
		t.Fatal("expected downstream failure")
	}
	if err := outboxA.Close(); err != nil { t.Fatal(err) }

	outboxB, err := OpenFileOutbox(path)
	if err != nil { t.Fatal(err) }
	defer outboxB.Close()
	recovered := &failingReplicator{}
	replicatorB, err := NewFileOutboxReplicator(outboxB, recovered)
	if err != nil { t.Fatal(err) }
	if err := replicatorB.Reconcile(context.Background(), records); err != nil { t.Fatal(err) }
	if len(recovered.calls) != 2 || recovered.calls[0] != "GENESIS" || recovered.calls[1] != "outbox-1" {
		t.Fatalf("reconciled deliveries = %#v, want genesis then transition", recovered.calls)
	}
	if err := replicatorB.Reconcile(context.Background(), records); err != nil { t.Fatal(err) }
	if len(recovered.calls) != 2 { t.Fatalf("acknowledged records redelivered: %#v", recovered.calls) }
}

func TestReconcileRepairsCrashBetweenJournalAndOutboxEnqueue(t *testing.T) {
	store, records := durableRecords(t)
	defer store.Close()
	outbox, err := OpenFileOutbox(filepath.Join(t.TempDir(), "empty.outbox"))
	if err != nil { t.Fatal(err) }
	defer outbox.Close()
	downstream := &failingReplicator{}
	replicator, err := NewFileOutboxReplicator(outbox, downstream)
	if err != nil { t.Fatal(err) }
	if err := replicator.Reconcile(context.Background(), records); err != nil { t.Fatal(err) }
	if len(downstream.calls) != len(records) {
		t.Fatalf("delivered records = %d, want journal records %d", len(downstream.calls), len(records))
	}
}

func TestFileOutboxRejectsInvalidTailAndOrphanAcknowledgement(t *testing.T) {
	t.Run("incomplete final event", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "incomplete.outbox")
		if err := os.WriteFile(path, []byte(`{"kind":`), 0o600); err != nil { t.Fatal(err) }
		if _, err := OpenFileOutbox(path); err == nil {
			t.Fatal("expected incomplete final event to be rejected")
		}
	})
	t.Run("acknowledgement without enqueue", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "orphan-ack.outbox")
		event := `{"kind":"ack","root_cid":"root:x","transition_id":"t1","evidence_hash":"hash"}` + "\n"
		if err := os.WriteFile(path, []byte(event), 0o600); err != nil { t.Fatal(err) }
		if _, err := OpenFileOutbox(path); !errors.Is(err, ErrInvalidJournal) {
			t.Fatalf("orphan acknowledgement error = %v, want ErrInvalidJournal", err)
		}
	})
}
