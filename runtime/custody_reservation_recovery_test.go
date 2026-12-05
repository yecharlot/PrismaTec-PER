package per

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestPendingCustodyReservationSurvivesRestartAndBlocksCompetingOffer(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "reservations.jsonl")
	offer := CustodyOffer{
		RootCID:"root:pending-reservation", FromNodeID:"node:source",
		ToNodeID:"node:destination", TransitionID:"handoff-1",
		ExpectedVersion:7, PreviousEvidenceHash:"previous-hash",
		StateHash:"state-hash", AuthorityHash:"authority-hash",
		Challenge:"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}
	registry, err := OpenFileCustodyReservations(path)
	if err != nil { t.Fatal(err) }
	if err := registry.Reserve(ctx, offer); err != nil { t.Fatal(err) }
	if err := registry.Close(); err != nil { t.Fatal(err) }

	recovered, err := OpenFileCustodyReservations(path)
	if err != nil { t.Fatalf("reopen pending reservation registry: %v", err) }
	defer recovered.Close()
	if err := recovered.Verify(ctx, offer); err != nil { t.Fatalf("pending reservation was not recovered: %v", err) }
	competing := offer
	competing.ToNodeID = "node:attacker"
	competing.TransitionID = "competing-handoff"
	competing.Challenge = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	if err := recovered.Reserve(ctx, competing); !errors.Is(err, ErrCustodyReservationConflict) {
		t.Fatalf("competing offer error = %v, want ErrCustodyReservationConflict", err)
	}
	if err := recovered.Verify(ctx, offer); err != nil { t.Fatalf("original reservation was altered: %v", err) }
}
