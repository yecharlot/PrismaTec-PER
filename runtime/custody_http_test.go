package per

import (
	"sync"
	"bytes"
	"net/http"
	"context"
	"encoding/json"
	"net/http/httptest"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"path/filepath"
	"testing"
)

type pinnedCustodyVerifier struct { keys map[NodeID]ed25519.PublicKey }
func (v *pinnedCustodyVerifier) RequestAcceptance(context.Context,CustodyOffer)(CustodyAcceptance,error) {
	return CustodyAcceptance{},errors.New("verifier does not request custody")
}
func (v *pinnedCustodyVerifier) VerifyAcceptance(_ context.Context,offer CustodyOffer,acceptance CustodyAcceptance) error {
	key,ok:=v.keys[offer.ToNodeID]
	if !ok || acceptance.Offer!=offer || len(acceptance.Proof)!=ed25519.SignatureSize { return ErrInvalidCustodyAcceptance }
	payload,err:=json.Marshal(custodyAcceptancePayload{Version:custodyProtocolVersion,Offer:offer})
	if err!=nil { return err }
	if !ed25519.Verify(key,payload,acceptance.Proof) { return ErrInvalidCustodyAcceptance }
	return nil
}

func TestRemoteEd25519CustodyHandoffAndPersistentFencing(t *testing.T) {
	ctx:=context.Background()
	sourcePub,sourcePriv,err:=ed25519.GenerateKey(rand.Reader); if err!=nil { t.Fatal(err) }
	destinationPub,destinationPriv,err:=ed25519.GenerateKey(rand.Reader); if err!=nil { t.Fatal(err) }
	sourceStore,err:=OpenFileStore(filepath.Join(t.TempDir(),"source.jsonl")); if err!=nil { t.Fatal(err) }
	defer sourceStore.Close()
	config:=Config{
		Identity:Identity{RootCID:"root:remote-custody",NodeID:"node:source",PeerID:"peer:source"},
		Authority:NewAuthority("owner",map[string][]string{"owner":{CustodyTransferCapability},"worker":{"write"}}),
		Initial:map[string]string{"state":"ready"},Authenticator:&testAuthenticator{},
		Persister:sourceStore,Replicator:&testReplicator{},
	}
	entity,err:=NewEntity(config); if err!=nil { t.Fatal(err) }
	if _,err:=entity.RequestTransition(ctx,validRequest("before-handoff",0,setValue("state","prepared"))); err!=nil { t.Fatal(err) }
	prefix,err:=sourceStore.Load(ctx,"root:remote-custody"); if err!=nil { t.Fatal(err) }

	destinationStore,err:=OpenFileStore(filepath.Join(t.TempDir(),"destination.jsonl")); if err!=nil { t.Fatal(err) }
	defer destinationStore.Close()
	for _,record:=range prefix { if err:=destinationStore.Persist(ctx,record); err!=nil { t.Fatal(err) } }
	reservationPath:=filepath.Join(t.TempDir(),"custody-reservations.jsonl")
	reservations,err:=OpenFileCustodyReservations(reservationPath); if err!=nil { t.Fatal(err) }
	defer reservations.Close()
	completion := &failOnceCustodyCompletion{CustodyReservationStore: reservations}
	verifier:=&pinnedCustodyVerifier{keys:map[NodeID]ed25519.PublicKey{"node:destination":destinationPub}}
	if _,err:=NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store:destinationStore,TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:source":sourcePub,"node:destination":destinationPub},
		NodeID:"node:destination",PrivateKey:sourcePriv,Reservations:reservations,
	}); err==nil { t.Fatal("receiver accepted a private key that does not belong to its NodeID") }
	receiver,err:=NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store:destinationStore,TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:source":sourcePub,"node:destination":destinationPub},
		CustodyProtocol:verifier,NodeID:"node:destination",PrivateKey:destinationPriv,Reservations:reservations,
	})
	if err!=nil { t.Fatal(err) }
	server:=httptest.NewServer(receiver); defer server.Close()

	protocol,err:=NewHTTPRemoteCustodyProtocol(HTTPRemoteCustodyProtocolConfig{
		SourceNodeID:"node:source",SourcePrivateKey:sourcePriv,
		DestinationEndpoints:map[NodeID]string{"node:destination":server.URL},
		DestinationKeys:map[NodeID]ed25519.PublicKey{"node:source":sourcePub,"node:destination":destinationPub},
		AllowInsecureHTTP:true,
	})
	if err!=nil { t.Fatal(err) }
	replicator,err:=NewHTTPReplicator(HTTPReplicatorConfig{
		Endpoint:server.URL+ReplicationHTTPPath,SignerNodeID:"node:source",PrivateKey:sourcePriv,AllowInsecureHTTP:true,
	})
	if err!=nil { t.Fatal(err) }
	entity.custodyProtocol=protocol
	entity.replicator=replicator
	handoff := TransitionRequest{
		ID:"remote-custody-handoff",ActorID:"owner",Capability:CustodyTransferCapability,
		ExpectedVersion:1,Operation:TransferCustody{ToNodeID:"node:destination"},
	}
	if _,err:=entity.RequestTransition(ctx,handoff); err==nil {
		t.Fatal("expected injected destination completion failure")
	}
	if entity.Identity().NodeID!="node:source" || entity.Snapshot().Version!=1 {
		t.Fatal("source committed custody before destination acknowledged completion")
	}
	if _,err:=entity.RequestTransition(ctx,validRequest("must-not-overtake-pending-handoff",1,setValue("state","illegal"))); !errors.Is(err,ErrPendingTransition) {
		t.Fatalf("pending handoff allowed another transition: %v",err)
	}
	evidence,err:=entity.RequestTransition(ctx,handoff)
	if err!=nil { t.Fatalf("retry remote custody handoff after lost completion acknowledgement: %v",err) }
	if evidence.Custody==nil || len(evidence.Custody.Proof)!=ed25519.SignatureSize { t.Fatal("missing Ed25519 destination proof") }
	if entity.Identity().NodeID!="node:destination" { t.Fatal("source did not commit destination NodeID") }
	if _,err:=entity.RequestTransition(ctx,validRequest("old-node-must-stop",2,setValue("state","illegal"))); !errors.Is(err,ErrCustodyRelinquished) {
		t.Fatalf("old source process remained writable: %v",err)
	}
	received,err:=destinationStore.Load(ctx,"root:remote-custody")
	if err!=nil || len(received)!=3 || received[2].Evidence.Custody==nil { t.Fatalf("destination history len=%d err=%v",len(received),err) }
	if err:=reservations.Verify(ctx,evidence.Custody.Offer); !errors.Is(err,ErrCustodyReservationConflict) {
		t.Fatalf("completed reservation remained pending: %v",err)
	}

	// The reservation survives process restart and rejects a competing offer for this RootCID.
	if err:=reservations.Close(); err!=nil { t.Fatal(err) }
	reopened,err:=OpenFileCustodyReservations(reservationPath)
	if err!=nil { t.Fatal(err) }
	defer reopened.Close()
	if err:=reopened.Verify(ctx,evidence.Custody.Offer); !errors.Is(err,ErrCustodyReservationConflict) {
		t.Fatalf("completed reservation was not restored after restart: %v",err)
	}
	competing:=evidence.Custody.Offer
	competing.FromNodeID="node:destination"
	competing.ToNodeID="node:third"
	competing.ExpectedVersion=2
	competing.TransitionID="destination-to-third"
	competing.Challenge="ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	if err:=reopened.Reserve(ctx,competing); err!=nil {
		t.Fatalf("next legitimate custodian could not reserve handoff: %v",err)
	}
	if err:=reopened.Verify(ctx,competing); err!=nil { t.Fatalf("next reservation not active: %v",err) }

	config.Identity.NodeID="node:destination"
	config.Identity.PeerID="peer:destination-process"
	config.Persister=destinationStore
	config.Replicator=&testReplicator{}
	// A source process cannot impersonate the destination by changing Config.NodeID.
	config.CustodyProtocol=protocol
	if _,err:=RecoverEntity(ctx,config,destinationStore); !errors.Is(err,ErrCustodyIdentityMismatch) {
		t.Fatalf("source key activated destination NodeID: %v",err)
	}
	destinationProtocol,err:=NewHTTPRemoteCustodyProtocol(HTTPRemoteCustodyProtocolConfig{
		SourceNodeID:"node:destination",SourcePrivateKey:destinationPriv,
		DestinationKeys:map[NodeID]ed25519.PublicKey{"node:destination":destinationPub},
	})
	if err!=nil { t.Fatal(err) }
	config.CustodyProtocol=destinationProtocol
	recovered,err:=RecoverEntity(ctx,config,destinationStore)
	if err!=nil { t.Fatalf("recover destination after remote handoff: %v",err) }
	if recovered.Identity().NodeID!="node:destination" || recovered.Snapshot().Version!=2 {
		t.Fatalf("destination recovered identity=%+v version=%d",recovered.Identity(),recovered.Snapshot().Version)
	}
	if _,err:=recovered.RequestTransition(ctx,validRequest("destination-continues",2,setValue("state","continued"))); err!=nil {
		t.Fatalf("destination could not continue after handoff: %v",err)
	}
	if _,err:=RecoverEntity(ctx,Config{
		Identity:Identity{RootCID:"root:remote-custody",NodeID:"node:source",PeerID:"peer:stale-source"},
		Authenticator:&testAuthenticator{},Persister:sourceStore,Replicator:&testReplicator{},
		CustodyProtocol:protocol,
	},sourceStore); !errors.Is(err,ErrIdentityMismatch) {
		t.Fatalf("old source recovered as custodian after handoff: %v",err)
	}

	// The outgoing process may restart only as a read-only relay to flush its durable outbox.
	relay:=&recordingCustodyRelay{}
	relayEntity,err:=RecoverEntity(ctx,Config{
		Identity:Identity{RootCID:"root:remote-custody",NodeID:"node:destination",PeerID:"peer:source-relay"},
		Authenticator:&testAuthenticator{},Persister:sourceStore,Replicator:relay,
		CustodyProtocol:protocol,AllowCustodyRelay:true,
	},sourceStore)
	if err!=nil { t.Fatalf("recover source as read-only relay: %v",err) }
	if len(relay.records)!=3 { t.Fatalf("relay reconciled %d records, want full history",len(relay.records)) }
	if _,err:=relayEntity.RequestTransition(ctx,validRequest("relay-must-not-mutate",2,setValue("state","illegal"))); !errors.Is(err,ErrCustodyRelinquished) {
		t.Fatalf("read-only relay mutated entity: %v",err)
	}
}

