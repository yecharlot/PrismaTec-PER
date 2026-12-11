package per

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/ipfs/go-datastore"
	libp2pcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

const (
	custodyStatementSchema = 1
	maxCustodyLedgerEvents = 1 << 20
)

type CustodyAction string

const (
	CustodyGrant  CustodyAction = "grant"
	CustodyRevoke CustodyAction = "revoke"
)

// CustodyStatement is an authority-signed, RootCID-scoped change to custody.
// Sequence and PreviousCID form a strictly ordered append-only chain.
type CustodyStatement struct {
	SchemaVersion int           `json:"schema_version"`
	RootCID       RootCID       `json:"root_cid"`
	Sequence      uint64        `json:"sequence"`
	PreviousCID   string        `json:"previous_cid,omitempty"`
	AuthorityPeer string        `json:"authority_peer_id"`
	CustodianPeer string        `json:"custodian_peer_id"`
	Action        CustodyAction `json:"action"`
	IssuedAt      time.Time     `json:"issued_at"`
	Signature     []byte        `json:"signature"`
}

type custodyStatementPayload struct {
	SchemaVersion int           `json:"schema_version"`
	RootCID       RootCID       `json:"root_cid"`
	Sequence      uint64        `json:"sequence"`
	PreviousCID   string        `json:"previous_cid,omitempty"`
	AuthorityPeer string        `json:"authority_peer_id"`
	CustodianPeer string        `json:"custodian_peer_id"`
	Action        CustodyAction `json:"action"`
	IssuedAt      time.Time     `json:"issued_at"`
}

type CustodyLedgerHead struct {
	RootCID RootCID `json:"root_cid"`
	Version uint64  `json:"version"`
	HeadCID string  `json:"head_cid,omitempty"`
}

type SignedCustodyAuthorizer struct {
	store                *IPFSStore
	root                 RootCID
	authorityKey         ed25519.PublicKey
	authorityPeer        peer.ID
	witness              *HTTPRollbackWitness
	authorityPrivateKey  ed25519.PrivateKey
	mu                   sync.Mutex
}

// NewSignedCustodyAuthorizer pins the authority public key for one RootCID.
// The key is deployment trust configuration; it is not learned from a provider.
func NewSignedCustodyAuthorizer(store *IPFSStore, root RootCID, authorityKey ed25519.PublicKey) (*SignedCustodyAuthorizer, error) {
	if store == nil || store.db == nil || root == "" || len(authorityKey) != ed25519.PublicKeySize {
		return nil, ErrInvalidConfig
	}
	libp2pKey, err := libp2pcrypto.UnmarshalEd25519PublicKey(authorityKey)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid custody authority key", ErrInvalidConfig)
	}
	authorityPeer, err := peer.IDFromPublicKey(libp2pKey)
	if err != nil {
		return nil, fmt.Errorf("%w: derive custody authority identity", ErrInvalidConfig)
	}
	return &SignedCustodyAuthorizer{
		store: store, root: root,
		authorityKey:  append(ed25519.PublicKey(nil), authorityKey...),
		authorityPeer: authorityPeer,
	}, nil
}

// NewWitnessedSignedCustodyAuthorizer creates an authority ledger that cannot
// acknowledge an append until the pinned external witness has committed its
// high-water checkpoint. The authority private key is retained only in memory
// for checkpoint signing; it must be provisioned from a secret manager.
func NewWitnessedSignedCustodyAuthorizer(store *IPFSStore, root RootCID, authorityPublic ed25519.PublicKey, authorityPrivate ed25519.PrivateKey, witness *HTTPRollbackWitness) (*SignedCustodyAuthorizer, error) {
	if len(authorityPrivate) != ed25519.PrivateKeySize || witness == nil {
		return nil, ErrInvalidConfig
	}
	if _, err := witness.validate(); err != nil {
		return nil, err
	}
	if !ed25519.PublicKey(authorityPrivate.Public().(ed25519.PublicKey)).Equal(authorityPublic) {
		return nil, fmt.Errorf("%w: authority private key does not match pinned public key", ErrInvalidConfig)
	}
	authorizer, err := NewSignedCustodyAuthorizer(store, root, authorityPublic)
	if err != nil {
		return nil, err
	}
	authorizer.witness = witness
	authorizer.authorityPrivateKey = append(ed25519.PrivateKey(nil), authorityPrivate...)
	return authorizer, nil
}

