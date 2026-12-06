// Package inventory models stock for one product at one warehouse as a persistent entity.
//
// ES: La feature mantiene juntas su identidad de dominio, invariantes, transiciones y
// pruebas. El runtime PER conserva la autoridad final de commit; este paquete no expone
// el runtime interno ni una operación de escritura directa. Cada cambio es una propuesta
// enviada por RequestTransition.
//
// EN: This feature keeps its domain identity, invariants, transitions, and tests together.
// The PER runtime retains final commit authority; this package exposes neither its
// internal runtime nor a direct-write operation. Every change is a proposal sent through
// RequestTransition.
package inventory

import (
	"context"
	"fmt"
	"math"
	"strconv"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// WriteCapability is required for every stock-changing transition.
// ES: Los adaptadores de autoridad deben conceder esta capacidad al actor autorizado.
// EN: Authority configuration must grant this capability to an authorized actor.
const WriteCapability = "inventory.write"

const quantityKey = "quantity"

// Config declares the identity, initial stock, and runtime boundaries for one inventory entity.
// ES: Una instancia representa exactamente un producto en un almacén; no es una colección.
// EN: One instance represents exactly one product at one warehouse; it is not a collection.
type Config struct {
	Identity      per.Identity
	Authority     per.Authority
	ProductID     string
	WarehouseID   string
	Initial       int64
	Authenticator per.Authenticator
	Persister     per.Persister
	Replicator    per.Replicator
	ContentStore  per.ContentBlockStore
}

// InventoryEntity governs the stock evolution of one product/warehouse pair.
//
// ES: El runtime queda privado para que consumidores de la feature solo puedan leer o
// solicitar recepción, despacho y ajuste. El producto y almacén forman parte de la
// memoria persistente; la cantidad nunca puede ser negativa.
// EN: The runtime stays private so feature consumers can only read or request receipt,
// dispatch, and adjustment. Product and warehouse belong to persistent memory; quantity
// can never become negative.
type InventoryEntity struct {
	runtime      *per.Entity
	contentStore per.ContentBlockStore
}

// Snapshot is the domain-readable state of an InventoryEntity.
// ES: Es un valor de lectura; no contiene acceso para cambiar stock.
// EN: It is a read value and contains no access for changing stock.
type Snapshot struct {
	Version     uint64
	ProductID   string
	WarehouseID string
	Quantity    int64
}

// New creates an inventory entity after checking its domain identity and initial stock.
// ES: La cantidad inicial debe ser no negativa y ambas referencias de dominio obligatorias.
// EN: Initial quantity must be non-negative and both domain references are required.
func New(config Config) (*InventoryEntity, error) {
	if config.ProductID == "" || config.WarehouseID == "" {
		return nil, fmt.Errorf("inventory: product ID and warehouse ID are required")
	}
	if config.Initial < 0 {
		return nil, fmt.Errorf("inventory: initial quantity cannot be negative")
	}
	state := map[string]string{
		"product_id":   config.ProductID,
		"warehouse_id": config.WarehouseID,
		quantityKey:    strconv.FormatInt(config.Initial, 10),
	}
	runtime, err := per.NewEntity(per.Config{
		Identity:      config.Identity,
		Authority:     config.Authority,
		Initial:       state,
		Authenticator: config.Authenticator,
		Persister:     config.Persister,
		Replicator:    config.Replicator,
		ContentStore:  config.ContentStore,
		Invariants:    []per.Invariant{requireInventoryIdentity, RequireNonNegativeQuantity},
	})
	if err != nil {
		return nil, fmt.Errorf("inventory: create persistent entity: %w", err)
	}
	return &InventoryEntity{runtime: runtime, contentStore: config.ContentStore}, nil
}

// Read returns the current committed stock and its version without exposing mutable state.
// ES: La versión acompaña la lectura para que toda transición declare su expectativa causal.
// EN: Version accompanies the read so every transition can declare its causal expectation.
func (entity *InventoryEntity) Read() Snapshot {
	state := entity.runtime.Snapshot()
	productID, _ := state.Value("product_id")
	warehouseID, _ := state.Value("warehouse_id")
	quantity, _ := parseQuantity(state)
	return Snapshot{Version: state.Version, ProductID: productID, WarehouseID: warehouseID, Quantity: quantity}
}

// Receive proposes a positive stock receipt through the PER Transition Engine.
// ES: Una recepción no confirma directamente; autenticación, autoridad, invariante,
// evidencia, persistencia y replicación se aplican antes del commit.
// EN: Receipt does not commit directly; authentication, authority, invariants, evidence,
// persistence, and replication apply before commit.
func (entity *InventoryEntity) Receive(ctx context.Context, transitionID, actorID string, expectedVersion, quantity int64) (per.Evidence, error) {
	if quantity <= 0 {
		return per.Evidence{}, fmt.Errorf("inventory: receipt quantity must be positive")
	}
	return entity.change(ctx, transitionID, actorID, expectedVersion, quantity)
}

// Dispatch proposes a positive stock issue; the entity rejects stock below zero.
// ES: La decisión de suficiencia ocurre en una transición serializada y protegida por
// la invariante, no en un servicio orquestador.
// EN: The sufficiency decision occurs in a serialized transition protected by the
// invariant, not in an orchestrating service.
func (entity *InventoryEntity) Dispatch(ctx context.Context, transitionID, actorID string, expectedVersion, quantity int64) (per.Evidence, error) {
	if quantity <= 0 {
		return per.Evidence{}, fmt.Errorf("inventory: dispatch quantity must be positive")
	}
	return entity.change(ctx, transitionID, actorID, expectedVersion, -quantity)
}

// Adjust proposes a signed stock correction through the same transition boundary.
// ES: El ajuste cero no representa evolución; todo ajuste negativo debe conservar stock
// no negativo y todo desbordamiento aritmético se rechaza.
// EN: A zero adjustment is not evolution; negative adjustments must preserve non-negative
// stock and arithmetic overflow is rejected.
func (entity *InventoryEntity) Adjust(ctx context.Context, transitionID, actorID string, expectedVersion, delta int64) (per.Evidence, error) {
	if delta == 0 {
		return per.Evidence{}, fmt.Errorf("inventory: adjustment must not be zero")
	}
	return entity.change(ctx, transitionID, actorID, expectedVersion, delta)
}

func (entity *InventoryEntity) change(ctx context.Context, transitionID, actorID string, expectedVersion, delta int64) (per.Evidence, error) {
	if expectedVersion < 0 {
		return per.Evidence{}, fmt.Errorf("inventory: expected version cannot be negative")
	}
	operation, err := entity.contentTransition(ctx, uint64(expectedVersion), delta)
	if err != nil {
		return per.Evidence{}, err
	}
	return entity.runtime.RequestTransition(ctx, per.TransitionRequest{
		ID:              transitionID,
		ActorID:         actorID,
		Capability:      WriteCapability,
		ExpectedVersion: uint64(expectedVersion),
		Operation:       operation,
	})
}

type quantityChange struct{ delta int64 }

func (change quantityChange) Apply(state *per.MutableState) error {
	current, err := parseQuantity(state)
	if err != nil {
		return err
	}
	if change.delta > 0 && current > math.MaxInt64-change.delta {
		return fmt.Errorf("inventory: quantity overflow")
	}
	if change.delta < 0 && current < math.MinInt64-change.delta {
		return fmt.Errorf("inventory: quantity underflow")
	}
	state.Set(quantityKey, strconv.FormatInt(current+change.delta, 10))
	return nil
}

// RequireNonNegativeQuantity is the inventory-owned invariant applied before every commit.
// ES: El estado malformado también se rechaza; no se interpreta silenciosamente como cero.
// EN: Malformed state is rejected too; it is never silently interpreted as zero.
func RequireNonNegativeQuantity(snapshot per.Snapshot) error {
	quantity, err := parseQuantity(snapshot)
	if err != nil {
		return err
	}
	if quantity < 0 {
		return fmt.Errorf("inventory: quantity cannot be negative")
	}
	return nil
}

func requireInventoryIdentity(snapshot per.Snapshot) error {
	productID, productExists := snapshot.Value("product_id")
	warehouseID, warehouseExists := snapshot.Value("warehouse_id")
	if !productExists || productID == "" || !warehouseExists || warehouseID == "" {
		return fmt.Errorf("inventory: product and warehouse identity must be present")
	}
	return nil
}

func parseQuantity(state interface{ Value(string) (string, bool) }) (int64, error) {
	value, exists := state.Value(quantityKey)
	if !exists {
		return 0, fmt.Errorf("inventory: quantity is missing")
	}
	quantity, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("inventory: quantity must be a signed 64-bit integer: %w", err)
	}
	return quantity, nil
}
