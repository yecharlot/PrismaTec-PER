package per

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const custodyCrashHelperEnv = "PRISMATEC_PER_CUSTODY_CRASH_HELPER"

type exitAfterOutboxFailureReplicator struct {
	downstream Replicator
}

func (r exitAfterOutboxFailureReplicator) Replicate(ctx context.Context, record Record) error {
	err := r.downstream.Replicate(ctx, record)
	if err != nil {
		// The FileOutboxReplicator has already fsynced the enqueue before trying
		// the unavailable endpoint. os.Exit bypasses defers and models abrupt death.
		os.Exit(86)
	}
	os.Exit(87) // The test requires the remote delivery to be unavailable.
	return nil
}

// TestCustodyCrashProcessHelper is both a test and the child-process entry point.
// The parent starts this exact test in a separate OS process and waits for exit 86.
func TestCustodyCrashProcessHelper(t *testing.T) {
	if os.Getenv(custodyCrashHelperEnv) != "1" {
		t.Skip("subprocess helper")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	sourcePath := os.Getenv("PRISMATEC_PER_SOURCE_JOURNAL")
	outboxPath := os.Getenv("PRISMATEC_PER_SOURCE_OUTBOX")
	offlineEndpoint := os.Getenv("PRISMATEC_PER_OFFLINE_REPLICATION_ENDPOINT")
	root := RootCID(os.Getenv("PRISMATEC_PER_ROOT_CID"))
	sourcePrivate, err := base64.StdEncoding.DecodeString(os.Getenv("PRISMATEC_PER_SOURCE_PRIVATE"))
	if err != nil {
		t.Fatal(err)
	}
	sourcePublic, err := base64.StdEncoding.DecodeString(os.Getenv("PRISMATEC_PER_SOURCE_PUBLIC"))
	if err != nil {
		t.Fatal(err)
	}
	destinationPublic, err := base64.StdEncoding.DecodeString(os.Getenv("PRISMATEC_PER_DESTINATION_PUBLIC"))
	if err != nil {
		t.Fatal(err)
	}
	endpoint := os.Getenv("PRISMATEC_PER_DESTINATION_ENDPOINT")
	certificateDER, err := base64.StdEncoding.DecodeString(os.Getenv("PRISMATEC_PER_DESTINATION_CERT"))
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(certificateDER)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(certificate)
	tlsClient := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
	}}

	store, err := OpenFileStore(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	sourceNode := NodeID("node:crash-source")
	destinationNode := NodeID("node:crash-destination")
	outbox, err := OpenFileOutbox(outboxPath)
	if err != nil {
		t.Fatal(err)
	}
	offlineReplicator, err := NewHTTPReplicator(HTTPReplicatorConfig{
		Endpoint: offlineEndpoint,
		SignerNodeID: sourceNode,
		PrivateKey: ed25519.PrivateKey(sourcePrivate),
	})
	if err != nil {
		t.Fatal(err)
	}
	durableOutbox, err := NewFileOutboxReplicator(outbox, offlineReplicator)
	if err != nil {
		t.Fatal(err)
	}
	protocol, err := NewHTTPRemoteCustodyProtocol(HTTPRemoteCustodyProtocolConfig{
		SourceNodeID: sourceNode,
		SourcePrivateKey: ed25519.PrivateKey(sourcePrivate),
		DestinationEndpoints: map[NodeID]string{destinationNode: endpoint},
		DestinationKeys: map[NodeID]ed25519.PublicKey{
			sourceNode: ed25519.PublicKey(sourcePublic),
			destinationNode: ed25519.PublicKey(destinationPublic),
		},
		Client: tlsClient,
	})
	if err != nil {
		t.Fatal(err)
	}
	entity, err := RecoverEntity(ctx, Config{
		Identity: Identity{RootCID: root, NodeID: sourceNode, PeerID: "peer:source-subprocess"},
		Authenticator: &testAuthenticator{},
		Persister: store,
		Replicator: exitAfterOutboxFailureReplicator{downstream: durableOutbox},
		CustodyProtocol: protocol,
	}, store)
	if err != nil {
		t.Fatal(err)
	}
	_, err = entity.RequestTransition(ctx, TransitionRequest{
		ID: "handoff-durable-before-process-death",
		ActorID: "owner",
		Capability: CustodyTransferCapability,
		ExpectedVersion: 0,
		Operation: TransferCustody{ToNodeID: destinationNode},
	})
	if err == nil {
		t.Fatal("expected process to terminate inside replicator before RequestTransition returns")
	}
	t.Fatalf("child did not terminate at the expected durable crash boundary: %v", err)
}