// SignCustodyStatement creates a grant or revocation signed by the authority key.
// The caller supplies the next sequence and previous statement CID from Head().
func SignCustodyStatement(privateKey ed25519.PrivateKey, root RootCID, sequence uint64, previousCID string, custodian peer.ID, action CustodyAction, issuedAt time.Time) (CustodyStatement, error) {
	if len(privateKey) != ed25519.PrivateKeySize || root == "" || sequence == 0 ||
		custodian == "" || issuedAt.IsZero() || (action != CustodyGrant && action != CustodyRevoke) {
		return CustodyStatement{}, ErrInvalidConfig
	}
	publicKey := privateKey.Public().(ed25519.PublicKey)
	libp2pKey, err := libp2pcrypto.UnmarshalEd25519PublicKey(publicKey)
	if err != nil {
		return CustodyStatement{}, err
	}
	authorityPeer, err := peer.IDFromPublicKey(libp2pKey)
	if err != nil {
		return CustodyStatement{}, err
	}
	statement := CustodyStatement{
		SchemaVersion: custodyStatementSchema, RootCID: root,
		Sequence: sequence, PreviousCID: previousCID,
		AuthorityPeer: authorityPeer.String(), CustodianPeer: custodian.String(),
		Action: action, IssuedAt: issuedAt.UTC(),
	}
	payload, err := custodyStatementSigningBytes(statement)
	if err != nil {
		return CustodyStatement{}, err
	}
	statement.Signature = ed25519.Sign(privateKey, payload)
	return statement, nil
}

func custodyStatementSigningBytes(statement CustodyStatement) ([]byte, error) {
	return json.Marshal(custodyStatementPayload{
		SchemaVersion: statement.SchemaVersion, RootCID: statement.RootCID,
		Sequence: statement.Sequence, PreviousCID: statement.PreviousCID,
		AuthorityPeer: statement.AuthorityPeer, CustodianPeer: statement.CustodianPeer,
		Action: statement.Action, IssuedAt: statement.IssuedAt.UTC(),
	})
}

func (a *SignedCustodyAuthorizer) verifyStatement(statement CustodyStatement, expectedSequence uint64, previousCID string) error {
	if statement.SchemaVersion != custodyStatementSchema || statement.RootCID != a.root ||
		statement.Sequence != expectedSequence || statement.PreviousCID != previousCID ||
		statement.AuthorityPeer != a.authorityPeer.String() || statement.CustodianPeer == "" ||
		statement.IssuedAt.IsZero() || len(statement.Signature) != ed25519.SignatureSize ||
		(statement.Action != CustodyGrant && statement.Action != CustodyRevoke) {
		return ErrCorruptRecord
	}
	if _, err := peer.Decode(statement.CustodianPeer); err != nil {
		return ErrCorruptRecord
	}
	payload, err := custodyStatementSigningBytes(statement)
	if err != nil {
		return err
	}
	if !ed25519.Verify(a.authorityKey, payload, statement.Signature) {
		return fmt.Errorf("%w: custody authority signature invalid", ErrCorruptRecord)
	}
	return nil
}

func custodyLedgerHeadKey(root RootCID) datastore.Key {
	return datastore.NewKey("/per/custody/" + rootKey(root) + "/head")
}

func custodyLedgerEventKey(root RootCID, sequence uint64) datastore.Key {
	return datastore.NewKey(fmt.Sprintf("/per/custody/%s/events/%020d", rootKey(root), sequence))
}

func custodyStatementCID(statement CustodyStatement) (string, []byte, error) {
	encoded, err := json.Marshal(statement)
	if err != nil {
		return "", nil, err
	}
	cid, err := ContentCID(encoded)
	return cid, encoded, err
}

