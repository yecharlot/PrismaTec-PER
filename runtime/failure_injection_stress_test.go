package per

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func custodyCrashOffer() CustodyOffer {
	return CustodyOffer{
		RootCID: "root:custody-crash", FromNodeID: "node:source",
		ToNodeID: "node:destination", TransitionID: "handoff-crash",
		ExpectedVersion: 4, PreviousEvidenceHash: "previous",
		StateHash: "state", AuthorityHash: "authority",
		Challenge: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}
}

func TestCustodyReservationCrashHelper(t *testing.T) {
	if os.Getenv("PER_CUSTODY_CRASH_HELPER") != "1" {
		return
	}
	registry, err := OpenFileCustodyReservations(os.Getenv("PER_CUSTODY_CRASH_PATH"))
	if err != nil {
		os.Exit(2)
	}
	if err := registry.Reserve(context.Background(), custodyCrashOffer()); err != nil {
		os.Exit(3)
	}
	// Deliberately exit without Close: the durable reservation must survive process death.
	os.Exit(0)
}

func TestCustodyReservationSurvivesAbruptProcessTermination(t *testing.T) {
	path := filepath.Join(t.TempDir(), "custody-reservations.jsonl")
	command := exec.Command(os.Args[0], "-test.run=^TestCustodyReservationCrashHelper$")
	command.Env = append(os.Environ(), "PER_CUSTODY_CRASH_HELPER=1", "PER_CUSTODY_CRASH_PATH="+path)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("reservation writer failed: %v: %s", err, output)
	}

	registry, err := OpenFileCustodyReservations(path)
	if err != nil {
		t.Fatalf("reopen reservation registry after process death: %v", err)
	}
	defer registry.Close()
	offer := custodyCrashOffer()
	if err := registry.Verify(context.Background(), offer); err != nil {
		t.Fatalf("durable reservation was lost after process death: %v", err)
	}
	competing := offer
	competing.ToNodeID = "node:attacker"
	competing.TransitionID = "competing-handoff"
	competing.Challenge = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	if err := registry.Reserve(context.Background(), competing); !errors.Is(err, ErrCustodyReservationConflict) {
		t.Fatalf("competing reservation error=%v, want ErrCustodyReservationConflict", err)
	}
}

func TestFileStoreRejectsTruncatedJournalTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "truncated.journal")
	store, err := OpenFileStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("{\"partial\":"); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if recovered, err := OpenFileStore(path); err == nil {
		recovered.Close()
		t.Fatal("journal with an incomplete final record was accepted")
	}
}

func TestHTTPOutboxRetainsRecordAcrossRequestTimeoutAndRetry(t *testing.T) {
	source, records := newHTTPTestEntity(t, filepath.Join(t.TempDir(), "source.journal"))
	defer source.Close()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	target, err := OpenFileStore(filepath.Join(t.TempDir(), "target.journal"))
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	receiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store: target, TrustedNodeKeys: map[NodeID]ed25519.PublicKey{"node:source": publicKey},
	})
	if err != nil {
		t.Fatal(err)
	}

	var firstCall atomic.Bool
	firstCall.Store(true)
	entered := make(chan struct{}, 1)
	releaseFirstRequest := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if firstCall.CompareAndSwap(true, false) {
			entered <- struct{}{}
			<-releaseFirstRequest
			return
		}
		receiver.ServeHTTP(w, r)
	}))
	defer func() {
		// Always release the intentionally stalled handler before waiting for shutdown.
		close(releaseFirstRequest)
		server.Close()
	}()

	client := &http.Client{Timeout: 500 * time.Millisecond}
	replicator, err := NewHTTPReplicator(HTTPReplicatorConfig{
		Endpoint: server.URL + ReplicationHTTPPath, SignerNodeID: "node:source",
		PrivateKey: privateKey, Client: client, AllowInsecureHTTP: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	outbox, err := OpenFileOutbox(filepath.Join(t.TempDir(), "source.outbox"))
	if err != nil {
		t.Fatal(err)
	}
	defer outbox.Close()
	durable, err := NewFileOutboxReplicator(outbox, replicator)
	if err != nil {
		t.Fatal(err)
	}

	err = durable.Replicate(context.Background(), records[0])
	if err == nil {
		t.Fatal("expected first delivery to time out")
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed-out request never reached the receiver")
	}
	pending, err := outbox.Pending(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].Evidence.TransitionID != records[0].Evidence.TransitionID {
		t.Fatalf("pending after timeout=%#v; want the undelivered record retained", pending)
	}

	if err := durable.Reconcile(context.Background(), records[:1]); err != nil {
		t.Fatalf("retry after receiver becomes responsive: %v", err)
	}
	pending, err = outbox.Pending(context.Background())
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending after successful retry=%d err=%v; want empty", len(pending), err)
	}
	received, err := target.Load(context.Background(), records[0].Identity.RootCID)
	if err != nil || len(received) != 1 {
		t.Fatalf("target records=%d err=%v; want exactly one committed genesis", len(received), err)
	}
}

func TestFileOutboxRejectsTruncatedTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "truncated.outbox")
	outbox, err := OpenFileOutbox(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := outbox.Close(); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("{\"partial\":"); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if recovered, err := OpenFileOutbox(path); err == nil {
		recovered.Close()
		t.Fatal("outbox with an incomplete final event was accepted")
	}
}
