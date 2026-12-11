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
			receipt := rollbackWitnessReceipt{rollbackWitnessReceiptPayload: payload, WitnessSignature: ed25519.Sign(witnessPrivate, encoded)}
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
