package per

import (
	"context"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// ContentBlockStore stores immutable blocks under their content-derived CID.
// Implementations may be local or remote; a local implementation is not IPFS.
type ContentBlockStore interface {
	Put(context.Context, []byte) (ContentCID, error)
	Get(context.Context, ContentCID) ([]byte, error)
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

func (s *FileContentStore) Put(ctx context.Context, data []byte) (ContentCID, error) {
	if err := ctx.Err(); err != nil { return "", err }
	if s == nil || s.root == "" || len(data) == 0 { return "", ErrInvalidProposal }
	data = append([]byte(nil), data...)
	cid := ContentCID(rawSHA256CID(data))
	s.mu.Lock()
	defer s.mu.Unlock()
	rootInfo, rootErr := os.Lstat(s.root)
	if rootErr != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 { return "", ErrInvalidConfig }
	dir := filepath.Join(s.root, string(cid)[1:3])
	_, dirStatErr := os.Lstat(dir)
	shardWasMissing := errors.Is(dirStatErr, os.ErrNotExist)
	if dirStatErr != nil && !shardWasMissing { return "", fmt.Errorf("per: inspect content shard: %w", dirStatErr) }
	if err := os.MkdirAll(dir, 0o700); err != nil { return "", fmt.Errorf("per: create content shard: %w", err) }
	if shardWasMissing { if err := syncContentDirectory(s.root); err != nil { return "", err } }
	shardInfo, shardErr := os.Lstat(dir)
	if shardErr != nil || !shardInfo.IsDir() || shardInfo.Mode()&os.ModeSymlink != 0 { return "", ErrInvalidContentManifest }
	target := filepath.Join(dir, string(cid))
	if info, statErr := os.Lstat(target); statErr == nil {
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return "", ErrInvalidContentManifest }
		existing, readErr := os.ReadFile(target)
		if readErr != nil || rawSHA256CID(existing) != string(cid) { return "", ErrInvalidContentManifest }
		return cid, nil
	} else if !errors.Is(statErr, os.ErrNotExist) { return "", fmt.Errorf("per: inspect content block: %w", statErr) }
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
	if err := syncContentDirectory(dir); err != nil { return "", err }
	return cid, nil
}

func syncContentDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil { return err }
	syncErr := directory.Sync()
	closeErr := directory.Close()
	if syncErr != nil { return syncErr }
	return closeErr
}

func (s *FileContentStore) Get(ctx context.Context, cid ContentCID) ([]byte, error) {
	if err := ctx.Err(); err != nil { return nil, err }
	if s == nil || s.root == "" || !validRawSHA256CID(string(cid)) { return nil, ErrInvalidContentManifest }
	s.mu.RLock()
	defer s.mu.RUnlock()
	rootInfo, rootErr := os.Lstat(s.root)
	if rootErr != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 { return nil, ErrInvalidContentManifest }
	dir := filepath.Join(s.root, string(cid)[1:3])
	shardInfo, shardErr := os.Lstat(dir)
	if shardErr != nil || !shardInfo.IsDir() || shardInfo.Mode()&os.ModeSymlink != 0 { return nil, ErrInvalidContentManifest }
	path := filepath.Join(dir, string(cid))
	info, err := os.Lstat(path)
	if err != nil { return nil, err }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 { return nil, ErrInvalidContentManifest }
	data, err := os.ReadFile(path)
	if err != nil { return nil, err }
	if rawSHA256CID(data) != string(cid) { return nil, ErrInvalidContentManifest }
	return data, nil
}


func loadVerifiedContentManifest(ctx context.Context, store ContentBlockStore, root RootCID, version uint64, cid ContentManifestCID) (ContentManifest, error) {
	if store == nil || !validRawSHA256CID(string(cid)) { return ContentManifest{}, ErrInvalidContentManifest }
	data, err := store.Get(ctx, ContentCID(cid))
	if err != nil { return ContentManifest{}, fmt.Errorf("%w: manifest block unavailable: %v", ErrInvalidContentManifest, err) }
	if rawSHA256CID(data) != string(cid) { return ContentManifest{}, ErrInvalidContentManifest }
	manifest, err := DecodeContentManifest(data)
	if err != nil { return ContentManifest{}, err }
	if manifest.RootCID != root || manifest.EntityVersion != version { return ContentManifest{}, ErrInvalidContentManifest }
	expected, err := manifest.CID()
	if err != nil || expected != cid { return ContentManifest{}, ErrInvalidContentManifest }
	for _, entry := range manifest.Entries {
		block, err := store.Get(ctx, entry.CID)
		if err != nil || uint64(len(block)) != entry.Size || rawSHA256CID(block) != string(entry.CID) {
			return ContentManifest{}, fmt.Errorf("%w: content block %q is unavailable or invalid", ErrInvalidContentManifest, entry.Path)
		}
	}
	if err := validateLispManifestRecords(ctx, store, &manifest); err != nil { return ContentManifest{}, err }
	return manifest, nil
}

func persistContentManifest(ctx context.Context, store ContentBlockStore, manifest ContentManifest) (ContentManifestCID, error) {
	if store == nil { return "", ErrInvalidConfig }
	if err := manifest.Validate(); err != nil { return "", err }
	for _, entry := range manifest.Entries {
		block, err := store.Get(ctx, entry.CID)
		if err != nil || uint64(len(block)) != entry.Size || rawSHA256CID(block) != string(entry.CID) {
			return "", fmt.Errorf("%w: content block %q must be stored before its manifest", ErrInvalidContentManifest, entry.Path)
		}
	}
	if err := validateLispManifestRecords(ctx, store, &manifest); err != nil { return "", err }
	data, err := manifest.CanonicalBytes()
	if err != nil { return "", err }
	expected, err := manifest.CID()
	if err != nil { return "", err }
	actual, err := store.Put(ctx, data)
	if err != nil { return "", err }
	if string(actual) != string(expected) { return "", ErrInvalidContentManifest }
	// Read-after-write verification prevents a weak adapter from claiming a CID
	// without making the corresponding immutable block retrievable.
	stored, err := store.Get(ctx, actual)
	if err != nil || !bytes.Equal(stored, data) { return "", ErrInvalidContentManifest }
	return expected, nil
}