// Head returns the durable append-only ledger checkpoint for this RootCID.
func (a *SignedCustodyAuthorizer) Head(ctx context.Context) (CustodyLedgerHead, error) {
	if a == nil || a.store == nil || a.store.db == nil {
		return CustodyLedgerHead{}, ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return CustodyLedgerHead{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	return a.loadHead(ctx)
}

func (a *SignedCustodyAuthorizer) loadHead(ctx context.Context) (CustodyLedgerHead, error) {
	encoded, err := a.store.db.Get(ctx, custodyLedgerHeadKey(a.root))
	if errors.Is(err, datastore.ErrNotFound) {
		return CustodyLedgerHead{RootCID: a.root}, nil
	}
	if err != nil {
		return CustodyLedgerHead{}, err
	}
	var head CustodyLedgerHead
	if err := json.Unmarshal(encoded, &head); err != nil || head.RootCID != a.root ||
		(head.Version == 0) != (head.HeadCID == "") {
		return CustodyLedgerHead{}, ErrCorruptRecord
	}
	return head, nil
}

// Append accepts exactly the next signed event. The event, immutable block and
// high-water checkpoint are committed in one Pebble datastore batch.
func (a *SignedCustodyAuthorizer) Append(ctx context.Context, statement CustodyStatement) (CustodyLedgerHead, error) {
	if a == nil || a.store == nil || a.store.db == nil {
		return CustodyLedgerHead{}, ErrInvalidConfig
	}
	if a.witness != nil {
		return a.appendWitnessed(ctx, statement)
	}
	if err := ctx.Err(); err != nil {
		return CustodyLedgerHead{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.store.mu.Lock()
	defer a.store.mu.Unlock()

	head, err := a.loadHead(ctx)
	if err != nil {
		return CustodyLedgerHead{}, err
	}
	if head.Version > maxCustodyLedgerEvents {
		return CustodyLedgerHead{}, ErrCorruptRecord
	}
	if _, err := a.loadStatements(ctx); err != nil {
		return CustodyLedgerHead{}, err
	}
	if head.Version == ^uint64(0) {
		return CustodyLedgerHead{}, ErrVersionExhausted
	}
	if err := a.verifyStatement(statement, head.Version+1, head.HeadCID); err != nil {
		return CustodyLedgerHead{}, err
	}
	statementCID, encodedStatement, err := custodyStatementCID(statement)
	if err != nil {
		return CustodyLedgerHead{}, err
	}
	encodedHead, err := json.Marshal(CustodyLedgerHead{
		RootCID: a.root, Version: statement.Sequence, HeadCID: statementCID,
	})
	if err != nil {
		return CustodyLedgerHead{}, err
	}
	batch, err := a.store.db.Batch(ctx)
	if err != nil {
		return CustodyLedgerHead{}, err
	}
	storedCID, err := a.store.putBlock(ctx, batch, encodedStatement)
	if err != nil {
		return CustodyLedgerHead{}, err
	}
	if storedCID != statementCID {
		return CustodyLedgerHead{}, ErrCorruptRecord
	}
	if err := batch.Put(ctx, custodyLedgerEventKey(a.root, statement.Sequence), []byte(statementCID)); err != nil {
		return CustodyLedgerHead{}, err
	}
	if err := batch.Put(ctx, custodyLedgerHeadKey(a.root), encodedHead); err != nil {
		return CustodyLedgerHead{}, err
	}
	if err := batch.Commit(ctx); err != nil {
		return CustodyLedgerHead{}, fmt.Errorf("per: commit custody authority event: %w", err)
	}
	return CustodyLedgerHead{RootCID: a.root, Version: statement.Sequence, HeadCID: statementCID}, nil
}

// Statements returns the complete verified authority history, oldest first.
func (a *SignedCustodyAuthorizer) Statements(ctx context.Context) ([]CustodyStatement, error) {
	if a == nil || a.store == nil || a.store.db == nil {
		return nil, ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	return a.loadStatements(ctx)
}

func (a *SignedCustodyAuthorizer) loadStatements(ctx context.Context) ([]CustodyStatement, error) {
	head, err := a.loadHead(ctx)
	if err != nil {
		return nil, err
	}
	if head.Version > maxCustodyLedgerEvents {
		return nil, ErrCorruptRecord
	}
	statements := make([]CustodyStatement, 0, int(head.Version))
	previousCID := ""
	for sequence := uint64(1); sequence <= head.Version; sequence++ {
		cidBytes, err := a.store.db.Get(ctx, custodyLedgerEventKey(a.root, sequence))
		if err != nil {
			return nil, fmt.Errorf("%w: custody event %d missing", ErrCorruptRecord, sequence)
		}
		cid := string(cidBytes)
		block, err := a.store.getBlock(ctx, cid)
		if err != nil {
			return nil, fmt.Errorf("%w: read custody event %d: %v", ErrCorruptRecord, sequence, err)
		}
		var statement CustodyStatement
		if err := json.Unmarshal(block, &statement); err != nil {
			return nil, ErrCorruptRecord
		}
		if err := a.verifyStatement(statement, sequence, previousCID); err != nil {
			return nil, err
		}
		actualCID, _, err := custodyStatementCID(statement)
		if err != nil || actualCID != cid {
			return nil, ErrCorruptRecord
		}
		statements = append(statements, statement)
		previousCID = cid
	}
	if previousCID != head.HeadCID {
		return nil, ErrCorruptRecord
	}
	return statements, nil
}

// AuthorizeCustody applies the latest signed grant/revocation for the requested
// peer. Every call validates the full durable chain before making a decision.
func (a *SignedCustodyAuthorizer) AuthorizeCustody(ctx context.Context, root RootCID, custodian peer.ID) error {
	if a == nil || root == "" || custodian == "" || root != a.root {
		return fmt.Errorf("%w: no signed custody authority for RootCID %s", ErrCustodyUnauthorized, root)
	}
	if a.witness != nil {
		witnessHead, err := a.witness.ReadCheckpoint(ctx, root, a.authorityPeer)
		if err != nil {
			return fmt.Errorf("%w: rollback witness unavailable: %v", ErrCustodyUnauthorized, err)
		}
		localHead, err := a.Head(ctx)
		if err != nil {
			return err
		}
		if witnessHead.RootCID != root || witnessHead.AuthorityPeer != a.authorityPeer ||
			witnessHead.Sequence != localHead.Version || witnessHead.HeadCID != localHead.HeadCID {
			return fmt.Errorf("%w: authority ledger head does not match witnessed checkpoint", ErrCustodyUnauthorized)
		}
	}
	statements, err := a.Statements(ctx)
	if err != nil {
		return err
	}
	var decision CustodyAction
	for _, statement := range statements {
		if statement.CustodianPeer == custodian.String() {
			decision = statement.Action
		}
	}
	if decision != CustodyGrant {
		return fmt.Errorf("%w: peer %s has no active signed grant for RootCID %s", ErrCustodyUnauthorized, custodian, root)
	}
	return nil
}
