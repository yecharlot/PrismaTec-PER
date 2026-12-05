//go:build linux || darwin || dragonfly || freebsd || netbsd || openbsd

package per

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDurableStoresRejectConcurrentProcessOpen(t *testing.T) {
	t.Run("journal", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "entity.jsonl")
		first, err := OpenFileStore(path)
		if err != nil { t.Fatal(err) }
		if _, err := OpenFileStore(path); !errors.Is(err, ErrStorageLocked) { t.Fatalf("second journal open error = %v, want ErrStorageLocked", err) }
		if err := first.Close(); err != nil { t.Fatal(err) }
		second, err := OpenFileStore(path)
		if err != nil { t.Fatalf("journal did not unlock after close: %v", err) }
		_ = second.Close()
	})
	t.Run("outbox", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "replication.outbox")
		first, err := OpenFileOutbox(path)
		if err != nil { t.Fatal(err) }
		if _, err := OpenFileOutbox(path); !errors.Is(err, ErrStorageLocked) { t.Fatalf("second outbox open error = %v, want ErrStorageLocked", err) }
		if err := first.Close(); err != nil { t.Fatal(err) }
		second, err := OpenFileOutbox(path)
		if err != nil { t.Fatalf("outbox did not unlock after close: %v", err) }
		_ = second.Close()
	})
	t.Run("custody reservations", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "custody.jsonl")
		first, err := OpenFileCustodyReservations(path)
		if err != nil { t.Fatal(err) }
		if _, err := OpenFileCustodyReservations(path); !errors.Is(err, ErrStorageLocked) { t.Fatalf("second custody registry open error = %v, want ErrStorageLocked", err) }
		if err := first.Close(); err != nil { t.Fatal(err) }
		second, err := OpenFileCustodyReservations(path)
		if err != nil { t.Fatalf("custody registry did not unlock after close: %v", err) }
		_ = second.Close()
	})
}

func TestProcessLockCrashHelper(t *testing.T) {
	if os.Getenv("PER_LOCK_CRASH_HELPER") != "1" { return }
	lock, err := acquireProcessLock(os.Getenv("PER_LOCK_CRASH_PATH"))
	if err != nil { os.Exit(2) }
	_ = lock
	// Simulate abrupt process termination: deliberately do not call Close.
	os.Exit(0)
}

func TestKernelReleasesStorageLockAfterAbruptProcessExit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crash.lock")
	command := exec.Command(os.Args[0], "-test.run=^TestProcessLockCrashHelper$")
	command.Env = append(os.Environ(), "PER_LOCK_CRASH_HELPER=1", "PER_LOCK_CRASH_PATH="+path)
	if output, err := command.CombinedOutput(); err != nil { t.Fatalf("lock holder subprocess failed: %v: %s", err, output) }
	lock, err := acquireProcessLock(path)
	if err != nil { t.Fatalf("kernel did not release lock after process exit: %v", err) }
	if err := lock.Close(); err != nil { t.Fatal(err) }
}

func TestStorageLockDoesNotAlterJournalOnRejectedOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locked.jsonl")
	first, err := OpenFileStore(path)
	if err != nil { t.Fatal(err) }
	if err := first.Persist(context.Background(), Record{Identity: Identity{RootCID:"root:lock"}, Evidence: Evidence{TransitionID:"genesis"}}); err != nil { t.Fatal(err) }
	before, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if _, err := OpenFileStore(path); !errors.Is(err, ErrStorageLocked) { t.Fatalf("concurrent open error = %v, want ErrStorageLocked", err) }
	after, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if string(before) != string(after) { t.Fatal("rejected concurrent open changed journal bytes") }
	_ = first.Close()
}
