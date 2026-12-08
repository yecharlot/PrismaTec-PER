# Manifiesto / Manifest

## ES — PrismaTec PER

PrismaTec PER (Persistent Entity Runtime) formaliza una intuición compartida por PrismaTEC-Core y AlsetOS: la continuidad computacional debe pertenecer a entidades persistentes, no a procesos, aplicaciones o nodos efímeros. No es una base de datos, actor system, framework web, motor de workflows ni plataforma de agentes.

La innovación central es la **continuidad de autoridad**. Una entidad mantiene autoridad legítima sobre la evolución de su estado. Persistencia, contenido direccionado e intercambio entre nodos son medios; ninguno sustituye la autoridad.

Toda modificación debe atravesar `RequestTransition()`. El runtime autentica al actor, verifica autoridad y capacidad, evalúa invariantes, ejecuta sobre un borrador, crea evidencia causal, registra la transición para persistencia y replicación y confirma únicamente cuando esas fronteras responden con éxito. No hay mutación directa del estado confirmado.

RootCID es identidad conceptual; NodeID, custodia actual; PeerID, identidad de transporte. Mantenerlos separados permite que una entidad continúe aunque cambien su proceso, nodo o conexión.

Mind, Gene, Pulse, Memory, Capability e Identity se entienden como capacidades internas de la entidad: decidir, ejecutar, interactuar, continuar, limitar autoridad e identificarse. Smart-WMS será un experimento de validación, no el propósito último del runtime.

El código está subordinado a la teoría: ante una contradicción, se corrige la implementación. Esta referencia define fronteras y flujo. El runtime actual ofrece persistencia local durable mediante IPFSStore/Pebble cuando se configura explícitamente; esto no implica consenso distribuido, gobernanza global ni durabilidad automática en cualquier despliegue.

## EN — PrismaTec PER

PrismaTec PER (Persistent Entity Runtime) formalizes an intuition shared by PrismaTEC-Core and AlsetOS: computational continuity should belong to persistent entities, not ephemeral processes, applications, or nodes. It is not a database, actor system, web framework, workflow engine, or agent platform.

The central innovation is **continuity of authority**. An entity retains legitimate authority over the evolution of its state. Persistence, content addressing, and exchange between nodes are means; none replaces authority.

Every modification must pass through `RequestTransition()`. The runtime authenticates the actor, verifies authority and capability, evaluates invariants, executes against a draft, creates causal evidence, registers the transition for persistence and replication, and commits only when those boundaries succeed. There is no direct mutation of committed state.

RootCID is conceptual identity; NodeID is current custody; PeerID is transport identity. Keeping them separate lets an entity continue when its process, node, or connection changes.

Mind, Gene, Pulse, Memory, Capability, and Identity are understood as internal entity capabilities: deciding, executing, interacting, continuing, bounding authority, and identifying. Smart-WMS is a validation experiment, not the runtime's ultimate purpose.

Code is subordinate to theory: when they contradict, implementation must be corrected. This reference defines boundaries and flow. The current runtime provides durable local persistence through IPFSStore/Pebble when explicitly configured; this does not imply distributed consensus, global governance, or automatic durability in every deployment.
