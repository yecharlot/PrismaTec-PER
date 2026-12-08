# Modelo de Entidad / Entity Model

## ES

La entidad reúne identidad, memoria, historia, capacidades, autoridad, invariantes, transiciones, versión y gobernanza. No es un `struct` con datos: es una unidad soberana de evolución cuyas fronteras se hacen cumplir por el Transition Engine.

El estado confirmado es privado. Las lecturas producen snapshots defensivos; las operaciones reciben un borrador de transición aislado. Una transición aceptada avanza versión y enlaza evidencia causal. Cada entidad debe definir invariantes iniciales y de evolución.

El modelo genérico de referencia ofrece memoria clave/valor para exponer el ciclo, no pretende ser el esquema de dominio definitivo. Las entidades de negocio deben encapsular propuestas, vocabulario e invariantes propios.

## EN

An entity brings together identity, memory, history, capabilities, authority, invariants, transitions, version, and governance. It is not a `struct` of data: it is a sovereign unit of evolution whose boundaries are enforced by the Transition Engine.

Committed state is private. Reads produce defensive snapshots; operations receive an isolated transition draft. An accepted transition advances the version and links causal evidence. Each entity must define initial and evolutionary invariants.

The generic reference model offers key/value memory to expose the lifecycle; it is not intended as the definitive domain schema. Business entities should encapsulate their own proposals, vocabulary, and invariants.
