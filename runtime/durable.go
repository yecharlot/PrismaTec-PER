// Package per provides a durable, single-writer journal for persistent entities.
//
// ES: FileStore es un adaptador local durable, no un mecanismo de consenso. Cada
// registro se añade como una línea JSON y se fuerza a disco antes de retornar.
// EN: FileStore is a durable local adapter, not a consensus mechanism. Each record is
// appended as one JSON line and synced before returning.
package per

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"strings"
)

// RecordReader loads the complete journal for one RootCID in commit order.
type RecordReader interface {
	Load(context.Context, RootCID) ([]Record, error)
}

// durableFile is the minimal file contract used by durable journals. Keeping the
// boundary explicit allows deterministic fault injection without changing production
// filesystem behavior; os.File satisfies this interface.
type durableFile interface {
	io.Reader
	io.Writer
	Sync() error
	Stat() (os.FileInfo, error)
	Truncate(int64) error
	Seek(int64, int) (int64, error)
	Close() error
}

// FileStore is a single-writer append-only journal protected by a kernel process lock.
// Use one FileStore instance per journal path; concurrent processes are rejected.
type FileStore struct {
	mu   sync.Mutex
	path string
	file durableFile
	lock *processLock
	seen map[string]string
}

// OpenFileStore opens or creates a journal. The parent directory is created if needed.
func OpenFileStore(path string) (*FileStore, error) {
	if path == "" {
		return nil, errors.New("per: journal path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("per: create journal directory: %w", err)
	}
	lock, err := acquireProcessLock(path + ".lock")
	if err != nil { return nil, err }
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		_ = lock.Close()
		return nil, fmt.Errorf("per: open journal: %w", err)
	}
	store := &FileStore{path:path, file:file, lock:lock, seen:make(map[string]string)}
	existing, err := os.ReadFile(path)
	if err != nil { file.Close(); lock.Close(); return nil, fmt.Errorf("per: read existing journal: %w", err) }
	if len(existing) > 0 && existing[len(existing)-1] != '\n' {
		file.Close()
		lock.Close()
		return nil, errors.New("per: journal has an incomplete final record")
	}
	scanner := bufio.NewScanner(strings.NewReader(string(existing)))
	scanner.Buffer(make([]byte,64*1024),16*1024*1024)
	for scanner.Scan() {
		var record Record
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil { file.Close(); lock.Close(); return nil, fmt.Errorf("per: decode existing journal: %w",err) }
		encoded, err := json.Marshal(record)
		if err != nil { file.Close(); lock.Close(); return nil, err }
		key := journalKey(record.Identity.RootCID,record.Evidence.TransitionID)
		if previous, exists := store.seen[key]; exists && previous != string(encoded) { file.Close(); lock.Close(); return nil, ErrJournalConflict }
		store.seen[key] = string(encoded)
	}
	if err := scanner.Err(); err != nil { file.Close(); lock.Close(); return nil, err }
	return store,nil
}

// Persist appends a record and fsyncs it before reporting success.
func (s *FileStore) Persist(ctx context.Context, record Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.persistLocked(ctx, record)
}

// persistLocked appends one record while the caller holds s.mu.
func (s *FileStore) persistLocked(ctx context.Context, record Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.file == nil {
		return errors.New("per: journal is closed")
	}
	data, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("per: encode journal record: %w", err)
	}
	data = append(data, '\n')
	key := journalKey(record.Identity.RootCID,record.Evidence.TransitionID)
	if previous, exists := s.seen[key]; exists {
		if previous == string(data[:len(data)-1]) { return nil }
		return ErrJournalConflict
	}
	info, err := s.file.Stat()
	if err != nil { return fmt.Errorf("per: inspect journal before append: %w", err) }
	start := info.Size()
	written, writeErr := s.file.Write(data)
	if writeErr != nil || written != len(data) {
		rollbackErr := s.rollbackAppend(start)
		if writeErr != nil { return fmt.Errorf("per: append journal record: %w (rollback: %v)", writeErr, rollbackErr) }
		return fmt.Errorf("per: append journal record: %w (rollback: %v)", io.ErrShortWrite, rollbackErr)
	}
	if err := s.file.Sync(); err != nil {
		rollbackErr := s.rollbackAppend(start)
		return fmt.Errorf("per: sync journal record: %w (rollback: %v)", err, rollbackErr)
	}
	s.seen[key] = string(data[:len(data)-1])
	return nil
}

// AppendVerifiedHistory atomically checks the current journal prefix and appends the
// missing suffix while holding the journal mutex. A concurrent synchronizer cannot
// interleave a different history between prefix validation and append.
func (s *FileStore) AppendVerifiedHistory(ctx context.Context, root RootCID, complete []Record) (int, error) {
	if err := ctx.Err(); err != nil { return 0, err }
	if root == "" || len(complete) == 0 { return 0, ErrInvalidJournal }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil { return 0, errors.New("per: journal is closed") }
	local, err := s.loadLocked(ctx, root)
	if err != nil { return 0, err }
	if len(local) > len(complete) { return 0, ErrHistoryDivergence }
	for i := range local {
		if !recordsEqual(local[i], complete[i]) { return 0, ErrHistoryDivergence }
	}
	for i := range complete {
		if complete[i].Identity.RootCID != root || complete[i].Evidence.RootCID != root {
			return 0, ErrIdentityMismatch
		}
	}
	appended := 0
	for _, record := range complete[len(local):] {
		if err := s.persistLocked(ctx, record); err != nil { return appended, err }
		appended++
	}
	return appended, nil
}

// Load reads and decodes all records for root. A truncated final line is rejected.
func (s *FileStore) Load(ctx context.Context, root RootCID) ([]Record, error) {
	if err := ctx.Err(); err != nil { return nil, err }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil { return nil, errors.New("per: journal is closed") }
	return s.loadLocked(ctx, root)
}

// loadLocked reads the journal while the caller holds s.mu.
func (s *FileStore) loadLocked(ctx context.Context, root RootCID) ([]Record, error) {
	if _, err := s.file.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("per: seek journal: %w", err)
	}
	defer s.file.Seek(0, io.SeekEnd)
	scanner := bufio.NewScanner(s.file)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var records []Record
	line := 0
	for scanner.Scan() {
		line++
		if err := ctx.Err(); err != nil { return nil, err }
		var record Record
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			return nil, fmt.Errorf("per: decode journal line %d: %w", line, err)
		}
		if record.Identity.RootCID == root { records = append(records, record) }
	}
	if err := scanner.Err(); err != nil { return nil, fmt.Errorf("per: read journal: %w", err) }
	return records, nil
}

// Close flushes and closes the journal. A closed store cannot be reused.
func (s *FileStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	syncErr := s.file.Sync()
	closeErr := s.file.Close()
	s.file = nil
	lockErr := s.lock.Close()
	s.lock = nil
	return errors.Join(syncErr, closeErr, lockErr)
}


func journalKey(root RootCID, transitionID string) string {
	return string(root) + "\x00" + transitionID
}

func (s *FileStore) rollbackAppend(size int64) error {
	if err := s.file.Truncate(size); err != nil { return err }
	if _, err := s.file.Seek(0, io.SeekEnd); err != nil { return err }
	return s.file.Sync()
}
