package per

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	datastore "github.com/ipfs/go-datastore"
	"github.com/ipfs/go-datastore/query"
)

const backupFormatVersion = 1

// BackupEntry is one exact key/value pair from the PER datastore.
// Values are encoded as base64 by encoding/json.
type BackupEntry struct {
	Key   string `json:"key"`
	Value []byte `json:"value"`
}

type backupPayload struct {
	FormatVersion int           `json:"format_version"`
	StoreSchema   int           `json:"store_schema"`
	Entries       []BackupEntry `json:"entries"`
}

type backupArchive struct {
	Payload backupPayload `json:"payload"`
	SHA256  string         `json:"sha256"`
}

// BackupManifest describes a verified export without exposing its contents.
type BackupManifest struct {
	FormatVersion int    `json:"format_version"`
	StoreSchema   int    `json:"store_schema"`
	EntryCount    int    `json:"entry_count"`
	SHA256        string `json:"sha256"`
}

// ExportBackup writes a consistent, integrity-checked logical backup.
// The store lock serializes the export against every PER datastore mutation.
// The archive includes CID blocks, indexes, private-block metadata and mutable
// outbox state. Treat it as sensitive: private ciphertext and application data
// may be present in the archive.
func (s *IPFSStore) ExportBackup(ctx context.Context, dst io.Writer) (BackupManifest, error) {
	if s == nil || s.db == nil || dst == nil {
		return BackupManifest{}, ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return BackupManifest{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := readBackupEntries(ctx, s.db)
	if err != nil {
		return BackupManifest{}, err
	}
	if err := verifyBackupEntries(entries); err != nil {
		return BackupManifest{}, err
	}
	payload := backupPayload{FormatVersion: backupFormatVersion, StoreSchema: ipfsStoreSchema, Entries: entries}
	digest, err := backupDigest(payload)
	if err != nil {
		return BackupManifest{}, err
	}
	archive := backupArchive{Payload: payload, SHA256: digest}
	if err := json.NewEncoder(dst).Encode(archive); err != nil {
		return BackupManifest{}, fmt.Errorf("per: write backup archive: %w", err)
	}
	return BackupManifest{FormatVersion: backupFormatVersion, StoreSchema: ipfsStoreSchema, EntryCount: len(entries), SHA256: digest}, nil
}

// RestoreBackup validates the complete archive in an isolated temporary PER
// store before writing anything to the destination. The destination must be a
// newly initialized, otherwise-empty IPFSStore. It never merges or overwrites.
func (s *IPFSStore) RestoreBackup(ctx context.Context, src io.Reader) (BackupManifest, error) {
	if s == nil || s.db == nil || src == nil {
		return BackupManifest{}, ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return BackupManifest{}, err
	}

	decoder := json.NewDecoder(src)
	decoder.DisallowUnknownFields()
	var archive backupArchive
	if err := decoder.Decode(&archive); err != nil {
		return BackupManifest{}, fmt.Errorf("per: decode backup archive: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return BackupManifest{}, fmt.Errorf("%w: trailing backup data", ErrCorruptRecord)
		}
		return BackupManifest{}, fmt.Errorf("per: decode backup trailer: %w", err)
	}
	if archive.Payload.FormatVersion != backupFormatVersion || archive.Payload.StoreSchema != ipfsStoreSchema {
		return BackupManifest{}, fmt.Errorf("%w: unsupported backup format or store schema", ErrCorruptRecord)
	}
	if err := verifyBackupEntries(archive.Payload.Entries); err != nil {
		return BackupManifest{}, err
	}
	digest, err := backupDigest(archive.Payload)
	if err != nil {
		return BackupManifest{}, err
	}
	if archive.SHA256 == "" || !strings.EqualFold(archive.SHA256, digest) {
		return BackupManifest{}, fmt.Errorf("%w: backup checksum mismatch", ErrCorruptRecord)
	}

	// Verify semantic relationships using the actual PER recovery/read paths,
	// but do so before touching the caller's destination.
	tempDir, err := os.MkdirTemp("", "per-backup-verify-*")
	if err != nil {
		return BackupManifest{}, fmt.Errorf("per: create isolated restore verifier: %w", err)
	}
	defer os.RemoveAll(tempDir)
	verifier, err := OpenIPFSStore(tempDir)
	if err != nil {
		return BackupManifest{}, err
	}
	if err := writeBackupEntries(ctx, verifier.db, archive.Payload.Entries); err != nil {
		_ = verifier.Close()
		return BackupManifest{}, err
	}
	verifyErr := verifier.verifyContents(ctx)
	closeErr := verifier.Close()
	if verifyErr != nil {
		return BackupManifest{}, fmt.Errorf("per: backup semantic verification: %w", verifyErr)
	}
	if closeErr != nil {
		return BackupManifest{}, closeErr
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	existing, err := readBackupEntries(ctx, s.db)
	if err != nil {
		return BackupManifest{}, err
	}
	if len(existing) != 1 || existing[0].Key != "/per/schema" || string(existing[0].Value) != fmt.Sprint(ipfsStoreSchema) {
		return BackupManifest{}, fmt.Errorf("%w: restore destination is not empty", ErrInvalidConfig)
	}
	if err := writeBackupEntries(ctx, s.db, archive.Payload.Entries); err != nil {
		return BackupManifest{}, fmt.Errorf("per: commit restored backup: %w", err)
	}
	if err := s.verifyContents(ctx); err != nil {
		// The isolated verification should make this unreachable unless the
		// destination datastore failed or changed unexpectedly during commit.
		return BackupManifest{}, fmt.Errorf("per: restored destination verification failed: %w", err)
	}
	return BackupManifest{FormatVersion: backupFormatVersion, StoreSchema: ipfsStoreSchema, EntryCount: len(archive.Payload.Entries), SHA256: digest}, nil
}

func backupDigest(payload backupPayload) (string, error) {
	canonical, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func readBackupEntries(ctx context.Context, db datastore.Datastore) ([]BackupEntry, error) {
	results, err := db.Query(ctx, query.Query{Prefix: "/"})
	if err != nil {
		return nil, fmt.Errorf("per: enumerate datastore for backup: %w", err)
	}
	defer results.Close()
	entries := make([]BackupEntry, 0)
	for result := range results.Next() {
		if result.Error != nil {
			return nil, fmt.Errorf("per: read datastore backup entry: %w", result.Error)
		}
		entries = append(entries, BackupEntry{Key: result.Entry.Key, Value: append([]byte(nil), result.Entry.Value...)})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Key < entries[j].Key })
	return entries, nil
}

func writeBackupEntries(ctx context.Context, db datastore.Datastore, entries []BackupEntry) error {
	batch, err := db.Batch(ctx)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := batch.Put(ctx, datastore.NewKey(entry.Key), entry.Value); err != nil {
			return err
		}
	}
	return batch.Commit(ctx)
}

func verifyBackupEntries(entries []BackupEntry) error {
	if len(entries) == 0 {
		return fmt.Errorf("%w: empty backup", ErrCorruptRecord)
	}
	values := make(map[string][]byte, len(entries))
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Key, "/") || entry.Key == "/" {
			return fmt.Errorf("%w: invalid datastore key %q", ErrCorruptRecord, entry.Key)
		}
		if _, exists := values[entry.Key]; exists {
			return fmt.Errorf("%w: duplicate datastore key %q", ErrCorruptRecord, entry.Key)
		}
		values[entry.Key] = entry.Value
		if strings.HasPrefix(entry.Key, "/ipfs/blocks/") {
			contentCID := strings.TrimPrefix(entry.Key, "/ipfs/blocks/")
			actual, err := ContentCID(entry.Value)
			if err != nil || actual != contentCID {
				return fmt.Errorf("%w: backup block %q failed CID verification", ErrCorruptRecord, contentCID)
			}
			if string(values[pinKey(contentCID).String()]) != contentCID {
				// Pin entries may occur later in the archive; checked in the second pass.
			}
		}
	}
	if string(values["/per/schema"]) != fmt.Sprint(ipfsStoreSchema) {
		return fmt.Errorf("%w: missing or unsupported PER schema marker", ErrCorruptRecord)
	}
	for key, value := range values {
		if strings.HasPrefix(key, "/ipfs/blocks/") {
			contentCID := strings.TrimPrefix(key, "/ipfs/blocks/")
			if string(values[pinKey(contentCID).String()]) != contentCID {
				return fmt.Errorf("%w: missing or invalid pin for block %s", ErrCorruptRecord, contentCID)
			}
		}
		if strings.HasPrefix(key, "/ipfs/pins/") {
			contentCID := strings.TrimPrefix(key, "/ipfs/pins/")
			if string(value) != contentCID || values[blockKey(contentCID).String()] == nil {
				return fmt.Errorf("%w: invalid pin entry %s", ErrCorruptRecord, contentCID)
			}
		}
	}
	return nil
}

// verifyContents validates every entity chain and its associated outbox state.
func (s *IPFSStore) verifyContents(ctx context.Context) error {
	roots, err := s.loadRoots(ctx)
	if err != nil {
		return err
	}
	for _, root := range roots {
		records, err := s.LoadRecords(ctx, root)
		if err != nil {
			return err
		}
		if len(records) == 0 {
			return fmt.Errorf("%w: RootCID %q has no committed history", ErrCorruptRecord, root)
		}
		commits, err := s.loadCommits(ctx, root)
		if err != nil {
			return err
		}
		for _, commit := range commits {
			_, message, err := s.loadRecordAndMessage(ctx, commit)
			if err != nil {
				return err
			}
			indexedCID, err := s.db.Get(ctx, messageIDKey(message.ID))
			if err != nil || string(indexedCID) != commit.OutboxCID {
				return fmt.Errorf("%w: outbox ID index mismatch for %s", ErrCorruptRecord, message.ID)
			}
			if _, err := s.loadOutboxState(ctx, message.ID); err != nil {
				return err
			}
		}
	}
	return nil
}
