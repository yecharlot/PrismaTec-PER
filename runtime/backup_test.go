package per

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestIPFSBackupRestorePreservesHistoryAndOutboxState(t *testing.T) {
	ctx := context.Background()
	sourcePath := filepath.Join(t.TempDir(), "source")
	source := openIPFSStoreAt(t, sourcePath)
	entity, err := NewEntity(ipfsConfig(source))
	if err != nil {
		t.Fatal(err)
	}
	for i := uint64(0); i < 2; i++ {
		value := string(rune('1' + i))
		_, err := entity.RequestTransition(ctx, TransitionRequest{
			ID: "backup-transition-" + value, ActorID: "owner", Capability: "write", ExpectedVersion: i,
			Operation: testOperation(func(state *MutableState) error {
				state.Set("counter", value)
				return nil
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	first, err := source.Claim(ctx, "backup-worker-a", 1, time.Minute)
	if err != nil || len(first) != 1 || first[0].Sequence != 1 {
		t.Fatalf("first claim=%v err=%v", first, err)
	}
	if err := source.Ack(ctx, first[0].ID, "backup-worker-a"); err != nil {
		t.Fatal(err)
	}
	second, err := source.Claim(ctx, "backup-worker-b", 1, time.Minute)
	if err != nil || len(second) != 1 || second[0].Sequence != 2 {
		t.Fatalf("second claim=%v err=%v", second, err)
	}
	if err := source.Retry(ctx, second[0].ID, "backup-worker-b", time.Now().Add(-time.Second), "peer unavailable"); err != nil {
		t.Fatal(err)
	}

	var archive bytes.Buffer
	manifest, err := source.ExportBackup(ctx, &archive)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.EntryCount == 0 || manifest.SHA256 == "" || archive.Len() == 0 {
		t.Fatalf("invalid backup manifest: %+v bytes=%d", manifest, archive.Len())
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}

	destination := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "restored"))
	restoredManifest, err := destination.RestoreBackup(ctx, bytes.NewReader(archive.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if restoredManifest.SHA256 != manifest.SHA256 || restoredManifest.EntryCount != manifest.EntryCount {
		t.Fatalf("restore manifest mismatch: got %+v want %+v", restoredManifest, manifest)
	}

	recovered, err := RecoverEntity(ctx, ipfsConfig(destination))
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Snapshot().Version != 2 || len(recovered.History()) != 2 {
		t.Fatalf("history not preserved: version=%d history=%d", recovered.Snapshot().Version, len(recovered.History()))
	}
	if value, _ := recovered.Snapshot().Value("counter"); value != "2" {
		t.Fatalf("restored counter=%q, want 2", value)
	}
	pending, err := destination.PendingCount(ctx)
	if err != nil || pending != 1 {
		t.Fatalf("pending=%d err=%v, want 1", pending, err)
	}
	reclaimed, err := destination.Claim(ctx, "backup-worker-c", 1, time.Minute)
	if err != nil || len(reclaimed) != 1 {
		t.Fatalf("reclaimed=%v err=%v", reclaimed, err)
	}
	if reclaimed[0].ID != second[0].ID || reclaimed[0].Attempts != 1 || reclaimed[0].LastError != "peer unavailable" {
		t.Fatalf("outbox retry state lost: %+v", reclaimed[0])
	}
}

func TestIPFSBackupRejectsCorruptionBeforeChangingDestination(t *testing.T) {
	ctx := context.Background()
	source := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "source"))
	entity, err := NewEntity(ipfsConfig(source))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "backup-corruption", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	}); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if _, err := source.ExportBackup(ctx, &archive); err != nil {
		t.Fatal(err)
	}

	var decoded backupArchive
	if err := json.Unmarshal(archive.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	for index := range decoded.Payload.Entries {
		if len(decoded.Payload.Entries[index].Key) > len("/ipfs/blocks/") &&
			decoded.Payload.Entries[index].Key[:len("/ipfs/blocks/")] == "/ipfs/blocks/" {
			decoded.Payload.Entries[index].Value = append(decoded.Payload.Entries[index].Value, 'x')
			break
		}
	}
	corrupt, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}

	destination := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "destination"))
	if _, err := destination.RestoreBackup(ctx, bytes.NewReader(corrupt)); !errors.Is(err, ErrCorruptRecord) {
		t.Fatalf("corrupt restore error=%v, want ErrCorruptRecord", err)
	}
	roots, err := destination.loadRoots(ctx)
	if err != nil || len(roots) != 0 {
		t.Fatalf("destination changed after rejected restore: roots=%v err=%v", roots, err)
	}
}

func TestIPFSBackupRestoreRejectsNonEmptyDestination(t *testing.T) {
	ctx := context.Background()
	source := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "source"))
	var archive bytes.Buffer
	if _, err := source.ExportBackup(ctx, &archive); err != nil {
		t.Fatal(err)
	}
	destination := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "destination"))
	if _, err := destination.PutBlock(ctx, []byte("destination-only")); err != nil {
		t.Fatal(err)
	}
	if _, err := destination.RestoreBackup(ctx, bytes.NewReader(archive.Bytes())); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("restore into non-empty destination error=%v, want ErrInvalidConfig", err)
	}
}

// Backup tests intentionally exercise only public IPFSStore operations.
