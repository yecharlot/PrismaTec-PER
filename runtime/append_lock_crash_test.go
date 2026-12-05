package per

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const (
	fileStoreLockHolderEnv = "PRISMATEC_PER_FILESTORE_LOCK_HOLDER"
	reservationLockHolderEnv = "PRISMATEC_PER_RESERVATION_LOCK_HOLDER"
)

func TestFileStoreLockHolderHelper(t *testing.T) {
	if os.Getenv(fileStoreLockHolderEnv) != "1" { t.Skip("subprocess helper") }
	store, err := OpenFileStore(os.Getenv("PRISMATEC_PER_LOCK_PATH"))
	if err != nil { t.Fatal(err) }
	_ = store // Keep the lock-owning adapter alive until the parent kills this process.
	if err := os.WriteFile(os.Getenv("PRISMATEC_PER_LOCK_READY"), []byte("locked"), 0o600); err != nil { t.Fatal(err) }
	select {}
}

func TestReservationLockHolderHelper(t *testing.T) {
	if os.Getenv(reservationLockHolderEnv) != "1" { t.Skip("subprocess helper") }
	registry, err := OpenFileCustodyReservations(os.Getenv("PRISMATEC_PER_LOCK_PATH"))
	if err != nil { t.Fatal(err) }
	_ = registry // Keep the lock-owning adapter alive until the parent kills this process.
	if err := os.WriteFile(os.Getenv("PRISMATEC_PER_LOCK_READY"), []byte("locked"), 0o600); err != nil { t.Fatal(err) }
	select {}
}

func waitForLockReady(t *testing.T, path string, command *exec.Cmd) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil { return }
		if command.ProcessState != nil { t.Fatalf("lock holder exited before readiness: %v", command.ProcessState) }
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for subprocess to acquire its lock")
}

func TestFileStoreKernelLockIsReleasedAfterSIGKILL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "journal.jsonl")
	ready := filepath.Join(dir, "ready")
	command := exec.Command(os.Args[0], "-test.run=^TestFileStoreLockHolderHelper$")
	command.Env = append(os.Environ(), fileStoreLockHolderEnv+"=1", "PRISMATEC_PER_LOCK_PATH="+path, "PRISMATEC_PER_LOCK_READY="+ready)
	if err := command.Start(); err != nil { t.Fatal(err) }
	defer func() { if command.ProcessState == nil { _ = command.Process.Kill(); _ = command.Wait() } }()
	waitForLockReady(t, ready, command)
	if store, err := OpenFileStore(path); !errors.Is(err, ErrStorageLocked) {
		if store != nil { _ = store.Close() }
		t.Fatalf("second process open error=%v, want ErrStorageLocked", err)
	}
	if err := command.Process.Kill(); err != nil { t.Fatal(err) }
	_ = command.Wait()
	recovered, err := OpenFileStore(path)
	if err != nil { t.Fatalf("kernel lock remained after SIGKILL: %v", err) }
	if err := recovered.Close(); err != nil { t.Fatal(err) }
}

func TestReservationKernelLockIsReleasedAfterSIGKILL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "reservations.jsonl")
	ready := filepath.Join(dir, "ready")
	command := exec.Command(os.Args[0], "-test.run=^TestReservationLockHolderHelper$")
	command.Env = append(os.Environ(), reservationLockHolderEnv+"=1", "PRISMATEC_PER_LOCK_PATH="+path, "PRISMATEC_PER_LOCK_READY="+ready)
	if err := command.Start(); err != nil { t.Fatal(err) }
	defer func() { if command.ProcessState == nil { _ = command.Process.Kill(); _ = command.Wait() } }()
	waitForLockReady(t, ready, command)
	if registry, err := OpenFileCustodyReservations(path); !errors.Is(err, ErrStorageLocked) {
		if registry != nil { _ = registry.Close() }
		t.Fatalf("second process open error=%v, want ErrStorageLocked", err)
	}
	if err := command.Process.Kill(); err != nil { t.Fatal(err) }
	_ = command.Wait()
	recovered, err := OpenFileCustodyReservations(path)
	if err != nil { t.Fatalf("reservation kernel lock remained after SIGKILL: %v", err) }
	if err := recovered.Close(); err != nil { t.Fatal(err) }
}
