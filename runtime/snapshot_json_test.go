package per

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestSnapshotJSONRoundTripPreservesVersionAndMemory(t *testing.T) {
	original := Snapshot{
		Version: 42,
		values: map[string]string{
			"status": "active",
			"owner":  "entity-1",
		},
	}

	encoded, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}

	var decoded Snapshot
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}

	if decoded.Version != original.Version {
		t.Fatalf("decoded version = %d, want %d", decoded.Version, original.Version)
	}
	if !reflect.DeepEqual(decoded.Data(), original.Data()) {
		t.Fatalf("decoded memory = %#v, want %#v", decoded.Data(), original.Data())
	}

	data := decoded.Data()
	data["status"] = "tampered"
	if got, _ := decoded.Value("status"); got != "active" {
		t.Fatalf("decoded snapshot exposed mutable memory: %q", got)
	}
}

func TestSnapshotJSONMalformedInputDoesNotPartiallyMutateReceiver(t *testing.T) {
	snapshot := Snapshot{
		Version: 7,
		values:  map[string]string{"status": "stable"},
	}
	if err := json.Unmarshal([]byte(`{"version": "invalid", "values": {"status":"changed"}}`), &snapshot); err == nil {
		t.Fatal("json.Unmarshal() accepted an invalid version")
	}
	if snapshot.Version != 7 {
		t.Fatalf("snapshot version changed after failed decode: %d", snapshot.Version)
	}
	if got, _ := snapshot.Value("status"); got != "stable" {
		t.Fatalf("snapshot memory changed after failed decode: %q", got)
	}
}

func TestSnapshotJSONEmptyMemoryRoundTrip(t *testing.T) {
	original := Snapshot{Version: 0, values: map[string]string{}}
	encoded, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	var decoded Snapshot
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if decoded.Version != 0 || len(decoded.Data()) != 0 {
		t.Fatalf("decoded empty snapshot = version %d, values %#v", decoded.Version, decoded.Data())
	}
}
