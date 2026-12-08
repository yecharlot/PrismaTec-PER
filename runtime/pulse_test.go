package per

import (
	"testing"
	"time"
)

func TestPulseHubTargetDeliveryBoundedHistoryAndDefensiveCopies(t *testing.T) {
	hub := NewPulseHub(2)
	targetCalls := 0
	allCalls := 0
	var received Pulse
	hub.Subscribe(func(pulse Pulse) { allCalls++ })
	hub.SubscribeTarget("root:one", func(pulse Pulse) {
		targetCalls++
		received = pulse
	})

	data := map[string]string{"version": "1"}
	pulse := Pulse{
		ID: "pulse-1", Target: "root:one", Type: "entity.updated",
		Data: data, Timestamp: time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC),
	}
	if err := hub.Emit(pulse); err != nil {
		t.Fatal(err)
	}
	data["version"] = "tampered"
	if received.Data["version"] != "1" || received.Sequence != 1 {
		t.Fatalf("target handler received mutated or unsequenced pulse: %+v", received)
	}
	if err := hub.Emit(pulse); err != nil {
		t.Fatal(err)
	}
	if hub.Count() != 1 || hub.Seq() != 1 || targetCalls != 1 || allCalls != 1 {
		t.Fatalf("duplicate pulse was not deduplicated: count=%d seq=%d target=%d all=%d",
			hub.Count(), hub.Seq(), targetCalls, allCalls)
	}

	if err := hub.Emit(Pulse{ID: "pulse-2", Target: "root:two", Type: "entity.updated"}); err != nil {
		t.Fatal(err)
	}
	if err := hub.Emit(Pulse{ID: "pulse-3", Target: "root:one", Type: "entity.updated", Data: map[string]string{"version": "3"}}); err != nil {
		t.Fatal(err)
	}
	if hub.Count() != 2 || hub.Seq() != 3 {
		t.Fatalf("bounded log count=%d seq=%d, want 2 and 3", hub.Count(), hub.Seq())
	}
	recent := hub.Recent(0)
	if len(recent) != 2 || recent[0].ID != "pulse-2" || recent[1].ID != "pulse-3" {
		t.Fatalf("recent pulses=%+v", recent)
	}
	recent[1].Data["version"] = "outside mutation"
	if hub.Recent(1)[0].Data["version"] != "3" {
		t.Fatal("Recent exposed mutable internal pulse data")
	}
}

func TestPulseHubRejectsInvalidAndOversizedPulses(t *testing.T) {
	hub := NewPulseHub(1)
	if err := hub.Emit(Pulse{Type: "missing-target"}); err == nil {
		t.Fatal("pulse without target was accepted")
	}
	if err := hub.Emit(Pulse{Target: "root", Type: "oversized", Data: map[string]string{"payload": string(make([]byte, maxPulseBytes))}}); err == nil {
		t.Fatal("oversized pulse was accepted")
	}
	if hub.Count() != 0 {
		t.Fatal("invalid pulse entered the history")
	}
}

func TestPulseHubCloseStopsFurtherEmits(t *testing.T) {
	hub := NewPulseHub(1)
	hub.Close()
	if err := hub.Emit(Pulse{Target: "root", Type: "after-close"}); err == nil {
		t.Fatal("closed PulseHub accepted a new pulse")
	}
	if _, open := <-hub.Events(); open {
		t.Fatal("closed PulseHub event stream remained open")
	}
}
