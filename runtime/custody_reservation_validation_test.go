package per

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCustodyReservationsValidateOffersAndRejectTransitionIDReuse(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "reservations.jsonl")
	registry, err := OpenFileCustodyReservations(path)
	if err != nil { t.Fatal(err) }
	defer registry.Close()

	offer := CustodyOffer{
		RootCID: "root:reservation-validation",
		FromNodeID: "node:source",
		ToNodeID: "node:destination",
		TransitionID: "handoff-1",
		ExpectedVersion: 4,
		PreviousEvidenceHash: "previous",
		StateHash: "state",
		AuthorityHash: "authority",
		Challenge: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}
	invalid := offer
	invalid.TransitionID = ""
	if err := registry.Reserve(ctx, invalid); !errors.Is(err, ErrInvalidCustodyTransfer) {
		t.Fatalf("incomplete offer error = %v, want ErrInvalidCustodyTransfer", err)
	}
	invalid = offer
	invalid.Challenge = "not-hex"
	if err := registry.Reserve(ctx, invalid); !errors.Is(err, ErrInvalidCustodyTransfer) {
		t.Fatalf("malformed challenge error = %v, want ErrInvalidCustodyTransfer", err)
	}
	if err := registry.Reserve(ctx, offer); err != nil { t.Fatal(err) }
	if err := registry.Complete(ctx, offer); err != nil { t.Fatal(err) }

	replayedID := offer
	replayedID.FromNodeID = "node:destination"
	replayedID.ToNodeID = "node:third"
	replayedID.ExpectedVersion = 5
	replayedID.Challenge = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	if err := registry.Reserve(ctx, replayedID); !errors.Is(err, ErrCustodyReservationConflict) {
		t.Fatalf("reused transition ID error = %v, want ErrCustodyReservationConflict", err)
	}

	next := replayedID
	next.TransitionID = "handoff-2"
	if err := registry.Reserve(ctx, next); err != nil {
		t.Fatalf("distinct subsequent handoff was rejected: %v", err)
	}
	if err := registry.Verify(ctx, next); err != nil { t.Fatalf("next offer not active: %v", err) }
}

func TestCustodyReservationReplayRejectsIncompleteOffer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reservations.jsonl")
	invalid := CustodyOffer{
		RootCID: "root:invalid-replay",
		FromNodeID: "node:source",
		ToNodeID: "node:destination",
		Challenge: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}
	data := []byte("{\"kind\":\"reserve\",\"offer\":{\"root_cid\":\""+string(invalid.RootCID)+"\",\"from_node_id\":\""+string(invalid.FromNodeID)+"\",\"to_node_id\":\""+string(invalid.ToNodeID)+"\",\"challenge\":\""+invalid.Challenge+"\"}}\n")
	if err := os.WriteFile(path, data, 0o600); err != nil { t.Fatal(err) }
	registry, err := OpenFileCustodyReservations(path)
	if err == nil {
		registry.Close()
		t.Fatal("journal replay accepted an incomplete custody offer")
	}
}
