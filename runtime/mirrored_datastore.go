package per

import (
	"context"
	"errors"
	"fmt"\n\t"net/url"
	"sync"

	"github.com/cockroachdb/pebble/v2"
	datastore "github.com/ipfs/go-datastore"
	dsq "github.com/ipfs/go-datastore/query"
	pebbleds "github.com/ipfs/go-ds-pebble"
)

// MirrorCommitError means the authoritative datastore committed a batch but
// the local replica did not. The caller must not blindly retry the transition:
// the authoritative state may already have advanced.
type MirrorCommitError struct {
	Replica error
}

func (e *MirrorCommitError) Error() string {
	return fmt.Sprintf("per: authoritative datastore committed; local replica is stale: %v", e.Replica)
}

func (e *MirrorCommitError) Unwrap() error { return e.Replica }

// MirroredDatastore keeps Cloudflare (authoritative) and Pebble (local replica)
// usable through one datastore port. Writes commit remotely first, then locally.
// Reads prefer the authority and use Pebble only when the remote is unavailable.
// A remote not-found is authoritative and is never masked by stale local data.
//
// This is not a distributed transaction: if the remote commit succeeds and the
// local commit fails, MirrorCommitError explicitly reports partial completion.
type MirroredDatastore struct {
	authority datastore.Batching
	replica   datastore.Batching
	mu        sync.RWMutex
	closed    bool
}

func NewMirroredDatastore(authority, replica datastore.Batching) (*MirroredDatastore, error) {
	if authority == nil || replica == nil || authority == replica {
		return nil, ErrInvalidConfig
	}
	return &MirroredDatastore{authority: authority, replica: replica}, nil
}

// OpenMirroredIPFSStore opens a synced Pebble replica beside the authoritative
// remote datastore and attaches PER's full persistence engine to both.
func OpenMirroredIPFSStore(ctx context.Context, localPath string, authority datastore.Batching) (*IPFSStore, error) {
	if localPath == "" || authority == nil {
		return nil, ErrInvalidConfig
	}
	local, err := pebbleds.NewDatastore(localPath, pebbleds.WithPebbleWriteOptions(pebble.Sync))
	if err != nil {
		return nil, fmt.Errorf("per: open mirrored Pebble replica: %w", err)
	}
	mirror, err := NewMirroredDatastore(authority, local)
	if err != nil {
		_ = local.Close()
		return nil, err
	}
	return openIPFSStoreWithDatastore(ctx, mirror)
}

