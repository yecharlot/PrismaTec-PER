# Experimento Smart-WMS / Smart-WMS Experiment

## ES

Smart-WMS valida la teoría a través de WarehouseEntity, InventoryEntity, PurchaseOrderEntity, SalesOrderEntity y TransferEntity. Cada entidad debe poseer RootCID, memoria, autoridad, capacidades, invariantes y transiciones propias, y producir evidencia causal al evolucionar.

Los servicios son orquestadores: localizan entidades y presentan propuestas. No poseen la autoridad para mutar sus estados ni alojan invariantes que deban pertenecer a la entidad. InventoryEntity, por ejemplo, debe impedir cantidades negativas dentro de su evaluación de transición.

El código de ejemplo actual define el paquete de dominio y una invariante de cantidad; la composición de las cinco entidades, sus políticas de autoridad, los flujos de compra/venta/transferencia y adaptadores durables son trabajo incremental, no capacidades ya implementadas. Esta distinción evita presentar un experimento incompleto como WMS de producción.

## EN

Smart-WMS validates the theory through WarehouseEntity, InventoryEntity, PurchaseOrderEntity, SalesOrderEntity, and TransferEntity. Each entity must own its RootCID, memory, authority, capabilities, invariants, and transitions, and produce causal evidence as it evolves.

Services are orchestrators: they locate entities and submit proposals. They do not own authority to mutate entity state or host invariants that belong to the entity. InventoryEntity, for example, must prevent negative quantities during transition evaluation.

The current example code defines the domain package and a quantity invariant; composition of all five entities, their authority policies, purchase/sales/transfer flows, and durable adapters are incremental work, not capabilities already implemented. This distinction prevents an incomplete experiment from being presented as a production WMS.
