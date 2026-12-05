package per

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const (
	journalAppendCrashHelperEnv = "PRISMATEC_PER_JOURNAL_APPEND_CRASH_HELPER"
	reservationAppendCrashHelperEnv = "PRISMATEC_PER_RESERVATION_APPEND_CRASH_HELPER"
)

type appendFaultFile struct {
	durableFile
	mode string
	failSync int
}

func (f *appendFaultFile) Write(data []byte) (int, error) {
	switch f.mode {
	case "exit-partial":
		n := len(data) / 2
		if n == 0 { n = 1 }
		_, _ = f.durableFile.Write(data[:n])
		os.Exit(91)
	case "exit-after-write":
		n, err := f.durableFile.Write(data)
		if err == nil && n == len(data) { os.Exit(92) }
		return n, err
	case "short-write":
		n := len(data) / 2
		if n == 0 { n = 1 }
		return f.durableFile.Write(data[:n])
	default:
		return f.durableFile.Write(data)
	}
	return 0, errors.New("unreachable")
}

func (f *appendFaultFile) Sync() error {
	if f.failSync > 0 {
		f.failSync--
		return errors.New("injected fsync failure")
	}
	return f.durableFile.Sync()
}

func crashTestJournal(t *testing.T, path string) []byte {
	t.Helper()
	store, err := OpenFileStore(path)
	if err != nil { t.Fatal(err) }
	_, err = NewEntity(Config{
		Identity: Identity{RootCID: "root:append-crash", NodeID: "node:append-crash", PeerID: "peer:bootstrap"},
		Authority: NewAuthority("owner", map[string][]string{"worker": {"write"}}),
		Initial: map[string]string{"value": "genesis"},
		Authenticator: &testAuthenticator{}, Persister: store, Replicator: &testReplicator{},
	})
	if err != nil { t.Fatal(err) }
	if err := store.Close(); err != nil { t.Fatal(err) }
	data, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	return data
}

func crashTestRecord(t *testing.T, path string) Record {
	t.Helper()
	store, err := OpenFileStore(path)
	if err != nil { t.Fatal(err) }
	defer store.Close()
	records, err := store.Load(context.Background(), RootCID("root:append-crash"))
	if err != nil || len(records) != 1 { t.Fatalf("bootstrap records=%d err=%v", len(records), err) }
	record := records[0]
	record.Evidence.TransitionID = "injected-append-record"
	return record
}

// TestJournalAppendCrashHelper deliberately exits inside Write, either after a
// partial append or after the complete line is visible but before FileStore.Sync.
func TestJournalAppendCrashHelper(t *testing.T) {
	if os.Getenv(journalAppendCrashHelperEnv) != "1" { t.Skip("subprocess helper") }
	path := os.Getenv("PRISMATEC_PER_JOURNAL_APPEND_PATH")
	mode := os.Getenv("PRISMATEC_PER_JOURNAL_APPEND_MODE")
	store, err := OpenFileStore(path)
	if err != nil { t.Fatal(err) }
	store.file = &appendFaultFile{durableFile: store.file, mode: mode}
	record := crashTestRecordInChild(t, store)
	if err := store.Persist(context.Background(), record); err != nil { t.Fatal(err) }
	t.Fatal("fault injection did not terminate the child")
}

func crashTestRecordInChild(t *testing.T, store *FileStore) Record {
	t.Helper()
	records, err := store.Load(context.Background(), RootCID("root:append-crash"))
	if err != nil || len(records) != 1 { t.Fatalf("child bootstrap records=%d err=%v", len(records), err) }
	record := records[0]
	record.Evidence.TransitionID = "injected-append-record"
	return record
}

// TestReservationAppendCrashHelper deliberately exits inside reservation Write.
func TestReservationAppendCrashHelper(t *testing.T) {
	if os.Getenv(reservationAppendCrashHelperEnv) != "1" { t.Skip("subprocess helper") }
	registry, err := OpenFileCustodyReservations(os.Getenv("PRISMATEC_PER_RESERVATION_APPEND_PATH"))
	if err != nil { t.Fatal(err) }
	registry.file = &appendFaultFile{durableFile: registry.file, mode: os.Getenv("PRISMATEC_PER_RESERVATION_APPEND_MODE")}
	if err := registry.Reserve(context.Background(), custodyCrashOffer()); err != nil { t.Fatal(err) }
	t.Fatal("fault injection did not terminate the child")
}

func runCrashAppendHelper(t *testing.T, helper, envName, path, mode string, wantExit int) {
	t.Helper()
	command := exec.Command(os.Args[0], "-test.run=^"+helper+"$")
	command.Env = append(os.Environ(), envName+"=1", "PRISMATEC_PER_JOURNAL_APPEND_PATH="+path,
		"PRISMATEC_PER_JOURNAL_APPEND_MODE="+mode, "PRISMATEC_PER_RESERVATION_APPEND_PATH="+path,
		"PRISMATEC_PER_RESERVATION_APPEND_MODE="+mode)
	output, err := command.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != wantExit {
		t.Fatalf("helper exit=%v output=%s; want deliberate exit %d", err, output, wantExit)
	}
}

