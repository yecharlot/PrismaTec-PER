package per

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
)

const (
	custodyLedgerSyncProtocol protocol.ID = "/prismatec-per/custody-ledger/1.0.0"
	maxCustodySyncMessageSize             = 16 << 20
	maxCustodySyncEvents                  = 1 << 16
	minCustodySyncNonceSize               = 32
	maxCustodySyncNonceSize               = 64
)

type custodyLedgerSyncRequest struct {
	RootCID RootCID `json:"root_cid"`
	Version uint64  `json:"version"`
	HeadCID string  `json:"head_cid,omitempty"`
	Nonce   []byte  `json:"nonce"`
}

type custodyLedgerFreshnessPayload struct {
	RootCID RootCID `json:"root_cid"`
	Version uint64  `json:"version"`
	HeadCID string  `json:"head_cid,omitempty"`
	Nonce   []byte  `json:"nonce"`
}

type custodyLedgerSyncResponse struct {
	RootCID    RootCID            `json:"root_cid"`
	Version    uint64             `json:"version"`
	HeadCID    string             `json:"head_cid,omitempty"`
	Nonce      []byte             `json:"nonce"`
	Statements []CustodyStatement `json:"statements"`
	Signature  []byte             `json:"signature"`
}

func custodyLedgerFreshnessBytes(payload custodyLedgerFreshnessPayload) ([]byte, error) {
	return json.Marshal(payload)
}

// RegisterCustodyLedgerSync installs the authority endpoint on its own libp2p
// host. The host identity and signing key must be the authority pinned by the
// ledger's consumers.
func RegisterCustodyLedgerSync(h host.Host, authority *SignedCustodyAuthorizer, privateKey ed25519.PrivateKey, allowedReaders ...peer.ID) error {
	return registerCustodyLedgerSync(h, authority, privateKey, nil, allowedReaders...)
}

// RegisterCustodyLedgerSyncWithWitness publishes the authority's current signed
// checkpoint to an independently operated witness before serving a sync response.
func RegisterCustodyLedgerSyncWithWitness(h host.Host, authority *SignedCustodyAuthorizer, privateKey ed25519.PrivateKey, witness RollbackWitness, allowedReaders ...peer.ID) error {
	if witness == nil {
		return ErrInvalidConfig
	}
	if err := witness.Validate(); err != nil {
		return err
	}
	return registerCustodyLedgerSync(h, authority, privateKey, witness, allowedReaders...)
}