type recordingCustodyRelay struct { records []Record }
func (r *recordingCustodyRelay) Replicate(context.Context,Record) error { return nil }
func (r *recordingCustodyRelay) Reconcile(_ context.Context,records []Record) error {
	r.records=append([]Record(nil),records...)
	return nil
}

func (r *recordingCustodyRelay) DurableReconciliation() {}

func TestCustodyAcceptanceRejectsTransitionIDAlreadyInHistory(t *testing.T) {
	ctx := context.Background()
	sourcePub, sourcePriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	destinationPub, destinationPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }

	sourceStore, err := OpenFileStore(filepath.Join(t.TempDir(), "source.jsonl"))
	if err != nil { t.Fatal(err) }
	defer sourceStore.Close()
	_, err = NewEntity(Config{
		Identity: Identity{RootCID: "root:reused-custody-transition", NodeID: "node:source", PeerID: "peer:source"},
		Authority: NewAuthority("owner", map[string][]string{"owner": {CustodyTransferCapability}}),
		Initial: map[string]string{"state": "ready"},
		Authenticator: &testAuthenticator{}, Persister: sourceStore, Replicator: &testReplicator{},
	})
	if err != nil { t.Fatal(err) }
	history, err := sourceStore.Load(ctx, "root:reused-custody-transition")
	if err != nil || len(history) != 1 { t.Fatalf("load genesis history: len=%d err=%v", len(history), err) }

	destinationStore, err := OpenFileStore(filepath.Join(t.TempDir(), "destination.jsonl"))
	if err != nil { t.Fatal(err) }
	defer destinationStore.Close()
	if err := destinationStore.Persist(ctx, history[0]); err != nil { t.Fatal(err) }
	reservations, err := OpenFileCustodyReservations(filepath.Join(t.TempDir(), "reservations.jsonl"))
	if err != nil { t.Fatal(err) }
	defer reservations.Close()
	receiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store: destinationStore,
		TrustedNodeKeys: map[NodeID]ed25519.PublicKey{"node:source": sourcePub, "node:destination": destinationPub},
		CustodyProtocol: &pinnedCustodyVerifier{keys: map[NodeID]ed25519.PublicKey{"node:destination": destinationPub}},
		NodeID: "node:destination", PrivateKey: destinationPriv, Reservations: reservations,
	})
	if err != nil { t.Fatal(err) }
	server := httptest.NewServer(receiver)
	defer server.Close()

	stateDigest, err := stateHash(history[0].Snapshot)
	if err != nil { t.Fatal(err) }
	authority, err := authorityFromSnapshot(history[0].Authority)
	if err != nil { t.Fatal(err) }
	authorityDigest, err := authority.digest()
	if err != nil { t.Fatal(err) }
	offer := CustodyOffer{
		RootCID: history[0].Identity.RootCID, FromNodeID: "node:source", ToNodeID: "node:destination",
		TransitionID: "GENESIS", ExpectedVersion: 0, PreviousEvidenceHash: history[0].Evidence.Hash,
		StateHash: stateDigest, AuthorityHash: authorityDigest,
		Challenge: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}
	payload := custodyRequestPayload{Version: custodyProtocolVersion, SignerNodeID: "node:source", Offer: offer}
	canonical, err := json.Marshal(payload)
	if err != nil { t.Fatal(err) }
	requestBody, err := json.Marshal(signedCustodyRequest{custodyRequestPayload: payload, Signature: ed25519.Sign(sourcePriv, canonical)})
	if err != nil { t.Fatal(err) }
	response, err := http.Post(server.URL+CustodyAcceptanceHTTPPath, "application/json", bytes.NewReader(requestBody))
	if err != nil { t.Fatal(err) }
	defer response.Body.Close()
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusConflict)
	}
	if err := reservations.Verify(ctx, offer); !errors.Is(err, ErrCustodyReservationConflict) {
		t.Fatalf("reused historical ID consumed a reservation: %v", err)
	}
}

type failOnceCustodyCompletion struct {
	CustodyReservationStore
	mu sync.Mutex
	failed bool
}

func (s *failOnceCustodyCompletion) Complete(ctx context.Context, offer CustodyOffer) error {
	s.mu.Lock()
	if !s.failed {
		s.failed = true
		s.mu.Unlock()
		return errors.New("injected custody reservation completion failure")
	}
	s.mu.Unlock()
	return s.CustodyReservationStore.Complete(ctx, offer)
}
