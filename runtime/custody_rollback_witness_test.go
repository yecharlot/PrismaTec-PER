package per

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	libp2pcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestHTTPRollbackWitnessPublishesAndReadsMonotonicCheckpoint(t *testing.T) {
	authorityPublic, authorityPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	witnessPublic, witnessPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	libp2pKey, err := libp2pcrypto.UnmarshalEd25519PublicKey(authorityPublic)
	if err != nil {
		t.Fatal(err)
	}
	authorityPeer, err := peer.IDFromPublicKey(libp2pKey)
	if err != nil {
		t.Fatal(err)
	}

	const serviceID = "test-witness-v1"
	var mu sync.Mutex
	var stored rollbackWitnessCheckpointPayload
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var request rollbackWitnessCheckpoint
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			signingBytes, _ := witnessJSON(request.rollbackWitnessCheckpointPayload)
			if !ed25519.Verify(authorityPublic, signingBytes, request.AuthoritySignature) {
				http.Error(w, "bad authority signature", http.StatusUnauthorized)
				return
			}
			mu.Lock()
			status := "accepted"
			if stored.RootCID != "" {
				if request.Sequence < stored.Sequence || (request.Sequence == stored.Sequence && request.HeadCID != stored.HeadCID) {
					mu.Unlock()
					http.Error(w, "rollback or fork", http.StatusConflict)
					return
				}
				if request.Sequence == stored.Sequence {
					status = "idempotent"
				}
			}
			if request.Sequence > stored.Sequence || stored.RootCID == "" {
				stored = request.rollbackWitnessCheckpointPayload
			}
			mu.Unlock()
			payload := rollbackWitnessReceiptPayload{
				SchemaVersion: rollbackWitnessSchema, ServiceID: serviceID,
				RootCID: request.RootCID, AuthorityPeer: request.AuthorityPeer,
				Sequence: request.Sequence, HeadCID: request.HeadCID,
				Nonce: request.Nonce, Status: status,
			}
			encoded, _ := witnessJSON(payload)
			receipt := rollbackWitnessReceipt{
				rollbackWitnessReceiptPayload: payload,
				WitnessSignature:              ed25519.Sign(witnessPrivate, encoded),
			}
			_ = json.NewEncoder(w).Encode(receipt)
		case http.MethodGet:
			nonce, err := base64.StdEncoding.DecodeString(r.URL.Query().Get("nonce"))
			if err != nil {
				http.Error(w, "bad nonce", http.StatusBadRequest)
				return
			}
			root := RootCID(r.URL.Query().Get("root_cid"))
			authority := r.URL.Query().Get("authority_peer_id")
			mu.Lock()
			current := stored
			mu.Unlock()
			sequence, head := uint64(0), ""
			if current.RootCID != "" {
				if current.RootCID != root || current.AuthorityPeer != authority {
					http.Error(w, "identity mismatch", http.StatusConflict)
					return
				}
				sequence, head = current.Sequence, current.HeadCID
			}
			payload := rollbackWitnessReceiptPayload{
				SchemaVersion: rollbackWitnessSchema, ServiceID: serviceID,
				RootCID: root, AuthorityPeer: authority, Sequence: sequence,
				HeadCID: head, Nonce: nonce, Status: "read",
			}
			encoded, _ := witnessJSON(payload)
			receipt := rollbackWitnessReceipt{rollbackWitnessReceiptPayload: payload, WitnessSignature: ed25519.Sign(witnessPrivate, encoded)}
			_ = json.NewEncoder(w).Encode(receipt)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	server := httptest.NewServer(handler)
	defer server.Close()

	witness := &HTTPRollbackWitness{
		Endpoint: server.URL, ServiceID: serviceID,
		PublicKey: witnessPublic, Client: server.Client(),
	}
	root := RootCID("root:rollback-witness-client")
	head := CustodyLedgerHead{RootCID: root, Version: 4, HeadCID: "bafkreiwitnesscheckpoint"}
	if err := witness.PublishCheckpoint(context.Background(), root, authorityPeer, head, authorityPrivate); err != nil {
		t.Fatalf("publish checkpoint: %v", err)
	}
	checkpoint, err := witness.ReadCheckpoint(context.Background(), root, authorityPeer)
	if err != nil {
		t.Fatalf("read checkpoint: %v", err)
	}
	if checkpoint.RootCID != root || checkpoint.AuthorityPeer != authorityPeer ||
		checkpoint.Sequence != head.Version || checkpoint.HeadCID != head.HeadCID {
		t.Fatalf("unexpected witnessed checkpoint: %+v", checkpoint)
	}

	rollback := CustodyLedgerHead{RootCID: root, Version: 3, HeadCID: "bafkreirollback"}
	if err := witness.PublishCheckpoint(context.Background(), root, authorityPeer, rollback, authorityPrivate); err == nil {
		t.Fatal("witness accepted a lower sequence")
	}
	fork := CustodyLedgerHead{RootCID: root, Version: 4, HeadCID: "bafkreifork"}
	if err := witness.PublishCheckpoint(context.Background(), root, authorityPeer, fork, authorityPrivate); err == nil {
		t.Fatal("witness accepted a conflicting head at the same sequence")
	}
}

