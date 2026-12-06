package per

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// SQLiteStore implements atomic transition persistence, history recovery, and a
// durable outbox using one SQLite database. The caller owns the *sql.DB lifecycle.
// SQLite serializes writers. For multi-process deployments, configure WAL and a
// busy timeout in the SQLite DSN; keep records and outbox in this same database.
type SQLiteStore struct { db *sql.DB }

func NewSQLiteStore(ctx context.Context, db *sql.DB) (*SQLiteStore, error) {
	if db == nil { return nil, ErrInvalidConfig }
	store := &SQLiteStore{db: db}
	if err := store.Initialize(ctx); err != nil { return nil, err }
	return store, nil
}

// Initialize creates the durable schema and indexes. Safe to call at startup.
func (s *SQLiteStore) Initialize(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS per_records (
			root_cid TEXT NOT NULL, version INTEGER NOT NULL, record_json BLOB NOT NULL,
			evidence_hash TEXT NOT NULL, created_at_ns INTEGER NOT NULL,
			PRIMARY KEY(root_cid, version), UNIQUE(root_cid, evidence_hash)
		)`,
		`CREATE TABLE IF NOT EXISTS per_outbox (
			id TEXT PRIMARY KEY, root_cid TEXT NOT NULL, sequence INTEGER NOT NULL,
			message_json BLOB NOT NULL, created_at_ns INTEGER NOT NULL,
			attempts INTEGER NOT NULL DEFAULT 0, last_error TEXT NOT NULL DEFAULT '',
			next_attempt_ns INTEGER NOT NULL DEFAULT 0, lease_owner TEXT NOT NULL DEFAULT '',
			lease_until_ns INTEGER NOT NULL DEFAULT 0, acked_at_ns INTEGER
		)`,
		`CREATE INDEX IF NOT EXISTS idx_per_outbox_ready ON per_outbox(acked_at_ns, next_attempt_ns, lease_until_ns, root_cid, sequence)`,
		`CREATE INDEX IF NOT EXISTS idx_per_records_root_version ON per_records(root_cid, version)`,
	}
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("per: initialize SQLite store: %w", err)
		}
	}
	return nil
}

// PersistWithOutbox commits the causal record and its delivery envelope atomically.
func (s *SQLiteStore) PersistWithOutbox(ctx context.Context, record Record, message OutboxMessage) error {
	if record.Identity.RootCID == "" || message.ID == "" ||
		message.RootCID != record.Identity.RootCID ||
		message.Sequence != record.Snapshot.Version ||
		message.Record.Evidence.Hash != record.Evidence.Hash {
		return ErrCorruptRecord
	}
	recordJSON, err := json.Marshal(record)
	if err != nil { return err }
	message.Record = record
	messageJSON, err := json.Marshal(message)
	if err != nil { return err }

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil { return err }
	defer tx.Rollback()
	now := time.Now().UTC().UnixNano()
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO per_records(root_cid,version,record_json,evidence_hash,created_at_ns) VALUES(?,?,?,?,?)`,
		string(record.Identity.RootCID), record.Snapshot.Version, recordJSON, record.Evidence.Hash, now); err != nil {
		return fmt.Errorf("per: insert transition record: %w", err)
	}
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO per_outbox(id,root_cid,sequence,message_json,created_at_ns) VALUES(?,?,?,?,?)`,
		message.ID, string(message.RootCID), message.Sequence, messageJSON, now); err != nil {
		return fmt.Errorf("per: insert outbox message: %w", err)
	}
	if err = tx.Commit(); err != nil { return fmt.Errorf("per: commit transition and outbox: %w", err) }
	return nil
}

// LoadRecords returns the complete committed history in causal sequence.
func (s *SQLiteStore) LoadRecords(ctx context.Context, root RootCID) ([]Record, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT record_json FROM per_records WHERE root_cid=? ORDER BY version ASC`, string(root))
	if err != nil { return nil, err }
	defer rows.Close()
	var records []Record
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil { return nil, err }
		var record Record
		if err := json.Unmarshal(payload, &record); err != nil {
			return nil, fmt.Errorf("%w: decode record: %v", ErrCorruptRecord, err)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil { return nil, err }
	return records, nil
}

