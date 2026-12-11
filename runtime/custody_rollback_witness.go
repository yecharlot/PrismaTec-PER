package per

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	libp2pcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

const (
	rollbackWitnessSchema      = 1
	maxRollbackWitnessResponse = 1 << 20
)

var ErrRollbackWitnessRejected = errors.New("per: rollback witness rejected custody checkpoint")

type rollbackWitnessCheckpointPayload struct {
	SchemaVersion int     `json:"schema_version"`
	RootCID       RootCID `json:"root_cid"`
	AuthorityPeer string  `json:"authority_peer_id"`
	Sequence      uint64  `json:"sequence"`
	HeadCID       string  `json:"head_cid"`
	Nonce         []byte  `json:"nonce"`
}

type rollbackWitnessCheckpoint struct {
	rollbackWitnessCheckpointPayload
	AuthoritySignature []byte `json:"authority_signature"`
}

type rollbackWitnessReceiptPayload struct {
	SchemaVersion int     `json:"schema_version"`
	ServiceID     string  `json:"service_id"`
	RootCID       RootCID `json:"root_cid"`
	AuthorityPeer string  `json:"authority_peer_id"`
	Sequence      uint64  `json:"sequence"`
	HeadCID       string  `json:"head_cid"`
	Nonce         []byte  `json:"nonce"`
	Status        string  `json:"status"`
}

type rollbackWitnessReceipt struct {
	rollbackWitnessReceiptPayload
	WitnessSignature []byte `json:"witness_signature"`
}

// RollbackWitnessCheckpoint is the independently witnessed high-water mark.
type RollbackWitnessCheckpoint struct {
	RootCID       RootCID
	AuthorityPeer peer.ID
	Sequence      uint64
	HeadCID       string
}

// HTTPRollbackWitness talks to the independently operated PER witness.
// Pin PublicKey and ServiceID in deployment configuration, never from a response.
type HTTPRollbackWitness struct {
	Endpoint      string
	ServiceID     string
	FailureDomain string
	PublicKey     ed25519.PublicKey
	Client        *http.Client
}

func (w *HTTPRollbackWitness) validate() (*url.URL, error) {
	if w == nil || w.ServiceID == "" || len(w.PublicKey) != ed25519.PublicKeySize {
		return nil, ErrInvalidConfig
	}
	u, err := url.Parse(w.Endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))) {
		return nil, fmt.Errorf("%w: witness endpoint must use HTTPS", ErrInvalidConfig)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/v1/checkpoint"
	u.RawQuery = ""
	return u, nil
}

// Validate checks the pinned witness endpoint and cryptographic identity.
func (w *HTTPRollbackWitness) Validate() error {
	_, err := w.validate()
	return err
}

// WitnessID returns the operator-pinned identity of this witness service.
func (w *HTTPRollbackWitness) WitnessID() string { return w.ServiceID }

// WitnessFailureDomain is an operator-declared provider/account/backup domain.
func (w *HTTPRollbackWitness) WitnessFailureDomain() string { return w.FailureDomain }

// WitnessPublicKey returns a defensive copy of the pinned witness key.
func (w *HTTPRollbackWitness) WitnessPublicKey() ed25519.PublicKey {
	return append(ed25519.PublicKey(nil), w.PublicKey...)
}

// WitnessConfigID fingerprints the pinned endpoint, service, failure domain and key.
func (w *HTTPRollbackWitness) WitnessConfigID() string {
	return w.Endpoint + "|" + w.ServiceID + "|" + w.FailureDomain + "|" + base64.RawStdEncoding.EncodeToString(w.PublicKey)
}

func (w *HTTPRollbackWitness) httpClient() *http.Client {
	client := &http.Client{Timeout: 10 * time.Second}
	if w.Client != nil {
		clone := *w.Client
		client = &clone
	}
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return client
}

func witnessJSON(value any) ([]byte, error) { return json.Marshal(value) }

func verifyWitnessReceipt(publicKey ed25519.PublicKey, expected rollbackWitnessReceiptPayload, receipt rollbackWitnessReceipt) error {
	encoded, err := witnessJSON(receipt.rollbackWitnessReceiptPayload)
	if err != nil || receipt.SchemaVersion != expected.SchemaVersion ||
		receipt.ServiceID != expected.ServiceID || receipt.RootCID != expected.RootCID ||
		receipt.AuthorityPeer != expected.AuthorityPeer || receipt.Sequence != expected.Sequence ||
		receipt.HeadCID != expected.HeadCID || !bytes.Equal(receipt.Nonce, expected.Nonce) ||
		receipt.Status != expected.Status || !ed25519.Verify(publicKey, encoded, receipt.WitnessSignature) {
		return fmt.Errorf("%w: invalid witness receipt", ErrRollbackWitnessRejected)
	}
	return nil
}

