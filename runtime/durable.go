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
)

// RecordReader loads the complete journal for one RootCID in commit order.
type RecordReader interface {
	Load(context.Context, RootCID) ([]Record, error)
}

// FileStore is a single-process, single-writer append-only journal.
// Use one FileStore instance per journal path in a process.
type FileStore struct {
	mu   sync.Mutex
	path string
	file *os.File
}

// OpenFileStore opens or creates a journal. The parent directory is created if needed.
func OpenFileStore(path string) (*FileStore, error) {
	if path == "" {
		return nil, errors.New("per: journal path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("per: create journal directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("per: open journal: %w", err)
	}
	return &FileStore{path: path, file: file}, nil
}

// Persist appends a record and fsyncs it before reporting success.
func (s *FileStore) Persist(ctx context.Context, record Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("per: encode journal record: %w", err)
	}
	data = append(data, '\n')
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return errors.New("per: journal is closed")
	}
	if _, err := s.file.Write(data); err != nil {
		return fmt.Errorf("per: append journal record: %w", err)
	}
	if err := s.file.Sync(); err != nil {
		return fmt.Errorf("per: sync journal record: %w", err)
	}
	return nil
}

// Load reads and decodes all records for root. A truncated final line is rejected.
func (s *FileStore) Load(ctx context.Context, root RootCID) ([]Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil, errors.New("per: journal is closed")
	}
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
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var record Record
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			return nil, fmt.Errorf("per: decode journal line %d: %w", line, err)
		}
		if record.Identity.RootCID == root {
			records = append(records, record)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("per: read journal: %w", err)
	}
	return records, nil
}

// Close flushes and closes the journal. A closed store cannot be reused.
func (s *FileStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	if err := s.file.Sync(); err != nil {
		return err
	}
	err := s.file.Close()
	s.file = nil
	return err
}
