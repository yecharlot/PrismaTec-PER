package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const (
	SchemaWriteCapability = "inventory.schema.initialize"
	schemaID              = "smart-wms.inventory@1"
	schemaStatePath       = "smart-wms/inventory/state.json"
	schemaMediaType       = "application/json"
)

// InitializeSchema persists the inventory record contract and its initial typed record.
// ES: La definición y el record quedan en el Content Manifest de la entidad. La operación
// no escribe directamente: LISPAI produce un plan y PER lo confirma bajo autoridad.
// EN: The definition and record live in the entity's Content Manifest. LISPAI creates a
// plan; PER commits it through the normal authority and transition boundary.
func (entity *InventoryEntity) InitializeSchema(ctx context.Context, transitionID, actorID string) (per.Evidence, error) {
	if entity == nil || entity.runtime == nil || entity.contentStore == nil {
		return per.Evidence{}, per.ErrContentStoreRequired
	}
	if transitionID == "" || actorID == "" {
		return per.Evidence{}, per.ErrInvalidProposal
	}
	snapshot := entity.runtime.Snapshot()
	if snapshot.ContentManifestCID == "" {
		return per.Evidence{}, per.ErrInvalidContentManifest
	}
	productID, productOK := snapshot.Value("product_id")
	warehouseID, warehouseOK := snapshot.Value("warehouse_id")
	quantity, err := parseQuantity(snapshot)
	if err != nil || !productOK || !warehouseOK {
		return per.Evidence{}, fmt.Errorf("inventory: cannot initialize schema from invalid state")
	}
	record, err := inventoryRecordJSON(productID, warehouseID, quantity)
	if err != nil {
		return per.Evidence{}, err
	}
	source := fmt.Sprintf(
		"(begin (deftype %s (field %s string required) (field %s string required) (field %s integer required (min 0))) (propose-content-set %s %s %s))",
		strconv.Quote(schemaID),
		strconv.Quote("product_id"),
		strconv.Quote("warehouse_id"),
		strconv.Quote("quantity"),
		strconv.Quote(schemaStatePath),
		strconv.Quote(schemaMediaType),
		strconv.Quote(string(record)),
	)
	program, err := per.CompileLispAI(source)
	if err != nil {
		return per.Evidence{}, fmt.Errorf("inventory: compile schema initialization: %w", err)
	}
	plan, err := program.EvaluateWithContent(ctx, snapshot, entity.runtime.Identity().RootCID, entity.contentStore, per.LispLimits{
		MaxSteps: 10000, MaxDepth: 64, MaxCollectionSize: 1000, MaxCallDepth: 64,
	})
	if err != nil {
		return per.Evidence{}, fmt.Errorf("inventory: evaluate schema initialization: %w", err)
	}
	return entity.runtime.RequestTransition(ctx, per.TransitionRequest{
		ID: transitionID, ActorID: actorID, Capability: SchemaWriteCapability,
		ExpectedVersion: snapshot.Version, Operation: plan.Operation(),
	})
}

func (entity *InventoryEntity) contentTransition(ctx context.Context, expectedVersion uint64, delta int64) (per.TransitionOperation, error) {
	if entity.contentStore == nil {
		return quantityChange{delta: delta}, nil
	}
	snapshot := entity.runtime.Snapshot()
	if snapshot.Version != expectedVersion || snapshot.ContentManifestCID == "" {
		return nil, per.ErrStaleVersion
	}
	manifestBytes, err := entity.contentStore.Get(ctx, per.ContentCID(snapshot.ContentManifestCID))
	if err != nil {
		return nil, fmt.Errorf("inventory: load current content manifest: %w", err)
	}
	manifest, err := per.DecodeContentManifest(manifestBytes)
	if err != nil {
		return nil, err
	}
	if manifest.RootCID != entity.runtime.Identity().RootCID || manifest.EntityVersion != expectedVersion {
		return nil, per.ErrInvalidContentManifest
	}
	hasSchema, hasState := false, false
	for _, entry := range manifest.Entries {
		if len(entry.Path) >= len("__per/schemas/") && entry.Path[:len("__per/schemas/")] == "__per/schemas/" {
			hasSchema = true
		}
		if entry.Path == schemaStatePath {
			hasState = true
		}
	}
	if !hasSchema || !hasState {
		return nil, fmt.Errorf("inventory: schema must be initialized before stock transitions")
	}
	productID, productOK := snapshot.Value("product_id")
	warehouseID, warehouseOK := snapshot.Value("warehouse_id")
	current, err := parseQuantity(snapshot)
	if err != nil || !productOK || !warehouseOK {
		return nil, fmt.Errorf("inventory: current state is invalid")
	}
	if delta > 0 && current > int64(^uint64(0)>>1)-delta {
		return nil, fmt.Errorf("inventory: quantity overflow")
	}
	if delta < 0 && current < -int64(^uint64(0)>>1)-1-delta {
		return nil, fmt.Errorf("inventory: quantity underflow")
	}
	record, err := inventoryRecordJSON(productID, warehouseID, current+delta)
	if err != nil {
		return nil, err
	}
	entry, err := per.StoreContentEntry(ctx, entity.contentStore, schemaStatePath, schemaMediaType, record)
	if err != nil {
		return nil, err
	}
	entries := append([]per.ContentEntry(nil), manifest.Entries...)
	replaced := false
	for i := range entries {
		if entries[i].Path == schemaStatePath {
			entries[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		return nil, per.ErrInvalidContentManifest
	}
	nextManifest, err := per.NewContentManifest(manifest.RootCID, expectedVersion+1, entries)
	if err != nil {
		return nil, err
	}
	return inventoryContentTransition{
		manifest: nextManifest, change: quantityChange{delta: delta}, expectedVersion: expectedVersion,
	}, nil
}

func inventoryRecordJSON(productID, warehouseID string, quantity int64) ([]byte, error) {
	value := map[string]any{
		"$type": schemaID,
		"fields": map[string]any{
			"product_id": productID,
			"warehouse_id": warehouseID,
			"quantity": quantity,
		},
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("inventory: encode typed record: %w", err)
	}
	return encoded, nil
}

type inventoryContentTransition struct {
	manifest        per.ContentManifest
	change          quantityChange
	expectedVersion uint64
}

func (operation inventoryContentTransition) Apply(state *per.MutableState) error {
	return operation.change.Apply(state)
}

func (operation inventoryContentTransition) ManifestForTransition() per.ContentManifest {
	return operation.manifest
}

func (operation inventoryContentTransition) ExpectedEntityVersion() (uint64, bool) {
	return operation.expectedVersion, true
}
