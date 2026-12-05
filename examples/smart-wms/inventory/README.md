# Inventory Entity / Entidad de Inventario

## ES — Qué hace

`examples/smart-wms/inventory` representa el stock de un producto dentro de un almacén. Su memoria contiene la identidad de producto, la identidad de almacén y la cantidad vigente. `Read` ofrece una instantánea de solo lectura; `Receive`, `Dispatch` y `Adjust` presentan propuestas al Transition Engine.

## Por qué existe y qué preserva

El stock no pertenece al servicio que recibe una petición HTTP ni a un proceso temporal. La entidad preserva continuidad de autoridad: solo el runtime confirma una transición después de autenticar, autorizar la capacidad `inventory.write`, comprobar la versión e invariantes y completar las fronteras configuradas.

## Invariantes y reglas

- Producto y almacén deben tener identificadores no vacíos.
- La cantidad inicial y toda cantidad confirmada deben ser enteros de 64 bits no negativos.
- Recepción y despacho aceptan solo cantidades positivas; un ajuste no puede ser cero.
- Un despacho que excedería existencias se rechaza antes del commit.
- Desbordamientos aritméticos y versiones obsoletas se rechazan.

## Propiedad emergente e integración

Las recepciones, despachos y ajustes aceptados avanzan versión y producen evidencia causal enlazada. La feature no implementa persistencia por sí misma: delega en los puertos del runtime. Los servicios WMS futuros podrán coordinar órdenes y traslados, pero no escribirán stock directamente; propondrán transiciones a esta entidad.

## EN — What it does

`examples/smart-wms/inventory` represents one product's stock at one warehouse. Its memory contains product identity, warehouse identity, and current quantity. `Read` returns a read-only snapshot; `Receive`, `Dispatch`, and `Adjust` submit proposals to the Transition Engine.

## Why it exists and what it preserves

Stock does not belong to an HTTP request service or a temporary process. The entity preserves continuity of authority: only the runtime commits a transition after actor authentication, `inventory.write` capability authorization, version and invariant checks, and successful configured boundaries.

## Invariants and rules

- Product and warehouse identifiers must be non-empty.
- Initial and committed quantities must be non-negative signed 64-bit integers.
- Receipt and dispatch accept positive quantities only; adjustment cannot be zero.
- Dispatch that would exceed available stock is rejected before commit.
- Arithmetic overflow and stale versions are rejected.

## Emergent property and integration

Accepted receipts, dispatches, and adjustments advance the version and produce linked causal evidence. The feature does not implement persistence itself; it delegates through runtime ports. Future WMS services may coordinate orders and transfers, but they will not write stock directly; they will propose transitions to this entity.
