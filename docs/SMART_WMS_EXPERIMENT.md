# Experimento Smart-WMS / Smart-WMS Experiment

## ES

Smart-WMS valida la teoría a través de WarehouseEntity, InventoryEntity, PurchaseOrderEntity, SalesOrderEntity y TransferEntity. Cada entidad gobierna sus invariantes, autoridad y transiciones mediante el Transition Engine; los servicios solo coordinan propuestas.

La primera feature implementada es `examples/smart-wms/inventory/`: una InventoryEntity representa un producto en un almacén, ofrece recepción, despacho y ajuste, rechaza existencias negativas y produce evidencia causal. Sus pruebas validan autoridad, versión, fallos de adaptadores y ausencia de commit en operaciones rechazadas.

La composición de Warehouse, Purchase Order, Sales Order y Transfer, así como flujos entre ellas y adaptadores durables, sigue siendo trabajo futuro. Este experimento no se presenta como WMS de producción.

## EN

Smart-WMS validates the theory through WarehouseEntity, InventoryEntity, PurchaseOrderEntity, SalesOrderEntity, and TransferEntity. Each entity governs its invariants, authority, and transitions through the Transition Engine; services only coordinate proposals.

The first implemented feature is `examples/smart-wms/inventory/`: an InventoryEntity represents one product at one warehouse, offers receipt, dispatch, and adjustment, rejects negative stock, and produces causal evidence. Its tests validate authority, versioning, adapter failures, and the absence of commits for rejected operations.

Warehouse, Purchase Order, Sales Order, and Transfer composition, their inter-entity flows, and durable adapters remain future work. This experiment is not represented as a production WMS.
