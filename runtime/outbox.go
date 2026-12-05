// Package per implements a durable replication outbox for persistent entities.
//
// ES: El outbox registra primero el trabajo pendiente en disco. La confirmación
// remota se registra después; un reinicio puede repetir entregas de forma idempotente.
// EN: The outbox durably records pending work before delivery. Remote acknowledgement
// is recorded afterward; restart may safely redeliver through an idempotent adapter.
package per

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"path/filepath"
	"sync"
)

const (
	outboxEnqueue = "enqueue"
	outboxAck     = "ack"
)

type outboxEvent struct {
	Kind         string  `json:"kind"`
	Record       *Record `json:"record,omitempty"`
	RootCID      RootCID `json:"root_cid,omitempty"`
	TransitionID string  `json:"transition_id,omitempty"`
	EvidenceHash string  `json:"evidence_hash,omitempty"`
}

// FileOutbox is a single-writer durable queue protected by a kernel process lock.
// Use one instance per path. The lock is local-host coordination, not distributed consensus.
type FileOutbox struct {
	mu          sync.Mutex
	file        *os.File
	lock        *processLock
	pending     map[string]Record
	acknowledged map[string]string
	order       []string
}

// OpenFileOutbox opens or creates an append-only outbox journal.
func OpenFileOutbox(path string) (*FileOutbox, error) {
	if path == "" {
		return nil, errors.New("per: outbox path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("per: create outbox directory: %w", err)
	}
	lock, err := acquireProcessLock(path + ".lock")
	if err != nil { return nil, err }
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		_ = lock.Close()
		return nil, fmt.Errorf("per: open outbox: %w", err)
	}
	outbox := &FileOutbox{
		file: file, lock: lock, pending: make(map[string]Record),
		acknowledged: make(map[string]string),
	}
	if err := outbox.load(); err != nil {
		_ = file.Close()
		_ = lock.Close()
		return nil, err
	}
	return outbox, nil
}

func (o *FileOutbox) load() error {
	info, err := o.file.Stat()
	if err != nil {
		return fmt.Errorf("per: inspect outbox: %w", err)
	}
	if info.Size() > 0 {
		var last [1]byte
		if _, err := o.file.ReadAt(last[:], info.Size()-1); err != nil {
			return fmt.Errorf("per: inspect outbox tail: %w", err)
		}
		if last[0] != '\n' {
			return errors.New("per: outbox has an incomplete final event")
		}
	}
	if _, err := o.file.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("per: seek outbox: %w", err)
	}
	scanner := bufio.NewScanner(o.file)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	line := 0
	for scanner.Scan() {
		line++
		var event outboxEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			return fmt.Errorf("per: decode outbox line %d: %w", line, err)
		}
		switch event.Kind {
		case outboxEnqueue:
			if event.Record == nil || event.Record.Evidence.TransitionID == "" ||
				event.Record.Identity.RootCID == "" || event.Record.Evidence.Hash == "" {
				return fmt.Errorf("per: invalid outbox enqueue at line %d", line)
			}
			key := journalKey(event.Record.Identity.RootCID, event.Record.Evidence.TransitionID)
			if acknowledged, ok := o.acknowledged[key]; ok {
				if acknowledged != event.Record.Evidence.Hash {
					return ErrJournalConflict
				}
				continue
			}
			if previous, ok := o.pending[key]; ok {
				if previous.Evidence.Hash != event.Record.Evidence.Hash {
					return ErrJournalConflict
				}
				continue
			}
			o.pending[key] = *event.Record
			o.order = append(o.order, key)
		case outboxAck:
			if event.RootCID == "" || event.TransitionID == "" || event.EvidenceHash == "" {
				return fmt.Errorf("per: invalid outbox acknowledgement at line %d", line)
			}
			key := journalKey(event.RootCID, event.TransitionID)
			if previous, ok := o.acknowledged[key]; ok {
				if previous != event.EvidenceHash {
					return ErrJournalConflict
				}
				continue
			}
			pending, ok := o.pending[key]
			if !ok || pending.Evidence.Hash != event.EvidenceHash {
				return fmt.Errorf("%w: acknowledgement has no matching enqueue", ErrInvalidJournal)
			}
			delete(o.pending, key)
			o.acknowledged[key] = event.EvidenceHash
		default:
			return fmt.Errorf("per: unknown outbox event %q at line %d", event.Kind, line)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("per: read outbox: %w", err)
	}
	_, err = o.file.Seek(0, io.SeekEnd)
	return err
}

