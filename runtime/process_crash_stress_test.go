package per

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

func TestFileStoreCrashHelper(t *testing.T) {
	if os.Getenv("PER_STORE_CRASH_HELPER") != "1" { return }
	store, err := OpenFileStore(os.Getenv("PER_STORE_CRASH_PATH"))
	if err != nil { os.Exit(2) }
	record := Record{
		Identity: Identity{RootCID:"root:process-crash"},
		Evidence: Evidence{TransitionID:"crash-committed", Hash:"durable-hash"},
	}
	if err := store.Persist(context.Background(), record); err != nil { os.Exit(3) }
	// Intentionally skip Close and let the OS release the file descriptor and lock.
	os.Exit(0)
}

func TestJournalRecoversAfterAbruptWriterTermination(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crash-recovery.jsonl")
	command := exec.Command(os.Args[0], "-test.run=^TestFileStoreCrashHelper$")
	command.Env = append(os.Environ(), "PER_STORE_CRASH_HELPER=1", "PER_STORE_CRASH_PATH="+path)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("crash writer failed: %v: %s", err, output)
	}
	store, err := OpenFileStore(path)
	if err != nil { t.Fatalf("journal did not reopen after abrupt exit: %v", err) }
	defer store.Close()
	records, err := store.Load(context.Background(), "root:process-crash")
	if err != nil { t.Fatal(err) }
	if len(records) != 1 || records[0].Evidence.TransitionID != "crash-committed" {
		t.Fatalf("recovered records = %#v; want exactly the fsynced commit", records)
	}
}

func TestConcurrentOpenAttemptsCannotAcquireSameJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "contended.jsonl")
	const contenders = 32
	start := make(chan struct{})
	var successes atomic.Int32
	var failures atomic.Int32
	var wg sync.WaitGroup
	startRelease := make(chan struct{})
	var startReleaseOnce sync.Once
	for i := 0; i < contenders; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			store, err := OpenFileStore(path)
			if err != nil {
				if !errors.Is(err, ErrStorageLocked) { t.Errorf("contending open error = %v, want ErrStorageLocked", err) }
				failures.Add(1)
				return
			}
			successes.Add(1)
			<-startRelease
			if err := store.Close(); err != nil { t.Errorf("close contending store: %v", err) }
		}()
	}
	close(start)
	// Keep the winning writer open until all contenders have attempted acquisition.
	// A bounded wait is unnecessary: each contender reports synchronously before release.
	for successes.Load()+failures.Load() < contenders { runtime.Gosched() }
	startReleaseOnce.Do(func(){ close(startRelease) })
	wg.Wait()
	if got := successes.Load(); got != 1 { t.Fatalf("successful opens=%d, want exactly one", got) }
	if got := failures.Load(); got != contenders-1 { t.Fatalf("rejected opens=%d, want %d", got, contenders-1) }
}