func registerCustodyLedgerSync(h host.Host, authority *SignedCustodyAuthorizer, privateKey ed25519.PrivateKey, witness RollbackWitness, allowedReaders ...peer.ID) error {
	if h == nil || authority == nil || authority.store == nil ||
		len(privateKey) != ed25519.PrivateKeySize || len(allowedReaders) == 0 {
		return ErrInvalidConfig
	}
	if witness != nil && (authority.witness == nil || authority.witness.WitnessConfigID() != witness.WitnessConfigID()) {
		return fmt.Errorf("%w: witnessed sync requires the authority ledger to use the same mandatory witness set for appends", ErrInvalidConfig)
	}
	readerSet := make(map[peer.ID]struct{}, len(allowedReaders))
	for _, reader := range allowedReaders {
		if reader == "" {
			return ErrInvalidConfig
		}
		readerSet[reader] = struct{}{}
	}
	publicKey := privateKey.Public().(ed25519.PublicKey)
	if !ed25519.PublicKey(publicKey).Equal(authority.authorityKey) ||
		h.ID() != authority.authorityPeer {
		return fmt.Errorf("%w: custody sync host/key is not the pinned authority", ErrInvalidConfig)
	}
	h.SetStreamHandler(custodyLedgerSyncProtocol, func(stream network.Stream) {
		defer stream.Close()
		_ = stream.SetDeadline(time.Now().Add(exchangeTimeout))
		if _, allowed := readerSet[stream.Conn().RemotePeer()]; !allowed {
			_ = writeExchangeError(stream)
			return
		}
		var size uint32
		if err := binary.Read(stream, binary.BigEndian, &size); err != nil ||
			size == 0 || size > maxCustodySyncMessageSize {
			_ = writeExchangeError(stream)
			return
		}
		encoded := make([]byte, size)
		if _, err := io.ReadFull(stream, encoded); err != nil {
			_ = writeExchangeError(stream)
			return
		}
		var request custodyLedgerSyncRequest
		if err := json.Unmarshal(encoded, &request); err != nil ||
			request.RootCID != authority.root ||
			len(request.Nonce) < minCustodySyncNonceSize ||
			len(request.Nonce) > maxCustodySyncNonceSize {
			_ = writeExchangeError(stream)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), exchangeTimeout)
		defer cancel()
		head, err := authority.Head(ctx)
		if err != nil || request.Version > head.Version {
			_ = writeExchangeError(stream)
			return
		}
		statements, err := authority.Statements(ctx)
		if err != nil {
			_ = writeExchangeError(stream)
			return
		}
		if request.Version == 0 {
			if request.HeadCID != "" {
				_ = writeExchangeError(stream)
				return
			}
		} else {
			if request.Version > uint64(len(statements)) {
				_ = writeExchangeError(stream)
				return
			}
			cid, _, cidErr := custodyStatementCID(statements[request.Version-1])
			if cidErr != nil || cid != request.HeadCID {
				_ = writeExchangeError(stream)
				return
			}
		}
		suffix := statements[request.Version:]
		if len(suffix) > maxCustodySyncEvents {
			_ = writeExchangeError(stream)
			return
		}
		if witness != nil {
			if err := witness.PublishCheckpoint(ctx, authority.root, authority.authorityPeer, head, privateKey); err != nil {
				_ = writeExchangeError(stream)
				return
			}
		}
		response := custodyLedgerSyncResponse{
			RootCID: authority.root, Version: head.Version, HeadCID: head.HeadCID,
			Nonce:      append([]byte(nil), request.Nonce...),
			Statements: suffix,
		}
		signingBytes, err := custodyLedgerFreshnessBytes(custodyLedgerFreshnessPayload{
			RootCID: response.RootCID, Version: response.Version,
			HeadCID: response.HeadCID, Nonce: response.Nonce,
		})
		if err != nil {
			_ = writeExchangeError(stream)
			return
		}
		response.Signature = ed25519.Sign(privateKey, signingBytes)
		payload, err := json.Marshal(response)
		if err != nil || len(payload) == 0 || len(payload) > maxCustodySyncMessageSize {
			_ = writeExchangeError(stream)
			return
		}
		if _, err := stream.Write([]byte{0}); err != nil {
			return
		}
		if err := binary.Write(stream, binary.BigEndian, uint32(len(payload))); err != nil {
			return
		}
		_, _ = stream.Write(payload)
	})
	return nil
}

