package per

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

type nodeBoundCustodyProtocol struct {
	*testCustodyProtocol
	node NodeID
}

func (p *nodeBoundCustodyProtocol) VerifyLocalCustodian(node NodeID) error {
	if node != p.node {
		return ErrCustodyIdentityMismatch
	}
	return nil
}

type failCustodyReplicationAfterPersist struct{}

func (failCustodyReplicationAfterPersist) Replicate(_ context.Context, record Record) error {
	if !record.Genesis {
		return errors.New("injected crash window: source stopped after local persistence")
	}
	return nil
}

type custodyCrashRelay struct {
	records []Record
}

func (r *custodyCrashRelay) Replicate(context.Context, Record) error { return nil }
func (r *custodyCrashRelay) Reconcile(_ context.Context, records []Record) error {
	r.records = append([]Record(nil), records...)
	return nil
}
func (r *custodyCrashRelay) DurableReconciliation() {}

func TestCustodySourceRestartAfterLocalPersistRecoversOnlyAsReadOnlyRelay(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "source-crash.journal")
	store, err := OpenFileStore(path)
	if err != nil { t.Fatal(err) }
	protocol := &nodeBoundCustodyProtocol{testCustodyProtocol: &testCustodyProtocol{}, node: "node:source"}
	config := Config{
		Identity: Identity{RootCID: "root:source-crash", NodeID: "node:source", PeerID: "peer:source-before-crash"},
		Authority: NewAuthority("owner", map[string][]string{"owner": {CustodyTransferCapability}}),
		Initial: map[string]string{"state": "ready"},
		Authenticator: &testAuthenticator{}, Persister: store,
		Replicator: failCustodyReplicationAfterPersist{}, CustodyProtocol: protocol,
	}
	entity, err := NewEntity(config)
	if err != nil { t.Fatal(err) }
	request := TransitionRequest{
		ID: "source-crash-handoff", ActorID: "owner", Capability: CustodyTransferCapability,
		ExpectedVersion: 0, Operation: TransferCustody{ToNodeID: "node:destination"},
	}
	if _, err := entity.RequestTransition(ctx, request); err == nil {
		t.Fatal("expected injected replication failure after durable local transition")
	}
	records, err := store.Load(ctx, config.Identity.RootCID)
	if err != nil { t.Fatal(err) }
	if len(records) != 2 || records[1].Evidence.Custody == nil || records[1].Identity.NodeID != "node:destination" {
		t.Fatalf("durable transfer record missing after injected source failure: %#v", records)
	}
	if err := store.Close(); err != nil { t.Fatal(err) }

	// A new process cannot reclaim the old NodeID. It may only replay the durable
	// journal through a DurableReconciler so the destination can receive the handoff.
	restarted, err := OpenFileStore(path)
	if err != nil { t.Fatal(err) }
	defer restarted.Close()
	relay := &custodyCrashRelay{}
	config.Identity.NodeID = "node:destination"
	config.Identity.PeerID = "peer:source-restarted"
	config.Persister = restarted
	config.Replicator = relay
	config.AllowCustodyRelay = true
	recovered, err := RecoverEntity(ctx, config, restarted)
	if err != nil { t.Fatalf("recover crashed source as relay: %v", err) }
	if len(relay.records) != 2 || relay.records[1].Evidence.TransitionID != request.ID {
		t.Fatalf("relay did not reconcile complete durable history: %#v", relay.records)
	}
	if _, err := recovered.RequestTransition(ctx, TransitionRequest{
		ID: "stale-source-write", ActorID: "owner", Capability: CustodyTransferCapability,
		ExpectedVersion: 1, Operation: TransferCustody{ToNodeID: "node:third"},
	}); !errors.Is(err, ErrCustodyRelinquished) {
		t.Fatalf("restarted source relay was allowed to mutate entity: %v", err)
	}
}

func TestPendingCustodyReservationSurvivesDestinationRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "destination-reservations.jsonl")
	offer := CustodyOffer{
		RootCID: "root:pending-reservation",
		FromNodeID: "node:source",
		ToNodeID: "node:destination",
		TransitionID: "pending-handoff",
		ExpectedVersion: 7,
		PreviousEvidenceHash: "previous-evidence",
		StateHash: "state-digest",
		AuthorityHash: "authority-digest",
		Challenge: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}
	registry, err := OpenFileCustodyReservations(path)
	if err != nil { t.Fatal(err) }
	if err := registry.Reserve(ctx, offer); err != nil { t.Fatal(err) }
	if err := registry.Close(); err != nil { t.Fatal(err) }

	// The destination restarts before the source has delivered the transfer record.
	restarted, err := OpenFileCustodyReservations(path)
	if err != nil { t.Fatal(err) }
	if err := restarted.Verify(ctx, offer); err != nil {
		t.Fatalf("pending reservation was not restored after destination restart: %v", err)
	}
	if err := restarted.Reserve(ctx, offer); err != nil {
		t.Fatalf("retry of the exact offer was not idempotent after restart: %v", err)
	}
	if err := restarted.Complete(ctx, offer); err != nil { t.Fatal(err) }
	if err := restarted.Close(); err != nil { t.Fatal(err) }

	completed, err := OpenFileCustodyReservations(path)
	if err != nil { t.Fatal(err) }
	defer completed.Close()
	if err := completed.Verify(ctx, offer); !errors.Is(err, ErrCustodyReservationConflict) {
		t.Fatalf("completed reservation became active after another restart: %v", err)
	}
	if err := completed.Complete(ctx, offer); err != nil {
		t.Fatalf("repeated completion should be idempotent: %v", err)
	}
}

