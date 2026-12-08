package per

import (
	"context"
	"testing"
	"time"

	cid "github.com/ipfs/go-cid"
	"github.com/multiformats/go-multibase"
)

func TestCoreBeliefCanonicalPayloadAndClone(t *testing.T) {
	observed := time.Date(2026, 12, 8, 12, 0, 0, 0, time.FixedZone("offset", -5*60*60))
	firstCID, err := ContentCID([]byte("first evidence"))
	if err != nil {
		t.Fatal(err)
	}
	secondCID, err := ContentCID([]byte("second evidence"))
	if err != nil {
		t.Fatal(err)
	}
	first := CoreEvidenceRef{CID: firstCID, SourceKind: "sensor", SourceID: "node-a", ObservedAt: observed}
	second := CoreEvidenceRef{CID: secondCID, SourceKind: "operator", SourceID: "actor-b", ObservedAt: observed}
	left, err := NewCoreBelief("root-1", "shipment-7", "located_at", "warehouse-2", CoreEpistemicAffirmed, []CoreEvidenceRef{first, second}, observed)
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewCoreBelief("root-1", "shipment-7", "located_at", "warehouse-2", CoreEpistemicAffirmed, []CoreEvidenceRef{second, first}, observed)
	if err != nil {
		t.Fatal(err)
	}
	if !EqualCoreBeliefPayload(left, right) {
		t.Fatal("evidence input order changed canonical belief payload")
	}

	decoded, err := cid.Decode(firstCID)
	if err != nil {
		t.Fatal(err)
	}
	alternateCID, err := decoded.StringOfBase(multibase.Base58BTC)
	if err != nil {
		t.Fatal(err)
	}
	alternate, err := NewCoreBelief("root-1", "shipment-7", "located_at", "warehouse-2",
		CoreEpistemicAffirmed, []CoreEvidenceRef{{CID:  alternateCID, SourceKind:  "sensor", SourceID:  "node-a", ObservedAt:  observed}}, observed)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := NewCoreBelief("root-1", "shipment-7", "located_at", "warehouse-2",
		CoreEpistemicAffirmed, []CoreEvidenceRef{{CID:  firstCID, SourceKind:  "sensor", SourceID:  "node-a", ObservedAt:  observed}}, observed)
	if err != nil {
		t.Fatal(err)
	}
	if !EqualCoreBeliefPayload(alternate, canonical) {
		t.Fatal("equivalent CID multibase encodings changed canonical belief payload")
	}
	clone := left.Clone()
	clone.Evidence[0].SourceID = "mutated"
	if left.Evidence[0].SourceID == "mutated" {
		t.Fatal("Clone exposed the original evidence slice")
	}
}

func TestCoreBeliefPreservesCoreProfileAndExplicitZyrionAdapter(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	evidenceCID, err := ContentCID([]byte("observed evidence"))
	if err != nil {
		t.Fatal(err)
	}
	belief, err := NewCoreBelief("root-2", "device-1", "reports", "offline", CoreEpistemicUnknown,
		[]CoreEvidenceRef{{CID: evidenceCID, SourceKind: "probe", SourceID: "gene-1", ObservedAt: now}}, now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := belief.ToZyrion()
	if err != nil {
		t.Fatal(err)
	}
	if got != ZyrionIndeterminate {
		t.Fatalf("Core Unknown adapted to %v, want Zyrion Indeterminate", got)
	}
	if belief.Value != CoreEpistemicUnknown {
		t.Fatalf("Core profile was mutated during adaptation: %d", belief.Value)
	}
}

func TestCoreBeliefRejectsInvalidProfileValueAndEvidence(t *testing.T) {
	now := time.Now().UTC()
	validCID, err := ContentCID([]byte("evidence"))
	if err != nil {
		t.Fatal(err)
	}
	validRef := CoreEvidenceRef{CID: validCID, SourceKind: "sensor", SourceID: "sensor-1", ObservedAt: now}
	tests := []struct {
		name   string
		belief CoreBelief
	}{
		{"invalid epistemic value", CoreBelief{SchemaVersion: CoreBeliefSchemaVersion, RootCID: "root", Profile: CoreBeliefPrismaTecV1, Subject: "s", Relation: "r", Object: "o", Value: CoreEpistemicValue(3), Evidence: []CoreEvidenceRef{validRef}, ObservedAt: now}},
		{"invalid CID", CoreBelief{SchemaVersion: CoreBeliefSchemaVersion, RootCID: "root", Profile: CoreBeliefPrismaTecV1, Subject: "s", Relation: "r", Object: "o", Value: CoreEpistemicAffirmed, Evidence: []CoreEvidenceRef{{CID: "not-a-cid", SourceKind: "sensor", SourceID: "sensor-1", ObservedAt: now}}, ObservedAt: now}},
		{"missing provenance", CoreBelief{SchemaVersion: CoreBeliefSchemaVersion, RootCID: "root", Profile: CoreBeliefPrismaTecV1, Subject: "s", Relation: "r", Object: "o", Value: CoreEpistemicAffirmed, Evidence: []CoreEvidenceRef{{CID: validCID, SourceKind: "sensor", ObservedAt: now}}, ObservedAt: now}},
		{"missing evidence", CoreBelief{SchemaVersion: CoreBeliefSchemaVersion, RootCID: "root", Profile: CoreBeliefPrismaTecV1, Subject: "s", Relation: "r", Object: "o", Value: CoreEpistemicAffirmed, ObservedAt: now}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.belief.Validate(); err == nil {
				t.Fatal("invalid belief was accepted")
			}
		})
	}
}

func TestIPFSStoreVerifiesCoreBeliefEvidenceBlocks(t *testing.T) {
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	payload := []byte("signed observation payload")
	evidenceCID, err := store.PutBlock(ctx, payload)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	belief, err := NewCoreBelief("root-3", "parcel-9", "has_status", "received", CoreEpistemicAffirmed,
		[]CoreEvidenceRef{{CID: evidenceCID, SourceKind: "scanner", SourceID: "scanner-9", ObservedAt: now}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.VerifyCoreBeliefEvidence(ctx, belief); err != nil {
		t.Fatalf("valid evidence block rejected: %v", err)
	}
	decoded, err := cid.Decode(evidenceCID)
	if err != nil {
		t.Fatal(err)
	}
	alternateCID, err := decoded.StringOfBase(multibase.Base58BTC)
	if err != nil {
		t.Fatal(err)
	}
	belief.Evidence[0].CID = alternateCID
	if err := store.VerifyCoreBeliefEvidence(ctx, belief); err != nil {
		t.Fatalf("equivalent CID multibase encoding was not resolved: %v", err)
	}
	missingCID, err := ContentCID([]byte("not stored"))
	if err != nil {
		t.Fatal(err)
	}
	belief.Evidence[0].CID = missingCID
	if err := store.VerifyCoreBeliefEvidence(ctx, belief); err == nil {
		t.Fatal("missing evidence block was accepted")
	}
}