func TestTwoProcessCustodyHandoffSurvivesAbruptSourceDeath(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	root := RootCID("root:two-process-crash-handoff")
	sourceNode := NodeID("node:crash-source")
	destinationNode := NodeID("node:crash-destination")
	sourcePublic, sourcePrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	destinationPublic, destinationPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	sourcePath := filepath.Join(dir, "source.journal")
	destinationPath := filepath.Join(dir, "destination.journal")
	reservationPath := filepath.Join(dir, "destination-reservations.journal")
	outboxPath := filepath.Join(dir, "source.outbox")

	// Process A creates the entity's durable genesis. The destination receives
	// that verified prefix before it is allowed to reserve a custody handoff.
	sourceStore, err := OpenFileStore(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewEntity(Config{
		Identity: Identity{RootCID: root, NodeID: sourceNode, PeerID: "peer:source-bootstrap"},
		Authority: NewAuthority("owner", map[string][]string{
			"owner": {CustodyTransferCapability, "write"},
		}),
		Initial: map[string]string{"status": "ready"},
		Authenticator: &testAuthenticator{},
		Persister: sourceStore,
		Replicator: &testReplicator{},
	})
	if err != nil {
		t.Fatal(err)
	}
	genesis, err := sourceStore.Load(ctx, root)
	if err != nil || len(genesis) != 1 {
		t.Fatalf("source genesis len=%d err=%v", len(genesis), err)
	}
	if err := sourceStore.Close(); err != nil {
		t.Fatal(err)
	}

	destinationStore, err := OpenFileStore(destinationPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := destinationStore.Persist(ctx, genesis[0]); err != nil {
		t.Fatal(err)
	}
	reservations, err := OpenFileCustodyReservations(reservationPath)
	if err != nil {
		t.Fatal(err)
	}
	receiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store: destinationStore,
		TrustedNodeKeys: map[NodeID]ed25519.PublicKey{
			sourceNode: sourcePublic,
			destinationNode: destinationPublic,
		},
		CustodyProtocol: &pinnedCustodyVerifier{keys: map[NodeID]ed25519.PublicKey{
			destinationNode: destinationPublic,
		}},
		NodeID: destinationNode,
		PrivateKey: destinationPrivate,
		Reservations: reservations,
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(receiver)
	defer server.Close()
	defer destinationStore.Close()
	defer reservations.Close()

	// Launch a genuinely separate Go test process. It authenticates to the
	// destination, obtains its signed reservation, persists the handoff locally,
	// then queues the signed record in its durable outbox. The replication endpoint
	// is deliberately unreachable, so the child dies after the outbox fsync and
	// before the destination receives the handoff record.
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCustodyCrashProcessHelper$")
	command.Env = append(os.Environ(),
		custodyCrashHelperEnv+"=1",
		"PRISMATEC_PER_SOURCE_JOURNAL="+sourcePath,
		"PRISMATEC_PER_SOURCE_OUTBOX="+outboxPath,
		"PRISMATEC_PER_OFFLINE_REPLICATION_ENDPOINT=https://127.0.0.1:1"+ReplicationHTTPPath,
		"PRISMATEC_PER_ROOT_CID="+string(root),
		"PRISMATEC_PER_SOURCE_PRIVATE="+base64.StdEncoding.EncodeToString(sourcePrivate),
		"PRISMATEC_PER_SOURCE_PUBLIC="+base64.StdEncoding.EncodeToString(sourcePublic),
		"PRISMATEC_PER_DESTINATION_PUBLIC="+base64.StdEncoding.EncodeToString(destinationPublic),
		"PRISMATEC_PER_DESTINATION_ENDPOINT="+server.URL,
		"PRISMATEC_PER_DESTINATION_CERT="+base64.StdEncoding.EncodeToString(server.Certificate().Raw),
	)
	childOutput, childErr := command.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(childErr, &exitErr) || exitErr.ExitCode() != 86 {
		t.Fatalf("source subprocess exit=%v output=%s; want deliberate exit 86 after local durable append", childErr, childOutput)
	}

	// The source process is gone and its OS file lock has been released. Its
	// journal must contain the complete handoff. The outbox must also contain the
	// unacknowledged handoff because the destination was unreachable at crash time.
	restartedSource, err := OpenFileStore(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	sourceHistory, err := restartedSource.Load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(sourceHistory) != 2 {
		t.Fatalf("source durable history has %d records, want genesis + handoff", len(sourceHistory))
	}
	handoff := sourceHistory[1]
	if handoff.Evidence.Custody == nil ||
		handoff.Identity.NodeID != destinationNode ||
		handoff.Evidence.TransitionID != "handoff-durable-before-process-death" {
		t.Fatalf("source journal did not durably record exact custody handoff: %#v", handoff)
	}

	// The destination still has only genesis and a durable pending reservation.
	beforeDelivery, err := destinationStore.Load(ctx, root)
	if err != nil || len(beforeDelivery) != 1 {
		t.Fatalf("destination history before recovery len=%d err=%v; want genesis only", len(beforeDelivery), err)
	}
	if err := reservations.Verify(ctx, handoff.Evidence.Custody.Offer); err != nil {
		t.Fatalf("destination lost pending reservation across source process death: %v", err)
	}

	// Reopen the outbox as a new process would. It must retain the handoff enqueue
	// with no acknowledgement. Reconcile also reconstructs any missing entries
	// from the source journal and delivers idempotently.
	restartedOutbox, err := OpenFileOutbox(outboxPath)
	if err != nil {
		t.Fatal(err)
	}
	defer restartedOutbox.Close()
	pending, err := restartedOutbox.Pending(ctx)
	if err != nil || len(pending) != 1 || pending[0].Evidence.TransitionID != handoff.Evidence.TransitionID {
		t.Fatalf("durable outbox pending=%d err=%v; want exact unacknowledged handoff", len(pending), err)
	}
	// The receiver validates the pinned source signature, the destination reservation,
	// the full causal chain and the destination's Ed25519 acceptance proof.
	replicator, err := NewHTTPReplicator(HTTPReplicatorConfig{
		Endpoint: server.URL + ReplicationHTTPPath,
		SignerNodeID: sourceNode,
		PrivateKey: sourcePrivate,
		Client: &http.Client{Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: func() *x509.CertPool {
				pool := x509.NewCertPool()
				pool.AddCert(server.Certificate())
				return pool
			}(), MinVersion: tls.VersionTLS12},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	durableRelay, err := NewFileOutboxReplicator(restartedOutbox, replicator)
	if err != nil {
		t.Fatal(err)
	}
	if err := durableRelay.Reconcile(ctx, sourceHistory); err != nil {
		t.Fatalf("reconcile durable source outbox after process restart: %v", err)
	}
	pending, err = restartedOutbox.Pending(ctx)
	if err != nil || len(pending) != 0 {
		t.Fatalf("outbox after successful reconciliation pending=%d err=%v; want empty", len(pending), err)
	}
	afterDelivery, err := destinationStore.Load(ctx, root)
	if err != nil || len(afterDelivery) != 2 || !recordsEqual(afterDelivery[1], handoff) {
		t.Fatalf("destination failed to persist exact handoff after recovery: len=%d err=%v", len(afterDelivery), err)
	}
	if err := reservations.Verify(ctx, handoff.Evidence.Custody.Offer); !errors.Is(err, ErrCustodyReservationConflict) {
		t.Fatalf("destination reservation was not completed after durable handoff: %v", err)
	}
	if err := restartedSource.Close(); err != nil {
		t.Fatal(err)
	}

	// Destination process activation requires its own private key, not merely a
	// caller-supplied NodeID. It can continue the entity only after history sync.
	destinationProtocol, err := NewHTTPRemoteCustodyProtocol(HTTPRemoteCustodyProtocolConfig{
		SourceNodeID: destinationNode,
		SourcePrivateKey: destinationPrivate,
		DestinationKeys: map[NodeID]ed25519.PublicKey{destinationNode: destinationPublic},
	})
	if err != nil {
		t.Fatal(err)
	}
	destinationEntity, err := RecoverEntity(ctx, Config{
		Identity: Identity{RootCID: root, NodeID: destinationNode, PeerID: "peer:destination-process"},
		Authenticator: &testAuthenticator{},
		Persister: destinationStore,
		Replicator: &testReplicator{},
		CustodyProtocol: destinationProtocol,
	}, destinationStore)
	if err != nil {
		t.Fatalf("destination could not recover after process crash and history delivery: %v", err)
	}
	if destinationEntity.Snapshot().Version != 1 || destinationEntity.Identity().NodeID != destinationNode {
		t.Fatalf("destination recovered version=%d identity=%+v", destinationEntity.Snapshot().Version, destinationEntity.Identity())
	}
	if _, err := destinationEntity.RequestTransition(ctx, TransitionRequest{
		ID: "destination-write-after-crash-recovery",
		ActorID: "owner",
		Capability: "write",
		ExpectedVersion: 1,
		Operation: setValue("status", "continued-by-destination"),
	}); err != nil {
		t.Fatalf("destination could not mutate after validated recovery: %v", err)
	}

	// The former source key cannot reactivate the old NodeID after handoff.
	sourceProtocol, err := NewHTTPRemoteCustodyProtocol(HTTPRemoteCustodyProtocolConfig{
		SourceNodeID: sourceNode,
		SourcePrivateKey: sourcePrivate,
		DestinationKeys: map[NodeID]ed25519.PublicKey{
			sourceNode: sourcePublic,
			destinationNode: destinationPublic,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	staleStore, err := OpenFileStore(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	defer staleStore.Close()
	if _, err := RecoverEntity(ctx, Config{
		Identity: Identity{RootCID: root, NodeID: sourceNode, PeerID: "peer:stale-source"},
		Authenticator: &testAuthenticator{},
		Persister: staleStore,
		Replicator: &testReplicator{},
		CustodyProtocol: sourceProtocol,
	}, staleStore); !errors.Is(err, ErrIdentityMismatch) {
		t.Fatalf("dead source reactivated as custodian after handoff: %v", err)
	}
}