// SyncCustodyLedger fetches the current authority ledger over an authenticated
// libp2p stream, verifies a nonce-bound freshness signature and appends only a
// contiguous suffix. A failed or stale response never advances the local head.
func SyncCustodyLedger(ctx context.Context, h host.Host, authority peer.AddrInfo, policy *SignedCustodyAuthorizer) (CustodyLedgerHead, error) {
	if h == nil || policy == nil || policy.store == nil ||
		authority.ID == "" || authority.ID != policy.authorityPeer {
		return CustodyLedgerHead{}, ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return CustodyLedgerHead{}, err
	}
	localHead, err := policy.Head(ctx)
	if err != nil {
		return CustodyLedgerHead{}, err
	}
	if _, err := policy.Statements(ctx); err != nil {
		return CustodyLedgerHead{}, err
	}
	nonce := make([]byte, minCustodySyncNonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return CustodyLedgerHead{}, err
	}
	request := custodyLedgerSyncRequest{
		RootCID: policy.root, Version: localHead.Version,
		HeadCID: localHead.HeadCID, Nonce: nonce,
	}
	requestBytes, err := json.Marshal(request)
	if err != nil {
		return CustodyLedgerHead{}, err
	}
	if len(requestBytes) == 0 || len(requestBytes) > maxCustodySyncMessageSize {
		return CustodyLedgerHead{}, ErrInvalidConfig
	}
	connectCtx, cancel := context.WithTimeout(ctx, exchangeTimeout)
	defer cancel()
	if err := h.Connect(connectCtx, authority); err != nil {
		return CustodyLedgerHead{}, err
	}
	stream, err := h.NewStream(connectCtx, authority.ID, custodyLedgerSyncProtocol)
	if err != nil {
		return CustodyLedgerHead{}, err
	}
	defer stream.Close()
	_ = stream.SetDeadline(time.Now().Add(exchangeTimeout))
	if err := binary.Write(stream, binary.BigEndian, uint32(len(requestBytes))); err != nil {
		return CustodyLedgerHead{}, err
	}
	if _, err := stream.Write(requestBytes); err != nil {
		return CustodyLedgerHead{}, err
	}
	status := []byte{1}
	if _, err := io.ReadFull(stream, status); err != nil {
		return CustodyLedgerHead{}, err
	}
	if status[0] != 0 {
		return CustodyLedgerHead{}, errors.New("per: custody authority rejected ledger synchronization request")
	}
	var responseSize uint32
	if err := binary.Read(stream, binary.BigEndian, &responseSize); err != nil {
		return CustodyLedgerHead{}, err
	}
	if responseSize == 0 || responseSize > maxCustodySyncMessageSize {
		return CustodyLedgerHead{}, ErrCorruptRecord
	}
	responseBytes := make([]byte, responseSize)
	if _, err := io.ReadFull(stream, responseBytes); err != nil {
		return CustodyLedgerHead{}, err
	}
	if stream.Conn().RemotePeer() != policy.authorityPeer {
		return CustodyLedgerHead{}, ErrCustodyUnauthorized
	}
	var response custodyLedgerSyncResponse
	if err := json.Unmarshal(responseBytes, &response); err != nil {
		return CustodyLedgerHead{}, ErrCorruptRecord
	}
	if response.RootCID != policy.root || !bytes.Equal(response.Nonce, nonce) ||
		response.Version < localHead.Version ||
		(response.Version == 0) != (response.HeadCID == "") ||
		uint64(len(response.Statements)) != response.Version-localHead.Version {
		return CustodyLedgerHead{}, ErrCorruptRecord
	}
	freshnessBytes, err := custodyLedgerFreshnessBytes(custodyLedgerFreshnessPayload{
		RootCID: response.RootCID, Version: response.Version,
		HeadCID: response.HeadCID, Nonce: response.Nonce,
	})
	if err != nil || !ed25519.Verify(policy.authorityKey, freshnessBytes, response.Signature) {
		return CustodyLedgerHead{}, fmt.Errorf("%w: authority freshness proof invalid", ErrCorruptRecord)
	}
	if err := policy.appendCustodySuffixAtomically(ctx, response.Statements); err != nil {
		return CustodyLedgerHead{}, err
	}
	syncedHead, err := policy.Head(ctx)
	if err != nil {
		return CustodyLedgerHead{}, err
	}
	if syncedHead.Version != response.Version || syncedHead.HeadCID != response.HeadCID {
		return CustodyLedgerHead{}, fmt.Errorf("%w: synchronized ledger head mismatch", ErrCorruptRecord)
	}
	return syncedHead, nil
}

