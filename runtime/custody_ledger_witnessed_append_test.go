package per

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	libp2pcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestWitnessedCustodyAppendRequiresWitnessBeforeLocalCommit(t *testing.T) {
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

	const serviceID = "witnessed-append-test"
	var mu sync.Mutex
	accept := false
	var current rollbackWitnessReceiptPayload
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var input rollbackWitnessCheckpoint
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			signed, err := witnessJSON(input.rollbackWitnessCheckpointPayload)
			if err != nil || !ed25519.Verify(authorityPublic, signed, input.AuthoritySignature) {
				http.Error(w, "invalid authority signature", http.StatusUnauthorized)
				return
			}
			mu.Lock()
			if !accept {
				mu.Unlock()
				http.Error(w, "witness unavailable", http.StatusServiceUnavailable)
				return
			}
			status := "accepted"
			if current.RootCID != "" {
				if input.Sequence < current.Sequence || (input.Sequence == current.Sequence && input.HeadCID != current.HeadCID) {
					mu.Unlock()
					http.Error(w, "rollback or fork", http.StatusConflict)
					return
				}
				if input.Sequence == current.Sequence {
					status = "idempotent"
				}
			}
			current = rollbackWitnessReceiptPayload{
				SchemaVersion: rollbackWitnessSchema, ServiceID: serviceID,
				RootCID: input.RootCID, AuthorityPeer: input.AuthorityPeer,
				Sequence: input.Sequence, HeadCID: input.HeadCID, Nonce: input.Nonce, Status: status,
			}
			payload := current
			mu.Unlock()
			encoded, _ := witnessJSON(payload)
			_ = json.NewEncoder(w).Encode(rollbackWitnessReceipt{
				rollbackWitnessReceiptPayload: payload,
				WitnessSignature:              ed25519.Sign(witnessPrivate, encoded),
			})
		case http.MethodGet:
			query := r.URL.Query()
			nonce, err := base64.StdEncoding.DecodeString(query.Get("nonce"))
			if err != nil {
				http.Error(w, "bad nonce", http.StatusBadRequest)
				return
			}
			mu.Lock()
			payload := current
			mu.Unlock()
			if payload.RootCID == "" {
				payload = rollbackWitnessReceiptPayload{
					SchemaVersion: rollbackWitnessSchema, ServiceID: serviceID,
					RootCID: RootCID(query.Get("root_cid")), AuthorityPeer: query.Get("authority_peer_id"),
					Status: "read",
				}
			} else {
				payload.Status = "read"
			}
			payload.Nonce = nonce
			encoded, _ := witnessJSON(payload)
			_ = json.NewEncoder(w).Encode(rollbackWitnessReceipt{
				rollbackWitnessReceiptPayload: payload,
				WitnessSignature:              ed25519.Sign(witnessPrivate, encoded),
			})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()

	witness := &HTTPRollbackWitness{Endpoint: server.URL, ServiceID: serviceID, PublicKey: witnessPublic, Client: server.Client()}
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	root := RootCID("root:witnessed-append-commit")
	authorizer, err := NewWitnessedSignedCustodyAuthorizer(store, root, authorityPublic, authorityPrivate, witness)
	if err != nil {
		t.Fatal(err)
	}
	if authorizer.authorityPeer != authorityPeer {
		t.Fatalf("derived authority PeerID mismatch: got %s want %s", authorizer.authorityPeer, authorityPeer)
	}
	custodian := custodyTestPeerID(t)
	statement, err := SignCustodyStatement(authorityPrivate, root, 1, "", custodian, CustodyGrant, time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := authorizer.Append(context.Background(), statement); err == nil {
		t.Fatal("append succeeded while the witness rejected the checkpoint")
	}
	head, err := authorizer.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if head.Version != 0 || head.HeadCID != "" {
		t.Fatalf("local ledger advanced without witness acknowledgement: %+v", head)
	}

	mu.Lock()
	accept = true
	mu.Unlock()
	head, err = authorizer.Append(context.Background(), statement)
	if err != nil {
		t.Fatalf("retry witnessed append: %v", err)
	}
	if head.Version != 1 || head.HeadCID == "" {
		t.Fatalf("unexpected committed head: %+v", head)
	}
	retriedHead, err := authorizer.Append(context.Background(), statement)
	if err != nil || retriedHead != head {
		t.Fatalf("exact retry after committed append was not idempotent: head=%+v err=%v", retriedHead, err)
	}
	if err := authorizer.AuthorizeCustody(context.Background(), root, custodian); err != nil {
		t.Fatalf("witnessed grant was not authorized: %v", err)
	}
}