func TestRollbackWitnessRejectsRestoredAuthoritySnapshot(t *testing.T) {
	ctx := context.Background()
	authorityPublic, authorityPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	witnessPublic, witnessPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	libp2pKey, err := libp2pcrypto.UnmarshalEd25519PublicKey(authorityPublic)
	if err != nil {
		t.Fatal(err)
	}
	authorityPeer, err := peer.IDFromPublicKey(libp2pKey)
	if err != nil {
		t.Fatal(err)
	}
	custodian := custodyTestPeerID(t)
	root := RootCID("root:rollback-witness-restored-authority")

	// Model two independent authority datastores: the live ledger has a
	// revocation, while the restored snapshot contains only the old grant.
	liveStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer liveStore.Close()
	live, err := NewSignedCustodyAuthorizer(liveStore, root, authorityPublic)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := SignCustodyStatement(authorityPrivate, root, 1, "", custodian, CustodyGrant, time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	grantHead, err := live.Append(ctx, grant)
	if err != nil {
		t.Fatal(err)
	}
	revoke, err := SignCustodyStatement(authorityPrivate, root, 2, grantHead.HeadCID, custodian, CustodyRevoke, time.Date(2026, 12, 11, 10, 5, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	liveHead, err := live.Append(ctx, revoke)
	if err != nil {
		t.Fatal(err)
	}

	restoredStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer restoredStore.Close()
	restored, err := NewSignedCustodyAuthorizer(restoredStore, root, authorityPublic)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restored.Append(ctx, grant); err != nil {
		t.Fatal(err)
	}
	restoredHead, err := restored.Head(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if restoredHead.Version != 1 || liveHead.Version != 2 {
		t.Fatalf("test setup did not create stale snapshot: restored=%+v live=%+v", restoredHead, liveHead)
	}

	const serviceID = "restored-authority-test-witness"
	var mu sync.Mutex
	var highWater rollbackWitnessCheckpointPayload
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var request rollbackWitnessCheckpoint
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		signed, err := witnessJSON(request.rollbackWitnessCheckpointPayload)
		if err != nil || !ed25519.Verify(authorityPublic, signed, request.AuthoritySignature) {
			http.Error(w, "bad authority signature", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		if highWater.RootCID != "" && (request.Sequence < highWater.Sequence ||
			(request.Sequence == highWater.Sequence && request.HeadCID != highWater.HeadCID)) {
			mu.Unlock()
			http.Error(w, "rollback or fork", http.StatusConflict)
			return
		}
		if highWater.RootCID == "" || request.Sequence > highWater.Sequence {
			highWater = request.rollbackWitnessCheckpointPayload
		}
		mu.Unlock()
		payload := rollbackWitnessReceiptPayload{
			SchemaVersion: rollbackWitnessSchema, ServiceID: serviceID,
			RootCID: request.RootCID, AuthorityPeer: request.AuthorityPeer,
			Sequence: request.Sequence, HeadCID: request.HeadCID,
			Nonce: request.Nonce, Status: "accepted",
		}
		encoded, _ := witnessJSON(payload)
		receipt := rollbackWitnessReceipt{
			rollbackWitnessReceiptPayload: payload,
			WitnessSignature:              ed25519.Sign(witnessPrivate, encoded),
		}
		_ = json.NewEncoder(w).Encode(receipt)
	}))
	defer server.Close()

	witness := &HTTPRollbackWitness{
		Endpoint: server.URL, ServiceID: serviceID,
		PublicKey: witnessPublic, Client: server.Client(),
	}
	if err := witness.PublishCheckpoint(ctx, root, authorityPeer, liveHead, authorityPrivate); err != nil {
		t.Fatalf("publish live revocation checkpoint: %v", err)
	}
	witnessedRestored, err := NewWitnessedSignedCustodyAuthorizer(
		restoredStore, root, authorityPublic, authorityPrivate, witness,
	)
	if err != nil {
		t.Fatalf("construct witnessed restored authority: %v", err)
	}
	if err := witness.PublishCheckpoint(ctx, root, authorityPeer, restoredHead, authorityPrivate); err == nil {
		t.Fatal("witness accepted a restored authority snapshot below its high-water mark")
	}
	// Exercise the actual consumer -> restored authority -> witness path.
	// The authority host reuses the compromised authority key and therefore
	// retains the pinned PeerID, but serves only the restored seq=1 snapshot.
	authorityLibp2pKey, err := libp2pcrypto.UnmarshalEd25519PrivateKey(authorityPrivate)
	if err != nil {
		t.Fatal(err)
	}
	authorityHost, err := libp2p.New(
		libp2p.Identity(authorityLibp2pKey),
		libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer authorityHost.Close()
	if authorityHost.ID() != authorityPeer {
		t.Fatalf("restored authority identity changed: got %s want %s", authorityHost.ID(), authorityPeer)
	}
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerHost.Close()
	if err := RegisterCustodyLedgerSyncWithWitness(
		authorityHost, witnessedRestored, authorityPrivate, witness, consumerHost.ID(),
	); err != nil {
		t.Fatalf("register restored authority endpoint: %v", err)
	}
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()
	consumerPolicy, err := NewSignedCustodyAuthorizer(consumerStore, root, authorityPublic)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := NewFreshSignedCustodyAuthorizerWithWitness(
		consumerHost,
		peer.AddrInfo{ID: authorityHost.ID(), Addrs: authorityHost.Addrs()},
		consumerPolicy,
		witness,
	)
	if err != nil {
		t.Fatal(err)
	}
	authorizeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := fresh.AuthorizeCustody(authorizeCtx, root, custodian); !errors.Is(err, ErrCustodyUnauthorized) {
		t.Fatalf("consumer accepted custody from restored authority snapshot: %v", err)
	}
	if highWater.Sequence != liveHead.Version || highWater.HeadCID != liveHead.HeadCID {
		t.Fatalf("witness high-water mark regressed: %+v", highWater)
	}
}