// Claim leases ready messages atomically. An earlier unacknowledged sequence blocks
// later messages for the same RootCID, even while leased or waiting for retry.
func (s *SQLiteStore) Claim(ctx context.Context, worker string, limit int, lease time.Duration) ([]OutboxMessage, error) {
	if worker == "" || limit <= 0 || lease <= 0 { return nil, ErrInvalidOutboxClaim }
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil { return nil, err }
	defer tx.Rollback()
	now := time.Now().UTC()
	nowNS, untilNS := now.UnixNano(), now.Add(lease).UnixNano()
	rows, err := tx.QueryContext(ctx, `SELECT id,message_json,attempts,last_error FROM per_outbox o
		WHERE acked_at_ns IS NULL AND next_attempt_ns<=? AND (lease_until_ns=0 OR lease_until_ns<=?)
		AND NOT EXISTS (SELECT 1 FROM per_outbox prior WHERE prior.root_cid=o.root_cid
			AND prior.sequence<o.sequence AND prior.acked_at_ns IS NULL)
		ORDER BY o.created_at_ns,o.root_cid,o.sequence LIMIT ?`, nowNS, nowNS, limit)
	if err != nil { return nil, err }
	type candidate struct { id string; payload []byte; attempts uint32; lastError string }
	var candidates []candidate
	for rows.Next() {
		var item candidate
		var attempts int64
		if err := rows.Scan(&item.id, &item.payload, &attempts, &item.lastError); err != nil {
			rows.Close(); return nil, err
		}
		if attempts < 0 { rows.Close(); return nil, ErrCorruptRecord }
		item.attempts = uint32(attempts)
		candidates = append(candidates, item)
	}
	if err := rows.Err(); err != nil { rows.Close(); return nil, err }
	if err := rows.Close(); err != nil { return nil, err }

	claimed := make([]OutboxMessage, 0, len(candidates))
	for _, item := range candidates {
		result, err := tx.ExecContext(ctx, `UPDATE per_outbox SET lease_owner=?,lease_until_ns=?
			WHERE id=? AND acked_at_ns IS NULL AND (lease_until_ns=0 OR lease_until_ns<=?)`,
			worker, untilNS, item.id, nowNS)
		if err != nil { return nil, err }
		changed, err := result.RowsAffected()
		if err != nil { return nil, err }
		if changed != 1 { continue }
		var message OutboxMessage
		if err := json.Unmarshal(item.payload, &message); err != nil {
			return nil, fmt.Errorf("%w: decode outbox: %v", ErrCorruptRecord, err)
		}
		message.Attempts, message.LastError = item.attempts, item.lastError
		claimed = append(claimed, message)
	}
	if err := tx.Commit(); err != nil { return nil, err }
	return claimed, nil
}

// Ack succeeds only while the caller owns an unexpired lease.
func (s *SQLiteStore) Ack(ctx context.Context, id, worker string) error {
	now := time.Now().UTC().UnixNano()
	result, err := s.db.ExecContext(ctx, `UPDATE per_outbox SET acked_at_ns=?,lease_owner='',lease_until_ns=0
		WHERE id=? AND lease_owner=? AND lease_until_ns>? AND acked_at_ns IS NULL`, now, id, worker, now)
	if err != nil { return err }
	changed, err := result.RowsAffected()
	if err != nil { return err }
	if changed != 1 { return ErrOutboxLeaseLost }
	return nil
}

// Retry releases an owned lease, retaining the stable message ID and payload.
func (s *SQLiteStore) Retry(ctx context.Context, id, worker string, next time.Time, message string) error {
	now := time.Now().UTC().UnixNano()
	result, err := s.db.ExecContext(ctx, `UPDATE per_outbox SET attempts=attempts+1,last_error=?,
		next_attempt_ns=?,lease_owner='',lease_until_ns=0
		WHERE id=? AND lease_owner=? AND lease_until_ns>? AND acked_at_ns IS NULL`,
		message, next.UTC().UnixNano(), id, worker, now)
	if err != nil { return err }
	changed, err := result.RowsAffected()
	if err != nil { return err }
	if changed != 1 { return ErrOutboxLeaseLost }
	return nil
}

// PendingCount reports durable messages that have not yet been acknowledged.
func (s *SQLiteStore) PendingCount(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM per_outbox WHERE acked_at_ns IS NULL`).Scan(&count)
	return count, err
}

var _ Persister = (*SQLiteStore)(nil)
var _ AtomicOutboxPersister = (*SQLiteStore)(nil)
var _ OutboxStore = (*SQLiteStore)(nil)
var _ RecordLoader = (*SQLiteStore)(nil)
