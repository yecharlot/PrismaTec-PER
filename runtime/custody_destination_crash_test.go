package per

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const destinationCrashHelperEnv = "PRISMATEC_PER_DESTINATION_CRASH_HELPER"

type exitDuringReservationCompletion struct {
	CustodyReservationStore
}

func (exitDuringReservationCompletion) Complete(context.Context, CustodyOffer) error {
	// The receiver calls Complete only after the handoff record has been fsynced.
	// Exit without cleanup to model destination process death in that exact window.
	os.Exit(87)
	return nil
}

// TestDestinationCustodyCrashServerHelper is a subprocess entry point used by
// TestDestinationCrashAfterHandoffPersistRecoversIdempotently.
func TestDestinationCustodyCrashServerHelper(t *testing.T) {
	if os.Getenv(destinationCrashHelperEnv) != "1" {
		t.Skip("subprocess helper")
	}
	certPEM, err := base64.StdEncoding.DecodeString(os.Getenv("PRISMATEC_PER_TLS_CERT"))
	if err != nil {
		t.Fatal(err)
	}
	keyPEM, err := base64.StdEncoding.DecodeString(os.Getenv("PRISMATEC_PER_TLS_KEY"))
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	sourcePublicBytes, err := base64.StdEncoding.DecodeString(os.Getenv("PRISMATEC_PER_SOURCE_PUBLIC"))
	if err != nil {
		t.Fatal(err)
	}
	destinationPrivateBytes, err := base64.StdEncoding.DecodeString(os.Getenv("PRISMATEC_PER_DESTINATION_PRIVATE"))
	if err != nil {
		t.Fatal(err)
	}
	destinationPublicBytes, err := base64.StdEncoding.DecodeString(os.Getenv("PRISMATEC_PER_DESTINATION_PUBLIC"))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(os.Stderr, "destination helper: opening durable stores")
	store, err := OpenFileStore(os.Getenv("PRISMATEC_PER_DESTINATION_JOURNAL"))
	if err != nil {
		t.Fatal(err)
	}
	reservations, err := OpenFileCustodyReservations(os.Getenv("PRISMATEC_PER_DESTINATION_RESERVATIONS"))
	if err != nil {
		t.Fatal(err)
	}
	sourceNode := NodeID("node:destination-crash-source")
	destinationNode := NodeID("node:destination-crash-target")
	sourcePublic := ed25519.PublicKey(sourcePublicBytes)
	destinationPrivate := ed25519.PrivateKey(destinationPrivateBytes)
	destinationPublic := ed25519.PublicKey(destinationPublicBytes)
	receiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store: store,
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
	var reservationStore CustodyReservationStore = reservations
	if os.Getenv("PRISMATEC_PER_CRASH_ON_COMPLETE") == "1" {
		reservationStore = exitDuringReservationCompletion{CustodyReservationStore: reservations}
		receiver, err = NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
			Store: store,
			TrustedNodeKeys: map[NodeID]ed25519.PublicKey{
				sourceNode: sourcePublic,
				destinationNode: destinationPublic,
			},
			CustodyProtocol: &pinnedCustodyVerifier{keys: map[NodeID]ed25519.PublicKey{
				destinationNode: destinationPublic,
			}},
			NodeID: destinationNode,
			PrivateKey: destinationPrivate,
			Reservations: reservationStore,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	fmt.Fprintln(os.Stderr, "destination helper: receiver configured")
	listener, err := net.Listen("tcp", os.Getenv("PRISMATEC_PER_DESTINATION_LISTEN"))
	if err != nil {
		t.Fatal(err)
	}
	readyPath := os.Getenv("PRISMATEC_PER_DESTINATION_READY")
	if err := os.WriteFile(readyPath, []byte("ready"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(os.Stderr, "destination helper: request", r.URL.Path)
		receiver.ServeHTTP(w, r)
	}), ReadHeaderTimeout: 3 * time.Second}
	tlsListener := tls.NewListener(listener, &tls.Config{
		Certificates: []tls.Certificate{certificate},
		MinVersion: tls.VersionTLS12,
	})
	if err := server.Serve(tlsListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		t.Fatal(err)
	}
}

