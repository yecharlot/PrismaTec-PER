package per

import (
	"context"
	"encoding/json"
	"fmt"
)

// appendWitnessed serializes the authority write path across local processes
// sharing the store. It advances the external high-water mark before committing
// the local head. If the local commit is interrupted, the witness is ahead and
// all witnessed authorization fails closed; retrying the exact same statement
// is idempotent and completes the local commit.
func (a *SignedCustodyAuthorizer) appendWitnessed(ctx context.Context, statement CustodyStatement) (CustodyLedgerHead, error) {
	if a == nil || a.store == nil || a.store.db == nil || a.witness == nil ||
		len(a.authorityPrivateKey) != 64 {
		return CustodyLedgerHead{}, ErrInvalidConfig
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
	if head.Version >= maxCustodyLedgerEvents {
		return CustodyLedgerHead{}, ErrCorruptRecord
	}
	if _, err := a.loadStatements(ctx); err != nil {
		return CustodyLedgerHead{}, err
	}
	// A caller may lose the response after the local batch commits. Treat an
	// exact retry as success only when the current durable head is that event
	// and the witness independently confirms the same tuple.
	if statement.Sequence == head.Version && head.Version > 0 {
		retryCID, _, err := custodyStatementCID(statement)
		if err != nil {
			return CustodyLedgerHead{}, err
		}
		if retryCID != head.HeadCID {
			return CustodyLedgerHead{}, ErrCorruptRecord
		}
		if err := a.verifyStatement(statement, head.Version, statement.PreviousCID); err != nil {
			return CustodyLedgerHead{}, err
		}
		if err := a.witness.PublishCheckpoint(ctx, a.root, a.authorityPeer, head, a.authorityPrivateKey); err != nil {
			return CustodyLedgerHead{}, fmt.Errorf("per: retry custody checkpoint acknowledgement: %w", err)
		}
		return head, nil
	}
	if statement.Sequence <= head.Version {
		return CustodyLedgerHead{}, ErrCorruptRecord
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
	next := CustodyLedgerHead{RootCID: a.root, Version: statement.Sequence, HeadCID: statementCID}

	// Witness first: an acknowledged authority event must already be protected
	// by the independent monotonic failure domain. A crash after this point
	// leaves the witness ahead, which is deliberately fail-closed and retryable.
	if err := a.witness.PublishCheckpoint(ctx, a.root, a.authorityPeer, next, a.authorityPrivateKey); err != nil {
		return CustodyLedgerHead{}, fmt.Errorf("per: custody checkpoint pending witness acknowledgement: %w", err)
	}

	encodedHead, err := json.Marshal(next)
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
		return CustodyLedgerHead{}, fmt.Errorf("per: witnessed checkpoint committed but local ledger commit is pending: %w", err)
	}
	return next, nil
}