func TestHistoricalCustodyOfferCannotBeReplayedAfterLaterCustodyTransfer(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "multi-handoff.journal")
	store, err := OpenFileStore(path)
	if err != nil { t.Fatal(err) }
	defer store.Close()

	destinationPub, destinationPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	thirdPub, thirdPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }

	baseProtocol := &testCustodyProtocol{}
	config := Config{
		Identity: Identity{RootCID: "root:multi-handoff", NodeID: "node:source", PeerID: "peer:source"},
		Authority: NewAuthority("owner", map[string][]string{"owner": {CustodyTransferCapability}}),
		Initial: map[string]string{"state": "ready"},
		Authenticator: &testAuthenticator{}, Persister: store, Replicator: &testReplicator{},
		CustodyProtocol: &nodeBoundCustodyProtocol{testCustodyProtocol: baseProtocol, node: "node:source"},
	}
	entity, err := NewEntity(config)
	if err != nil { t.Fatal(err) }
	first, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "handoff-source-destination", ActorID: "owner", Capability: CustodyTransferCapability,
		ExpectedVersion: 0, Operation: TransferCustody{ToNodeID: "node:destination"},
	})
	if err != nil { t.Fatal(err) }
	if first.Custody == nil { t.Fatal("first handoff has no custody evidence") }

	config.Identity.NodeID = "node:destination"
	config.Identity.PeerID = "peer:destination"
	config.CustodyProtocol = &nodeBoundCustodyProtocol{testCustodyProtocol: baseProtocol, node: "node:destination"}
	entity, err = RecoverEntity(ctx, config, store)
	if err != nil { t.Fatal(err) }
	second, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "handoff-destination-third", ActorID: "owner", Capability: CustodyTransferCapability,
		ExpectedVersion: 1, Operation: TransferCustody{ToNodeID: "node:third"},
	})
	if err != nil { t.Fatal(err) }
	if second.Custody == nil { t.Fatal("second handoff has no custody evidence") }

	config.Identity.NodeID = "node:third"
	config.Identity.PeerID = "peer:third"
	config.CustodyProtocol = &nodeBoundCustodyProtocol{testCustodyProtocol: baseProtocol, node: "node:third"}
	entity, err = RecoverEntity(ctx, config, store)
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "handoff-third-fourth", ActorID: "owner", Capability: CustodyTransferCapability,
		ExpectedVersion: 2, Operation: TransferCustody{ToNodeID: "node:fourth"},
	}); err != nil { t.Fatal(err) }

	reservations, err := OpenFileCustodyReservations(filepath.Join(t.TempDir(), "replay-reservations.jsonl"))
	if err != nil { t.Fatal(err) }
	defer reservations.Close()
	receiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store: store,
		TrustedNodeKeys: map[NodeID]ed25519.PublicKey{
			"node:destination": destinationPub,
			"node:third": thirdPub,
		},
		CustodyProtocol: baseProtocol,
		NodeID: "node:third", PrivateKey: thirdPriv, Reservations: reservations,
	})
	if err != nil { t.Fatal(err) }
	server := httptest.NewServer(receiver)
	defer server.Close()

	// Re-submit the signed offer that originally transferred custody to node:third.
	// The entity has since moved to node:fourth; the historical offer must not reactivate it.
	payload := custodyRequestPayload{Version: custodyProtocolVersion, SignerNodeID: "node:destination", Offer: second.Custody.Offer}
	canonical, err := json.Marshal(payload)
	if err != nil { t.Fatal(err) }
	body, err := json.Marshal(signedCustodyRequest{
		custodyRequestPayload: payload,
		Signature: ed25519.Sign(destinationPriv, canonical),
	})
	if err != nil { t.Fatal(err) }
	response, err := http.Post(server.URL+CustodyAcceptanceHTTPPath, "application/json", bytes.NewReader(body))
	if err != nil { t.Fatal(err) }
	defer response.Body.Close()
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("historical offer replay returned HTTP %d, want conflict", response.StatusCode)
	}
	if err := reservations.Verify(ctx, second.Custody.Offer); !errors.Is(err, ErrCustodyReservationConflict) {
		t.Fatalf("historical offer replay created an active reservation: %v", err)
	}
}