func TestDestinationCrashAfterHandoffPersistRecoversIdempotently(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()

	sourceNode := NodeID("node:destination-crash-source")
	destinationNode := NodeID("node:destination-crash-target")
	root := RootCID("root:destination-crash-window")
	sourcePublic, sourcePrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	destinationPublic, destinationPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	// Generate a trusted loopback TLS certificate and export its test key pair
	// to the destination subprocess. The source trusts only this certificate.
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	certificate := tlsServer.Certificate()
	privateKeyPEMBytes, err := x509.MarshalPKCS8PrivateKey(tlsServer.TLS.Certificates[0].PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Raw})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateKeyPEMBytes})
	tlsServer.Close()
	roots := x509.NewCertPool()
	roots.AddCert(certificate)
	tlsClient := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
	}}

	dir := t.TempDir()
	sourcePath := filepath.Join(dir, "source.journal")
	destinationPath := filepath.Join(dir, "destination.journal")
	reservationsPath := filepath.Join(dir, "destination-reservations.journal")
	sourceStore, err := OpenFileStore(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	defer sourceStore.Close()
	entity, err := NewEntity(Config{
		Identity: Identity{RootCID: root, NodeID: sourceNode, PeerID: "peer:destination-crash-source"},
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
		t.Fatalf("source genesis records=%d err=%v", len(genesis), err)
	}
	destinationStore, err := OpenFileStore(destinationPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := destinationStore.Persist(ctx, genesis[0]); err != nil {
		t.Fatal(err)
	}
	if err := destinationStore.Close(); err != nil {
		t.Fatal(err)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listenAddress := listener.Addr().String()
	listener.Close()
	endpoint := "https://" + listenAddress

	startDestination := func(crash bool, readyPath string) *exec.Cmd {
		t.Helper()
		command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDestinationCustodyCrashServerHelper$")
		command.Env = append(os.Environ(),
			destinationCrashHelperEnv+"=1",
			"PRISMATEC_PER_DESTINATION_JOURNAL="+destinationPath,
			"PRISMATEC_PER_DESTINATION_RESERVATIONS="+reservationsPath,
			"PRISMATEC_PER_DESTINATION_LISTEN="+listenAddress,
			"PRISMATEC_PER_DESTINATION_READY="+readyPath,
			"PRISMATEC_PER_TLS_CERT="+base64.StdEncoding.EncodeToString(certPEM),
			"PRISMATEC_PER_TLS_KEY="+base64.StdEncoding.EncodeToString(keyPEM),
			"PRISMATEC_PER_SOURCE_PUBLIC="+base64.StdEncoding.EncodeToString(sourcePublic),
			"PRISMATEC_PER_DESTINATION_PRIVATE="+base64.StdEncoding.EncodeToString(destinationPrivate),
			"PRISMATEC_PER_DESTINATION_PUBLIC="+base64.StdEncoding.EncodeToString(destinationPublic),
			fmt.Sprintf("PRISMATEC_PER_CRASH_ON_COMPLETE=%t", crash),
		)
		// The helper accepts only "1" as true.
		if crash {
			command.Env[len(command.Env)-1] = "PRISMATEC_PER_CRASH_ON_COMPLETE=1"
		} else {
			command.Env[len(command.Env)-1] = "PRISMATEC_PER_CRASH_ON_COMPLETE=0"
		}
		command.Stdout = os.Stdout
		command.Stderr = os.Stderr
		if err := command.Start(); err != nil {
			t.Fatalf("start destination process: %v", err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(readyPath); err == nil {
				return command
			}
			if command.ProcessState != nil && command.ProcessState.Exited() {
				t.Fatalf("destination process exited before readiness")
			}
			time.Sleep(10 * time.Millisecond)
		}
		_ = command.Process.Kill()
		_, _ = command.Process.Wait()
		t.Fatalf("destination process did not become ready")
		return nil
	}
	stopDestination := func(command *exec.Cmd) {
		t.Helper()
		if command == nil || command.Process == nil || command.ProcessState != nil {
			return
		}
		_ = command.Process.Kill()
		_, _ = command.Process.Wait()
	}

	firstReady := filepath.Join(dir, "destination-first.ready")
	first := startDestination(true, firstReady)
	defer stopDestination(first)

	custodyProtocol, err := NewHTTPRemoteCustodyProtocol(HTTPRemoteCustodyProtocolConfig{
		SourceNodeID: sourceNode,
		SourcePrivateKey: sourcePrivate,
		DestinationEndpoints: map[NodeID]string{destinationNode: endpoint},
		DestinationKeys: map[NodeID]ed25519.PublicKey{
			sourceNode: sourcePublic,
			destinationNode: destinationPublic,
		},
		Client: tlsClient,
	})
	if err != nil {
		t.Fatal(err)
	}
	replicator, err := NewHTTPReplicator(HTTPReplicatorConfig{
		Endpoint: endpoint + ReplicationHTTPPath,
		SignerNodeID: sourceNode,
		PrivateKey: sourcePrivate,
		Client: tlsClient,
	})
	if err != nil {
		t.Fatal(err)
	}
	entity.custodyProtocol = custodyProtocol
	entity.replicator = replicator
	request := TransitionRequest{
		ID: "handoff-destination-crash-after-persist",
		ActorID: "owner",
		Capability: CustodyTransferCapability,
		ExpectedVersion: 0,
		Operation: TransferCustody{ToNodeID: destinationNode},
	}
	t.Log("source: requesting remote custody acceptance and replication")
	if _, err := entity.RequestTransition(ctx, request); err == nil {
		t.Fatal("expected destination process to die before acknowledging reservation completion")
	}
	t.Log("source: transition returned after destination failure")
	var childExit *exec.ExitError
	if err := first.Wait(); !errors.As(err, &childExit) || childExit.ExitCode() != 87 {
		t.Fatalf("destination subprocess exit=%v; want deliberate exit 87 after durable record append", err)
	}

	sourceHistory, err := sourceStore.Load(ctx, root)
	if err != nil || len(sourceHistory) != 2 {
		t.Fatalf("source durable history records=%d err=%v; want genesis + pending handoff", len(sourceHistory), err)
	}
	handoff := sourceHistory[1]
	if entity.Identity().NodeID != sourceNode || entity.Snapshot().Version != 0 {
		t.Fatal("source committed custody despite destination process dying before acknowledgement")
	}
	if _, err := entity.RequestTransition(ctx, validRequest("must-not-overtake-destination-crash", 0, setValue("status", "illegal"))); !errors.Is(err, ErrPendingTransition) {
		t.Fatalf("pending handoff did not block a competing mutation: %v", err)
	}

	// Reopen destination durable state after its abrupt process death. The record
	// must already exist, while the reservation completion event must not.
	destinationStore, err = OpenFileStore(destinationPath)
	if err != nil {
		t.Fatalf("reopen destination journal after crash: %v", err)
	}
	destinationHistory, err := destinationStore.Load(ctx, root)
	if err != nil || len(destinationHistory) != 2 || !recordsEqual(destinationHistory[1], handoff) {
		t.Fatalf("destination durable handoff records=%d err=%v", len(destinationHistory), err)
	}
	reservations, err := OpenFileCustodyReservations(reservationsPath)
	if err != nil {
		t.Fatalf("reopen destination reservation registry after crash: %v", err)
	}
	offer := handoff.Evidence.Custody.Offer
	if err := reservations.Verify(ctx, offer); err != nil {
		t.Fatalf("reservation should remain pending after crash between append and Complete: %v", err)
	}
	if err := destinationStore.Close(); err != nil {
		t.Fatal(err)
	}
	if err := reservations.Close(); err != nil {
		t.Fatal(err)
	}

	// Restart the destination normally. Retrying the exact signed handoff must
	// hit the receiver's duplicate-record path, complete the reservation, and
	// acknowledge the source without appending a second copy.
	secondReady := filepath.Join(dir, "destination-second.ready")
	second := startDestination(false, secondReady)
	defer stopDestination(second)
	if _, err := entity.RequestTransition(ctx, request); err != nil {
		t.Fatalf("retry pending source transition after destination restart: %v", err)
	}
	if entity.Identity().NodeID != destinationNode || entity.Snapshot().Version != 1 {
		t.Fatal("source did not commit after restarted destination acknowledged exact handoff")
	}
	if _, err := entity.RequestTransition(ctx, validRequest("old-custodian-write-after-retry", 1, setValue("status", "illegal"))); !errors.Is(err, ErrCustodyRelinquished) {
		t.Fatalf("source remained writable after successful custody retry: %v", err)
	}
	stopDestination(second)

	// A second independent reopen confirms the record and completed reservation
	// survive the destination's own subsequent process termination.
	destinationStore, err = OpenFileStore(destinationPath)
	if err != nil {
		t.Fatal(err)
	}
	defer destinationStore.Close()
	destinationHistory, err = destinationStore.Load(ctx, root)
	if err != nil || len(destinationHistory) != 2 || !recordsEqual(destinationHistory[1], handoff) {
		t.Fatalf("destination history after retry records=%d err=%v; duplicate or lost handoff", len(destinationHistory), err)
	}
	reservations, err = OpenFileCustodyReservations(reservationsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reservations.Close()
	if err := reservations.Verify(ctx, offer); !errors.Is(err, ErrCustodyReservationConflict) {
		t.Fatalf("completed reservation did not survive destination restart: %v", err)
	}
}

func TestConcurrentCompetingCustodyOffersOnlyOneReservationWins(t *testing.T) {
	ctx := context.Background()
	sourcePublic, sourcePrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	destinationPublic, destinationPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	root := RootCID("root:concurrent-custody-offers")
	sourceNode := NodeID("node:competing-source")
	destinationNode := NodeID("node:competing-destination")
	sourceStore, err := OpenFileStore(filepath.Join(t.TempDir(), "source.journal"))
	if err != nil {
		t.Fatal(err)
	}
	defer sourceStore.Close()
	_, err = NewEntity(Config{
		Identity: Identity{RootCID: root, NodeID: sourceNode, PeerID: "peer:competing-source"},
		Authority: NewAuthority("owner", map[string][]string{"owner": {CustodyTransferCapability}}),
		Authenticator: &testAuthenticator{},
		Persister: sourceStore,
		Replicator: &testReplicator{},
	})
	if err != nil {
		t.Fatal(err)
	}
	history, err := sourceStore.Load(ctx, root)
	if err != nil || len(history) != 1 {
		t.Fatalf("genesis records=%d err=%v", len(history), err)
	}
	destinationStore, err := OpenFileStore(filepath.Join(t.TempDir(), "destination.journal"))
	if err != nil {
		t.Fatal(err)
	}
	defer destinationStore.Close()
	if err := destinationStore.Persist(ctx, history[0]); err != nil {
		t.Fatal(err)
	}
	reservations, err := OpenFileCustodyReservations(filepath.Join(t.TempDir(), "reservations.journal"))
	if err != nil {
		t.Fatal(err)
	}
	defer reservations.Close()
	receiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store: destinationStore,
		TrustedNodeKeys: map[NodeID]ed25519.PublicKey{
			sourceNode: sourcePublic,
			destinationNode: destinationPublic,
		},
		NodeID: destinationNode,
		PrivateKey: destinationPrivate,
		Reservations: reservations,
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(receiver)
	defer server.Close()
	client := server.Client()

	const contenders = 24
	offers := make([]CustodyOffer, contenders)
	type result struct {
		offer CustodyOffer
		status int
		err error
	}
	results := make(chan result, contenders)
	start := make(chan struct{})
	var group sync.WaitGroup
	for i := 0; i < contenders; i++ {
		offer, err := newCustodyOffer(root, sourceNode, destinationNode,
			fmt.Sprintf("competing-handoff-%02d", i), 0,
			history[0].Evidence.Hash,
			mustStateHash(t, history[0].Snapshot),
			history[0].AuthorityHash)
		if err != nil {
			t.Fatal(err)
		}
		offers[i] = offer
		group.Add(1)
		go func(offer CustodyOffer) {
			defer group.Done()
			<-start
			payload := custodyRequestPayload{Version: custodyProtocolVersion, SignerNodeID: sourceNode, Offer: offer}
			canonical, err := json.Marshal(payload)
			if err != nil {
				results <- result{offer: offer, err: err}
				return
			}
			envelope := signedCustodyRequest{custodyRequestPayload: payload, Signature: ed25519.Sign(sourcePrivate, canonical)}
			body, err := json.Marshal(envelope)
			if err != nil {
				results <- result{offer: offer, err: err}
				return
			}
			request, err := http.NewRequest(http.MethodPost, server.URL+CustodyAcceptanceHTTPPath, bytes.NewReader(body))
			if err != nil {
				results <- result{offer: offer, err: err}
				return
			}
			request.Header.Set("Content-Type", "application/json")
			response, err := client.Do(request)
			if err != nil {
				results <- result{offer: offer, err: err}
				return
			}
			response.Body.Close()
			results <- result{offer: offer, status: response.StatusCode}
		}(offer)
	}
	close(start)
	group.Wait()
	close(results)

	var accepted []CustodyOffer
	var conflicts int
	for item := range results {
		if item.err != nil {
			t.Fatalf("competing custody request failed at transport: %v", item.err)
		}
		switch item.status {
		case http.StatusOK:
			accepted = append(accepted, item.offer)
		case http.StatusConflict:
			conflicts++
		default:
			t.Fatalf("unexpected competing offer status %d", item.status)
		}
	}
	if len(accepted) != 1 || conflicts != contenders-1 {
		t.Fatalf("accepted offers=%d conflicts=%d; want exactly one winner and %d conflicts", len(accepted), conflicts, contenders-1)
	}
	if err := reservations.Verify(ctx, accepted[0]); err != nil {
		t.Fatalf("winning offer was not durably reserved: %v", err)
	}
	for _, loser := range offers {
		if loser == accepted[0] {
			continue
		}
		if err := reservations.Verify(ctx, loser); !errors.Is(err, ErrCustodyReservationConflict) {
			t.Fatalf("losing offer %s unexpectedly verifies: %v", loser.TransitionID, err)
		}
	}
}

// mustStateHash keeps test setup concise while preserving explicit failure behavior.
func mustStateHash(t *testing.T, snapshot Snapshot) string {
	t.Helper()
	digest, err := stateHash(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