func TestJournalCrashDuringPartialAppendFailsClosedAndPreservesPrefix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal.jsonl")
	prefix := crashTestJournal(t, path)
	runCrashAppendHelper(t, "TestJournalAppendCrashHelper", journalAppendCrashHelperEnv, path, "exit-partial", 91)
	after, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if !bytes.HasPrefix(after, prefix) { t.Fatal("crash changed bytes in the previously durable journal prefix") }
	if after[len(after)-1] == '\n' { t.Fatal("partial-write crash unexpectedly left a complete final line") }
	if recovered, err := OpenFileStore(path); err == nil {
		_ = recovered.Close()
		t.Fatal("journal with a torn final append was accepted; expected fail-closed recovery")
	}
}

func TestJournalCrashAfterCompleteWriteBeforeSyncReopensExactlyOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal.jsonl")
	_ = crashTestJournal(t, path)
	runCrashAppendHelper(t, "TestJournalAppendCrashHelper", journalAppendCrashHelperEnv, path, "exit-after-write", 92)
	store, err := OpenFileStore(path)
	if err != nil { t.Fatalf("reopen after process exit: %v", err) }
	defer store.Close()
	records, err := store.Load(context.Background(), RootCID("root:append-crash"))
	if err != nil { t.Fatal(err) }
	if len(records) != 2 || records[1].Evidence.TransitionID != "injected-append-record" {
		t.Fatalf("records after process exit=%d, want genesis + one complete append", len(records))
	}
	if err := store.Persist(context.Background(), records[1]); err != nil { t.Fatalf("exact retry should be idempotent: %v", err) }
	records, err = store.Load(context.Background(), RootCID("root:append-crash"))
	if err != nil || len(records) != 2 { t.Fatalf("records after retry=%d err=%v; want exactly 2", len(records), err) }
}

func TestJournalAppendRollsBackShortWriteAndSyncFailure(t *testing.T) {
	for _, mode := range []string{"short-write", "sync-failure"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "journal.jsonl")
			_ = crashTestJournal(t, path)
			store, err := OpenFileStore(path)
			if err != nil { t.Fatal(err) }
			defer store.Close()
			records, err := store.Load(context.Background(), RootCID("root:append-crash"))
			if err != nil || len(records) != 1 { t.Fatalf("bootstrap records=%d err=%v", len(records), err) }
			record := records[0]
			record.Evidence.TransitionID = "injected-append-record"
			fault := &appendFaultFile{durableFile: store.file}
			if mode == "short-write" { fault.mode = "short-write" } else { fault.failSync = 1 }
			store.file = fault
			if err := store.Persist(context.Background(), record); err == nil { t.Fatal("injected append fault unexpectedly succeeded") }
			fault.mode = ""
			records, err := store.Load(context.Background(), RootCID("root:append-crash"))
			if err != nil || len(records) != 1 { t.Fatalf("journal after rollback records=%d err=%v", len(records), err) }
			if err := store.Persist(context.Background(), record); err != nil { t.Fatalf("retry after rollback: %v", err) }
			records, err = store.Load(context.Background(), RootCID("root:append-crash"))
			if err != nil || len(records) != 2 { t.Fatalf("journal after retry records=%d err=%v", len(records), err) }
		})
	}
}

func TestReservationCrashDuringPartialAppendFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reservations.jsonl")
	runCrashAppendHelper(t, "TestReservationAppendCrashHelper", reservationAppendCrashHelperEnv, path, "exit-partial", 91)
	data, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if len(data) == 0 || data[len(data)-1] == '\n' { t.Fatal("expected a torn final reservation event") }
	if registry, err := OpenFileCustodyReservations(path); err == nil {
		_ = registry.Close()
		t.Fatal("reservation journal with torn final event was accepted")
	}
}

func TestReservationCrashAfterCompleteWriteBeforeSyncRecoversExactOffer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reservations.jsonl")
	runCrashAppendHelper(t, "TestReservationAppendCrashHelper", reservationAppendCrashHelperEnv, path, "exit-after-write", 92)
	registry, err := OpenFileCustodyReservations(path)
	if err != nil { t.Fatalf("reopen reservation registry after process exit: %v", err) }
	defer registry.Close()
	if err := registry.Verify(context.Background(), custodyCrashOffer()); err != nil {
		t.Fatalf("complete reservation line was not recovered: %v", err)
	}
}

func TestReservationAppendRollsBackShortWriteAndSyncFailure(t *testing.T) {
	for _, mode := range []string{"short-write", "sync-failure"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "reservations.jsonl")
			registry, err := OpenFileCustodyReservations(path)
			if err != nil { t.Fatal(err) }
			defer registry.Close()
			fault := &appendFaultFile{durableFile: registry.file}
			if mode == "short-write" { fault.mode = "short-write" } else { fault.failSync = 1 }
			registry.file = fault
			offer := custodyCrashOffer()
			if err := registry.Reserve(context.Background(), offer); err == nil { t.Fatal("injected reservation append fault unexpectedly succeeded") }
			fault.mode = ""
			if err := registry.Verify(context.Background(), offer); !errors.Is(err, ErrCustodyReservationConflict) {
				t.Fatalf("failed append created an in-memory reservation: %v", err)
			}
			if err := registry.Reserve(context.Background(), offer); err != nil { t.Fatalf("retry after rollback: %v", err) }
			if err := registry.Verify(context.Background(), offer); err != nil { t.Fatalf("reservation missing after retry: %v", err) }
		})
	}
}
