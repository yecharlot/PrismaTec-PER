package per

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// ContentBlockStore stores immutable blocks under their content-derived CID.
// Implementations may be local or remote; a local implementation is not IPFS.
type ContentBlockStore interface {
	Put(context.Context, []byte) (ContentManifestCID, error)
	Get(context.Context, ContentManifestCID) ([]byte, error)
}

type FileContentStore struct {
	mu sync.RWMutex
	root string
}

func OpenFileContentStore(root string) (*FileContentStore, error) {
	if root == "" { return nil, ErrInvalidConfig }
	if err := os.MkdirAll(root, 0o700); err != nil { return nil, fmt.Errorf("per: create content store: %w", err) }
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 { return nil, ErrInvalidConfig }
	return &FileContentStore{root: root}, nil
}

func (s *FileContentStore) Put(ctx context.Context, data []byte) (ContentManifestCID, error) {
	if err := ctx.Err(); err != nil { return "", err }
	if s == nil || s.root == "" || len(data) == 0 { return "", ErrInvalidProposal }
	cid := ContentManifestCID(rawSHA256CID(data))
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := filepath.Join(s.root, string(cid)[1:3])
	if err := os.MkdirAll(dir, 0o700); err != nil { return "", fmt.Errorf("per: create content shard: %w", err) }
	target := filepath.Join(dir, string(cid))
	if existing, err := os.ReadFile(target); err == nil {
		if rawSHA256CID(existing) != string(cid) { return "", ErrInvalidContentManifest }
		return cid, nil
	} else if !errors.Is(err, os.ErrNotExist) { return "", fmt.Errorf("per: inspect content block: %w", err) }
	tmp, err := os.CreateTemp(dir, ".block-*")
	if err != nil { return "", fmt.Errorf("per: create content temporary: %w", err) }
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil { tmp.Close(); return "", err }
	if _, err := tmp.Write(data); err != nil { tmp.Close(); return "", fmt.Errorf("per: write content block: %w", err) }
	if err := tmp.Sync(); err != nil { tmp.Close(); return "", fmt.Errorf("per: sync content block: %w", err) }
	if err := tmp.Close(); err != nil { return "", err }
	if err := os.Rename(tmpName, target); err != nil {
		if existing, readErr := os.ReadFile(target); readErr == nil && rawSHA256CID(existing) == string(cid) { return cid, nil }
		return "", fmt.Errorf("per: publish content block: %w", err)
	}
	directory, err := os.Open(dir)
	if err != nil { return "", err }
	syncErr := directory.Sync()
	closeErr := directory.Close()
	if syncErr != nil { return "", syncErr }
	if closeErr != nil { return "", closeErr }
	return cid, nil
}

func (s *FileContentStore) Get(ctx context.Context, cid ContentManifestCID) ([]byte, error) {
	if err := ctx.Err(); err != nil { return nil, err }
	if s == nil || s.root == "" || !validRawSHA256CID(string(cid)) { return nil, ErrInvalidContentManifest }
	s.mu.RLock()
	defer s.mu.RUnlock()
	path := filepath.Join(s.root, string(cid)[1:3], string(cid))
	info, err := os.Lstat(path)
	if err != nil { return nil, err }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return nil, ErrInvalidContentManifest }
	data, err := os.ReadFile(path)
	if err != nil { return nil, err }
	if rawSHA256CID(data) != string(cid) { return nil, ErrInvalidContentManifest }
	return data, nil
}