// Enqueue durably records a transition before any remote delivery is attempted.
func (o *FileOutbox) Enqueue(ctx context.Context, record Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if record.Identity.RootCID == "" || record.Evidence.TransitionID == "" || record.Evidence.Hash == "" {
		return ErrInvalidProposal
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.file == nil {
		return errors.New("per: outbox is closed")
	}
	key := journalKey(record.Identity.RootCID, record.Evidence.TransitionID)
	if acknowledged, ok := o.acknowledged[key]; ok {
		if acknowledged == record.Evidence.Hash {
			return nil
		}
		return ErrJournalConflict
	}
	if previous, ok := o.pending[key]; ok {
		if previous.Evidence.Hash == record.Evidence.Hash {
			return nil
		}
		return ErrJournalConflict
	}
	copyRecord, err := cloneRecord(record)
	if err != nil {
		return err
	}
	if err := o.append(outboxEvent{Kind: outboxEnqueue, Record: &copyRecord}); err != nil {
		return err
	}
	o.pending[key] = copyRecord
	o.order = append(o.order, key)
	return nil
}

// Pending returns pending records in their original enqueue order.
func (o *FileOutbox) Pending(ctx context.Context) ([]Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.file == nil {
		return nil, errors.New("per: outbox is closed")
	}
	records := make([]Record, 0, len(o.pending))
	for _, key := range o.order {
		if record, ok := o.pending[key]; ok {
			copyRecord, err := cloneRecord(record)
			if err != nil {
				return nil, err
			}
			records = append(records, copyRecord)
		}
	}
	// Preserve causal delivery order when recovery discovers an earlier record
	// after a later transition was already queued.
	sort.SliceStable(records, func(i, j int) bool {
		if records[i].Identity.RootCID != records[j].Identity.RootCID {
			return records[i].Identity.RootCID < records[j].Identity.RootCID
		}
		return records[i].Evidence.ToVersion < records[j].Evidence.ToVersion
	})
	return records, nil
}

// Acknowledge durably records successful delivery. Repeated acknowledgements are safe.
func (o *FileOutbox) Acknowledge(ctx context.Context, record Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.file == nil {
		return errors.New("per: outbox is closed")
	}
	key := journalKey(record.Identity.RootCID, record.Evidence.TransitionID)
	if previous, ok := o.acknowledged[key]; ok {
		if previous == record.Evidence.Hash {
			return nil
		}
		return ErrJournalConflict
	}
	pending, ok := o.pending[key]
	if !ok || pending.Evidence.Hash != record.Evidence.Hash {
		return ErrJournalConflict
	}
	event := outboxEvent{
		Kind: outboxAck, RootCID: record.Identity.RootCID,
		TransitionID: record.Evidence.TransitionID, EvidenceHash: record.Evidence.Hash,
	}
	if err := o.append(event); err != nil {
		return err
	}
	delete(o.pending, key)
	o.acknowledged[key] = record.Evidence.Hash
	return nil
}

func (o *FileOutbox) append(event outboxEvent) error {
	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("per: encode outbox event: %w", err)
	}
	data = append(data, '\n')
	info, err := o.file.Stat()
	if err != nil {
		return err
	}
	start := info.Size()
	written, writeErr := o.file.Write(data)
	if writeErr != nil || written != len(data) {
		rollbackErr := o.rollback(start)
		if writeErr != nil {
			return fmt.Errorf("per: append outbox: %w (rollback: %v)", writeErr, rollbackErr)
		}
		return fmt.Errorf("per: append outbox: %w (rollback: %v)", io.ErrShortWrite, rollbackErr)
	}
	if err := o.file.Sync(); err != nil {
		rollbackErr := o.rollback(start)
		return fmt.Errorf("per: sync outbox: %w (rollback: %v)", err, rollbackErr)
	}
	return nil
}

func (o *FileOutbox) rollback(size int64) error {
	if err := o.file.Truncate(size); err != nil {
		return err
	}
	if _, err := o.file.Seek(0, io.SeekEnd); err != nil {
		return err
	}
	return o.file.Sync()
}

// Close flushes and closes the outbox.
func (o *FileOutbox) Close() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.file == nil {
		return nil
	}
	if err := o.file.Sync(); err != nil {
		return err
	}
	closeErr := o.file.Close()
	o.file = nil
	lockErr := o.lock.Close()
	o.lock = nil
	return errors.Join(closeErr, lockErr)
}

func cloneRecord(record Record) (Record, error) {
	encoded, err := json.Marshal(record)
	if err != nil {
		return Record{}, err
	}
	var copied Record
	if err := json.Unmarshal(encoded, &copied); err != nil {
		return Record{}, err
	}
	return copied, nil
}

// FileOutboxReplicator makes replication restart-recoverable.
// The downstream adapter MUST be idempotent by RootCID + TransitionID + Evidence.Hash.
type FileOutboxReplicator struct {
	outbox   *FileOutbox
	downstream Replicator
	flushMu  sync.Mutex
}

// NewFileOutboxReplicator composes a durable outbox with a downstream replicator.
func NewFileOutboxReplicator(outbox *FileOutbox, downstream Replicator) (*FileOutboxReplicator, error) {
	if outbox == nil || downstream == nil {
		return nil, ErrInvalidConfig
	}
	return &FileOutboxReplicator{outbox: outbox, downstream: downstream}, nil
}

// Replicate queues durably, delivers, and acknowledges one record.
func (r *FileOutboxReplicator) Replicate(ctx context.Context, record Record) error {
	if err := r.outbox.Enqueue(ctx, record); err != nil {
		return err
	}
	return r.flush(ctx)
}

// Reconcile reconstructs missing queue entries from the authoritative local journal,
// then retries every unacknowledged record. It closes the crash gap between local
// journal persistence and the first outbox write.
func (r *FileOutboxReplicator) Reconcile(ctx context.Context, records []Record) error {
	for _, record := range records {
		if err := r.outbox.Enqueue(ctx, record); err != nil {
			return fmt.Errorf("per: reconcile outbox enqueue %s: %w", record.Evidence.TransitionID, err)
		}
	}
	return r.flush(ctx)
}

func (r *FileOutboxReplicator) flush(ctx context.Context) error {
	r.flushMu.Lock()
	defer r.flushMu.Unlock()
	pending, err := r.outbox.Pending(ctx)
	if err != nil {
		return err
	}
	for _, record := range pending {
		if err := r.downstream.Replicate(ctx, record); err != nil {
			return fmt.Errorf("per: deliver outbox transition %s: %w", record.Evidence.TransitionID, err)
		}
		if err := r.outbox.Acknowledge(ctx, record); err != nil {
			return fmt.Errorf("per: acknowledge outbox transition %s: %w", record.Evidence.TransitionID, err)
		}
	}
	return nil
}

// DurableReconciliation marks this adapter as restart-recoverable: queue entries and
// acknowledgements are persisted by FileOutbox before/after downstream delivery.
func (r *FileOutboxReplicator) DurableReconciliation() {}