// PublishCheckpoint asks the witness to durably advance its high-water mark.
// The authority signs a fresh nonce-bound tuple; a successful response is verified.
func (w *HTTPRollbackWitness) PublishCheckpoint(ctx context.Context, root RootCID, authority peer.ID, head CustodyLedgerHead, authorityKey ed25519.PrivateKey) error {
	endpoint, err := w.validate()
	if err != nil {
		return err
	}
	if root == "" || authority == "" || head.RootCID != root || len(authorityKey) != ed25519.PrivateKeySize ||
		(head.Version == 0) != (head.HeadCID == "") {
		return ErrInvalidConfig
	}
	public := authorityKey.Public().(ed25519.PublicKey)
	libp2pKey, err := libp2pcrypto.UnmarshalEd25519PublicKey(public)
	if err != nil {
		return err
	}
	derivedAuthority, err := peer.IDFromPublicKey(libp2pKey)
	if err != nil || derivedAuthority != authority {
		return fmt.Errorf("%w: authority key does not match PeerID", ErrInvalidConfig)
	}
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	payload := rollbackWitnessCheckpointPayload{
		SchemaVersion: rollbackWitnessSchema, RootCID: root, AuthorityPeer: authority.String(),
		Sequence: head.Version, HeadCID: head.HeadCID, Nonce: nonce,
	}
	signingBytes, err := witnessJSON(payload)
	if err != nil {
		return err
	}
	request := rollbackWitnessCheckpoint{rollbackWitnessCheckpointPayload: payload, AuthoritySignature: ed25519.Sign(authorityKey, signingBytes)}
	body, err := witnessJSON(request)
	if err != nil {
		return err
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	response, err := w.httpClient().Do(httpRequest)
	if err != nil {
		return fmt.Errorf("%w: publish: %v", ErrRollbackWitnessRejected, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return fmt.Errorf("%w: publish returned HTTP %d: %s", ErrRollbackWitnessRejected, response.StatusCode, strings.TrimSpace(string(message)))
	}
	var receipt rollbackWitnessReceipt
	if err := json.NewDecoder(io.LimitReader(response.Body, maxRollbackWitnessResponse)).Decode(&receipt); err != nil {
		return err
	}
	expected := rollbackWitnessReceiptPayload{
		SchemaVersion: rollbackWitnessSchema, ServiceID: w.ServiceID, RootCID: root,
		AuthorityPeer: authority.String(), Sequence: head.Version, HeadCID: head.HeadCID,
		Nonce: nonce, Status: receipt.Status,
	}
	if receipt.Status != "accepted" && receipt.Status != "idempotent" {
		return ErrRollbackWitnessRejected
	}
	return verifyWitnessReceipt(w.PublicKey, expected, receipt)
}

// ReadCheckpoint fetches and verifies the witness's latest checkpoint using a fresh nonce.
func (w *HTTPRollbackWitness) ReadCheckpoint(ctx context.Context, root RootCID, authority peer.ID) (RollbackWitnessCheckpoint, error) {
	endpoint, err := w.validate()
	if err != nil {
		return RollbackWitnessCheckpoint{}, err
	}
	if root == "" || authority == "" {
		return RollbackWitnessCheckpoint{}, ErrInvalidConfig
	}
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return RollbackWitnessCheckpoint{}, err
	}
	query := endpoint.Query()
	query.Set("root_cid", string(root))
	query.Set("authority_peer_id", authority.String())
	query.Set("nonce", base64.StdEncoding.EncodeToString(nonce))
	endpoint.RawQuery = query.Encode()
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return RollbackWitnessCheckpoint{}, err
	}
	response, err := w.httpClient().Do(httpRequest)
	if err != nil {
		return RollbackWitnessCheckpoint{}, fmt.Errorf("%w: read: %v", ErrRollbackWitnessRejected, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return RollbackWitnessCheckpoint{}, fmt.Errorf("%w: read returned HTTP %d: %s", ErrRollbackWitnessRejected, response.StatusCode, strings.TrimSpace(string(message)))
	}
	var receipt rollbackWitnessReceipt
	if err := json.NewDecoder(io.LimitReader(response.Body, maxRollbackWitnessResponse)).Decode(&receipt); err != nil {
		return RollbackWitnessCheckpoint{}, err
	}
	expected := rollbackWitnessReceiptPayload{
		SchemaVersion: rollbackWitnessSchema, ServiceID: w.ServiceID, RootCID: root,
		AuthorityPeer: authority.String(), Sequence: receipt.Sequence, HeadCID: receipt.HeadCID,
		Nonce: nonce, Status: "read",
	}
	if (receipt.Sequence == 0) != (receipt.HeadCID == "") {
		return RollbackWitnessCheckpoint{}, ErrRollbackWitnessRejected
	}
	if err := verifyWitnessReceipt(w.PublicKey, expected, receipt); err != nil {
		return RollbackWitnessCheckpoint{}, err
	}
	return RollbackWitnessCheckpoint{
		RootCID: receipt.RootCID, AuthorityPeer: authority,
		Sequence: receipt.Sequence, HeadCID: receipt.HeadCID,
	}, nil
}