func (m *MirroredDatastore) checkOpen() error {
	if m == nil {
		return ErrInvalidConfig
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.closed {
		return errors.New("per: mirrored datastore is closed")
	}
	return nil
}

func (m *MirroredDatastore) Get(ctx context.Context, key datastore.Key) ([]byte, error) {
	if err := m.checkOpen(); err != nil { return nil, err }
	value, err := m.authority.Get(ctx, key)
	if err == nil || errors.Is(err, datastore.ErrNotFound) { return value, err }
	var transportErr *url.Error
	if !errors.As(err, &transportErr) { return nil, err }
	local, localErr := m.replica.Get(ctx, key)
	if localErr == nil { return local, nil }
	return nil, fmt.Errorf("per: authority transport failed (%v); local replica read failed (%w)", err, localErr)
}

func (m *MirroredDatastore) Has(ctx context.Context, key datastore.Key) (bool, error) {
	_, err := m.Get(ctx, key)
	if errors.Is(err, datastore.ErrNotFound) { return false, nil }
	return err == nil, err
}

func (m *MirroredDatastore) GetSize(ctx context.Context, key datastore.Key) (int, error) {
	value, err := m.Get(ctx, key)
	if err != nil { return -1, err }
	return len(value), nil
}

func (m *MirroredDatastore) Put(ctx context.Context, key datastore.Key, value []byte) error {
	batch, err := m.Batch(ctx)
	if err != nil { return err }
	if err := batch.Put(ctx, key, value); err != nil { return err }
	return batch.Commit(ctx)
}

func (m *MirroredDatastore) Delete(ctx context.Context, key datastore.Key) error {
	batch, err := m.Batch(ctx)
	if err != nil { return err }
	if err := batch.Delete(ctx, key); err != nil { return err }
	return batch.Commit(ctx)
}

func (m *MirroredDatastore) Sync(ctx context.Context, prefix datastore.Key) error {
	if err := m.checkOpen(); err != nil { return err }
	if err := m.authority.Sync(ctx, prefix); err != nil { return err }
	return m.replica.Sync(ctx, prefix)
}

func (m *MirroredDatastore) Close() error {
	if m == nil { return nil }
	m.mu.Lock()
	if m.closed { m.mu.Unlock(); return nil }
	m.closed = true
	m.mu.Unlock()
	return errors.Join(m.authority.Close(), m.replica.Close())
}

func (m *MirroredDatastore) Batch(ctx context.Context) (datastore.Batch, error) {
	if err := m.checkOpen(); err != nil { return nil, err }
	if err := ctx.Err(); err != nil { return nil, err }
	return &mirroredDatastoreBatch{store: m}, nil
}

type mirroredOperation struct {
	key    datastore.Key
	value  []byte
	delete bool
}

type mirroredDatastoreBatch struct {
	store     *MirroredDatastore
	mu        sync.Mutex
	ops       []mirroredOperation
	committed bool
}

func (b *mirroredDatastoreBatch) Put(ctx context.Context, key datastore.Key, value []byte) error {
	if err := ctx.Err(); err != nil { return err }
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.committed { return errors.New("per: mirrored batch already committed") }
	b.ops = append(b.ops, mirroredOperation{key: key, value: append([]byte(nil), value...)})
	return nil
}

func (b *mirroredDatastoreBatch) Delete(ctx context.Context, key datastore.Key) error {
	if err := ctx.Err(); err != nil { return err }
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.committed { return errors.New("per: mirrored batch already committed") }
	b.ops = append(b.ops, mirroredOperation{key: key, delete: true})
	return nil
}

func (b *mirroredDatastoreBatch) Commit(ctx context.Context) error {
	return b.commit(ctx, nil)
}

// CommitIf preserves Cloudflare's compare-and-swap checks on the authoritative
// side before any local replica write is attempted.
func (b *mirroredDatastoreBatch) CommitIf(ctx context.Context, checks []cloudflareKVCondition) error {
	return b.commit(ctx, checks)
}

func (b *mirroredDatastoreBatch) commit(ctx context.Context, checks []cloudflareKVCondition) error {
	if err := ctx.Err(); err != nil { return err }
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.committed { return errors.New("per: mirrored batch already committed") }
	b.committed = true

	apply := func(target datastore.Batching, conditional bool) error {
		batch, err := target.Batch(ctx)
		if err != nil { return err }
		for _, op := range b.ops {
			if op.delete { err = batch.Delete(ctx, op.key) } else { err = batch.Put(ctx, op.key, op.value) }
			if err != nil { return err }
		}
		if conditional {
			if guarded, ok := batch.(interface { CommitIf(context.Context, []cloudflareKVCondition) error }); ok {
				return guarded.CommitIf(ctx, checks)
			}
			if len(checks) != 0 { return errors.New("per: authoritative datastore does not support conditional commits") }
		}
		return batch.Commit(ctx)
	}

	if err := apply(b.store.authority, true); err != nil { return err }
	if err := apply(b.store.replica, false); err != nil { return &MirrorCommitError{Replica: err} }
	return nil
}

func (m *MirroredDatastore) Query(ctx context.Context, query dsq.Query) (dsq.Results, error) {
	if err := m.checkOpen(); err != nil { return nil, err }
	authoritative, authorityErr := m.authority.Query(ctx, query)
	if authorityErr != nil {
		var transportErr *url.Error
		if !errors.As(authorityErr, &transportErr) { return nil, authorityErr }
		local, localErr := m.replica.Query(ctx, query)
		if localErr != nil { return nil, fmt.Errorf("per: authority transport failed (%v); local replica query failed (%w)", authorityErr, localErr) }
		return local, nil
	}
	defer authoritative.Close()
	remoteEntries, err := authoritative.Rest()
	if err != nil { return nil, err }

	localResults, localErr := m.replica.Query(ctx, query)
	if localErr != nil { return nil, localErr }
	defer localResults.Close()
	localEntries, err := localResults.Rest()
	if err != nil { return nil, err }

	merged := make(map[string]dsq.Entry, len(remoteEntries)+len(localEntries))
	for _, entry := range localEntries { merged[entry.Key] = entry }
	for _, entry := range remoteEntries { merged[entry.Key] = entry }
	entries := make([]dsq.Entry, 0, len(merged))
	for _, entry := range merged { entries = append(entries, entry) }
	return dsq.NaiveQueryApply(query, dsq.ResultsWithEntries(query, entries)), nil
}

var _ datastore.Batching = (*MirroredDatastore)(nil)
var _ datastore.Batch = (*mirroredDatastoreBatch)(nil)
