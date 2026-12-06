# Smart-WMS Inventory Schema Governance / Gobernanza del esquema de inventario

## ES — Contrato de dominio y contenido

La feature `examples/smart-wms/inventory` conecta ahora la memoria operativa de `InventoryEntity` con un record tipado persistente LISPAI.

### Modelo

- Una entidad representa un producto en un almacén.
- La memoria operativa conserva `product_id`, `warehouse_id` y `quantity`.
- El catálogo LISPAI conserva el esquema versionado `smart-wms.inventory@1`.
- El Content Manifest conserva el record JSON tipado en `smart-wms/inventory/state.json`.
- La cantidad del record debe ser un entero no negativo; producto y almacén son obligatorios.

### Inicialización

1. La entidad nace con un Content Manifest de génesis vacío cuando se configura un `ContentBlockStore`.
2. Un actor autenticado con la capacidad explícita `inventory.schema.initialize` llama `InitializeSchema`.
3. LISPAI define el esquema y propone el record inicial.
4. `LispProgramResult.Operation()` produce una operación gobernada que incluye el nuevo manifiesto.
5. `RequestTransition()` verifica autoridad, versión esperada, invariantes y validación de records tipados antes de persistir y confirmar.

La inicialización no concede autoridad implícita al propietario. La capacidad debe aparecer en sus grants.

### Evolución

Con `ContentStore` configurado, recepción, despacho y ajuste:

1. leen el manifiesto vinculado a la versión esperada;
2. calculan el nuevo valor dentro de la transición;
3. crean un bloque inmutable con el record tipado actualizado;
4. construyen el manifiesto de la siguiente versión;
5. presentan estado y manifiesto como una única operación a `RequestTransition()`.

El Transition Engine valida el record contra el catálogo persistente antes de confirmar la transición. Un rechazo de autoridad, versión, invariantes, persistencia o replicación no cambia la memoria confirmada.

Sin `ContentStore`, la feature conserva el comportamiento operativo anterior basado en memoria del runtime; no debe interpretarse como una entidad con catálogo de esquemas persistente.

### Alcance y límites

Esta integración cubre el contrato estructural del inventario y su sincronía con el estado operativo. No convierte el record JSON en una segunda fuente de autoridad: el estado de la entidad y su transición gobernada siguen siendo la frontera de commit.

La integración actual no implementa todavía reservas de stock, lotes, caducidad, unidades de medida, ubicaciones internas, concurrencia distribuida multi-writer ni recuperación específica de la feature. Esos comportamientos requieren invariantes y transiciones explícitas antes de incorporarse.

## EN — Domain and content contract

The `examples/smart-wms/inventory` feature now connects `InventoryEntity` operational memory to a persistent LISPAI typed record.

### Model

- One entity represents one product at one warehouse.
- Operational memory stores `product_id`, `warehouse_id`, and `quantity`.
- The LISPAI catalog stores the versioned schema `smart-wms.inventory@1`.
- The Content Manifest stores the typed JSON record at `smart-wms/inventory/state.json`.
- Quantity must be a non-negative integer; product and warehouse are required.

### Initialization

1. When a `ContentBlockStore` is configured, genesis creates an empty Content Manifest.
2. An authenticated actor with the explicit `inventory.schema.initialize` capability calls `InitializeSchema`.
3. LISPAI defines the schema and proposes the initial record.
4. `LispProgramResult.Operation()` creates a governed operation containing the new manifest.
5. `RequestTransition()` checks authority, expected version, invariants, and typed-record validation before persistence and commit.

Initialization does not implicitly grant authority to the owner. The capability must be present in the owner's grants.

### Evolution

When `ContentStore` is configured, receipt, dispatch, and adjustment:

1. read the manifest bound to the expected entity version;
2. calculate the new value inside the transition;
3. create an immutable block containing the updated typed record;
4. build the manifest for the next version;
5. submit state and manifest as one operation to `RequestTransition()`.

The Transition Engine validates the record against the persisted catalog before committing the transition. Rejection due to authority, version, invariants, persistence, or replication does not change committed memory.

Without `ContentStore`, the feature retains its previous runtime-memory behavior; it must not be described as having a persistent schema catalog.

### Scope and limits

This integration covers the inventory structural contract and its synchronization with operational state. It does not make the JSON record a second authority source: entity state and its governed transition remain the commit boundary.

The current integration does not yet implement stock reservations, lots, expiry, units of measure, internal locations, distributed multi-writer concurrency, or feature-specific recovery. Those behaviors require explicit invariants and transitions before being added.