func (a *SignedCustodyAuthorizer) appendCustodySuffixAtomically(ctx context.Context, statements []CustodyStatement) error {
	if a == nil || a.store == nil || a.store.db == nil {
		return ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(statements) == 0 {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.store.mu.Lock()
	defer a.store.mu.Unlock()

	head, err := a.loadHead(ctx)
	if err != nil {
		return err
	}
	if head.Version > maxCustodyLedgerEvents ||
		uint64(len(statements)) > maxCustodyLedgerEvents-head.Version {
		return ErrCorruptRecord
	}
	if _, err := a.loadStatements(ctx); err != nil {
		return err
	}
	batch, err := a.store.db.Batch(ctx)
	if err != nil {
		return err
	}
	next := head
	for _, statement := range statements {
		if next.Version == ^uint64(0) {
			return ErrVersionExhausted
		}
		if err := a.verifyStatement(statement, next.Version+1, next.HeadCID); err != nil {
			return err
		}
		statementCID, encoded, err := custodyStatementCID(statement)
		if err != nil {
			return err
		}
		storedCID, err := a.store.putBlock(ctx, batch, encoded)
		if err != nil {
			return err
		}
		if storedCID != statementCID {
			return ErrCorruptRecord
		}
		if err := batch.Put(ctx, custodyLedgerEventKey(a.root, statement.Sequence), []byte(statementCID)); err != nil {
			return err
		}
		next = CustodyLedgerHead{RootCID: a.root, Version: statement.Sequence, HeadCID: statementCID}
	}
	encodedHead, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := batch.Put(ctx, custodyLedgerHeadKey(a.root), encodedHead); err != nil {
		return err
	}
	return batch.Commit(ctx)
}

// FreshSignedCustodyAuthorizer synchronizes with the pinned authority before
// every remote custody decision. It fails closed when freshness cannot be
// established, so an offline cache cannot authorize a stale remote recovery.
type FreshSignedCustodyAuthorizer struct {
	host      host.Host
	authority peer.AddrInfo
	policy    *SignedCustodyAuthorizer
	witness   RollbackWitness
}

// NewFreshSignedCustodyAuthorizer preserves authority-only freshness for legacy deployments.
// It does not protect against rollback of the authority ledger; use the WithWitness
// constructor for independently witnessed anti-rollback authorization.
func NewFreshSignedCustodyAuthorizer(h host.Host, authority peer.AddrInfo, policy *SignedCustodyAuthorizer) (*FreshSignedCustodyAuthorizer, error) {
	if h == nil || policy == nil || authority.ID == "" || authority.ID != policy.authorityPeer {
		return nil, ErrInvalidConfig
	}
	return &FreshSignedCustodyAuthorizer{host: h, authority: authority, policy: policy}, nil
}

// NewFreshSignedCustodyAuthorizerWithWitness requires both live authority
// synchronization and a nonce-verified high-water read from the pinned witness.
func NewFreshSignedCustodyAuthorizerWithWitness(h host.Host, authority peer.AddrInfo, policy *SignedCustodyAuthorizer, witness RollbackWitness) (*FreshSignedCustodyAuthorizer, error) {
	if h == nil || policy == nil || authority.ID == "" || authority.ID != policy.authorityPeer || witness == nil {
		return nil, ErrInvalidConfig
	}
	if err := witness.Validate(); err != nil {
		return nil, err
	}
	return &FreshSignedCustodyAuthorizer{host: h, authority: authority, policy: policy, witness: witness}, nil
}

func (a *FreshSignedCustodyAuthorizer) AuthorizeCustody(ctx context.Context, root RootCID, custodian peer.ID) error {
	if a == nil || a.policy == nil || root == "" || root != a.policy.root || custodian == "" {
		return ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := SyncCustodyLedger(ctx, a.host, a.authority, a.policy); err != nil {
		return fmt.Errorf("%w: custody authority freshness unavailable: %v", ErrCustodyUnauthorized, err)
	}
	if a.witness != nil {
		witnessHead, err := a.witness.ReadCheckpoint(ctx, root, a.policy.authorityPeer)
		if err != nil {
			return fmt.Errorf("%w: rollback witness unavailable: %v", ErrCustodyUnauthorized, err)
		}
		localHead, err := a.policy.Head(ctx)
		if err != nil {
			return err
		}
		if witnessHead.RootCID != root || witnessHead.AuthorityPeer != a.policy.authorityPeer ||
			witnessHead.Sequence != localHead.Version || witnessHead.HeadCID != localHead.HeadCID {
			return fmt.Errorf("%w: local custody head does not match witnessed high-water mark", ErrCustodyUnauthorized)
		}
	}
	return a.policy.AuthorizeCustody(ctx, root, custodian)
}
