# Foundational integration addendum / Adenda de integración fundacional

This document extends the existing PER Manifest without replacing it. The original principles remain normative: the Persistent Entity is the unit of continuity; authority belongs to the entity; every persistent mutation passes through `RequestTransition()`; processes, applications, hosts, and transports are replaceable; internal capabilities do not become independent sovereign services.

Este documento amplía el Manifiesto vigente de PER sin sustituirlo. Se mantienen como normativos sus principios: la Persistent Entity es la unidad de continuidad; la autoridad pertenece a la entidad; toda mutación persistente atraviesa `RequestTransition()`; procesos, aplicaciones, hosts y transportes son reemplazables; las capacidades internas no se convierten en servicios soberanos independientes.

## 1. Identity, version, and content / Identidad, versión y contenido

- **RootCID** identifies the persistent entity across its versions, processes, applications, and custodians.
- **Entity Version** identifies a committed evolution of that entity.
- **Content Manifest CID** identifies the immutable manifest describing the content composition of one version.
- **IPFS CID** identifies an addressed content block or DAG node; it is not an entity authority token and does not replace RootCID.

A versioned content manifest may reference data, schemas, symbolic programs, functions, WASM modules, policies, endpoint descriptions, documents, and other resources. A content change that is accepted as an entity evolution creates a new entity version and a new manifest reference while preserving RootCID.

The runtime now persists a typed, canonical Content Manifest for each committed version and binds its CID into both the snapshot and causal evidence. HTTP replication transfers the manifest and referenced blocks through Ed25519-signed HTTP(S) envelopes before persisting the corresponding entity record; history synchronization can pull missing blocks before appending records. The current `FileContentStore` is a local immutable block store using CIDv1 raw/SHA-256 identifiers, not an IPFS network adapter. Kademlia/GossipSub, pinning, provider discovery, chunked DAG/file transport, and garbage collection remain separate work.

- **RootCID** identifica la entidad persistente a través de sus versiones, procesos, aplicaciones y custodios.
- **Entity Version** identifica una evolución confirmada de esa entidad.
- **Content Manifest CID** identifica el manifiesto inmutable que describe la composición de contenido de una versión.
- **IPFS CID** identifica un bloque o nodo DAG direccionado por contenido; no es un token de autoridad de la entidad ni sustituye RootCID.

Un manifiesto versionado puede referenciar datos, esquemas, programas simbólicos, funciones, módulos WASM, políticas, descripciones de endpoints, documentos y otros recursos. Un cambio de contenido aceptado como evolución de la entidad genera una nueva versión y una nueva referencia de manifiesto, conservando RootCID.

El runtime ya persiste un Content Manifest tipado y canónico por cada versión confirmada y vincula su CID tanto al snapshot como a la evidencia causal. La replicación HTTP transfiere el manifiesto y sus bloques referenciados mediante sobres HTTP(S) firmados con Ed25519 antes de persistir el registro de entidad correspondiente; la sincronización de historial puede descargar los bloques faltantes antes de anexar registros. El `FileContentStore` actual es un almacén local e inmutable de bloques que utiliza identificadores CIDv1 raw/SHA-256, no un adaptador de red IPFS. Kademlia/GossipSub, pinning, descubrimiento de proveedores, transporte de archivos/DAG fragmentados y garbage collection siguen siendo trabajos separados.

## 2. Endogenous logical and symbolic capabilities / Capacidades lógicas y simbólicas endógenas

LISPAI, Zyrion, Mind, Gene, Pulse, Memory, Capability, and Identity remain internal capabilities of the Persistent Entity.

- **LISPAI** represents, transforms, composes, and evaluates symbolic programs and structures. The bounded PER runtime supports S-expressions, lexical closures, quote/eval, define/lambda/defun/apply/set!, control forms, bounded macros and quasiquote, isolated modules with explicit exports, immutable maps, typed records, deterministic JSON conversion, arithmetic and list/string operations. With `EvaluateWithContent`, it reads versioned text, evaluates stored programs, loads CID-keyed modules, and proposes memory/content evolution. Plans remain bound to the source snapshot version and take effect only through `RequestTransition()`; macro expansion cannot emit persistent effects.
- **Zyrion** provides the ternary values 0, 1, and 2. Value 2 opens another evaluation level under the same rule. It must not be silently coerced to false or true.
- **Mind** evaluates and decides; its decision does not grant authority.
- **Gene** executes capabilities only through explicit capability boundaries and sandbox contracts.
- **Pulse** expresses interaction and communication between entities; a transport library does not replace its semantics.

LISPAI evaluation produces a plan. The plan only mutates entity state when submitted through `RequestTransition()`. The interpreter does not receive an Entity pointer and cannot mutate committed memory directly.

LISPAI, Zyrion, Mind, Gene, Pulse, Memory, Capability e Identity siguen siendo capacidades internas de la Persistent Entity.

- **LISPAI** representa, transforma, compone y evalúa programas y estructuras simbólicas. El runtime acotado de PER admite S-expressions, closures léxicos, quote/eval, define/lambda/defun/apply/set!, formas de control, macros y quasiquote acotados, módulos aislados con exportaciones explícitas, mapas inmutables, records tipados, conversión JSON determinista, aritmética y operaciones de listas/cadenas. Mediante `EvaluateWithContent` lee texto versionado, evalúa programas almacenados, carga módulos identificados por CID y propone evolución de memoria/contenido. Los planes permanecen vinculados a la versión del snapshot de origen y solo producen efecto mediante `RequestTransition()`; la expansión de macros no puede emitir efectos persistentes.
- **Zyrion** proporciona los valores ternarios 0, 1 y 2. El valor 2 abre otro nivel de evaluación bajo la misma regla. Nunca debe convertirse silenciosamente en falso o verdadero.
- **Mind** evalúa y decide; su decisión no concede autoridad.
- **Gene** ejecuta capacidades únicamente mediante fronteras explícitas de capacidad y contratos de aislamiento.
- **Pulse** expresa interacción y comunicación entre entidades; una biblioteca de transporte no sustituye su semántica.

La evaluación LISPAI produce un plan. Ese plan solo modifica el estado de la entidad cuando se presenta mediante `RequestTransition()`. El intérprete no recibe un puntero a Entity y no puede modificar directamente la memoria confirmada.

## 3. Zyrion semantics / Semántica Zyrion

`0` and `1` are terminal results. `2` requires an explicit next-level frame. The same evaluator rule is reused at each level. The terminal 0/1 result propagates as the resolved result. Missing expansion, cycles, cancellation, and resource limits leave the result unresolved and fail closed.

The current implementation deliberately does not invent generic ternary truth tables or operators. Their semantics must be recovered from the original Zyrion design and specified before adding compound operators. Zyrion can be attached to REP invariants through `ZyrionTrueInvariant`: only a resolved 1 satisfies the invariant.

`0` y `1` son resultados terminales. `2` exige un marco explícito del siguiente nivel. La misma regla evaluadora se reutiliza en cada nivel. El resultado terminal 0/1 se propaga como resultado resuelto. La falta de expansión, los ciclos, la cancelación y los límites de recursos mantienen el resultado indeterminado y provocan un fallo seguro.

La implementación actual no inventa tablas de verdad ni operadores ternarios genéricos. Sus semánticas deben recuperarse del diseño original de Zyrion y especificarse antes de añadir operadores compuestos. Zyrion puede conectarse a invariantes REP mediante `ZyrionTrueInvariant`: solo un 1 resuelto satisface la invariante.

## 4. Communication and distribution / Comunicación y distribución

- **Outbox durable** preserves pending delivery and retry state. It is a reliability mechanism, not the semantic definition of Pulse, not consensus, and not authority.
- **HTTP(S)** is an existing authenticated replication adapter in PER.
- **libp2p** may provide peer transport and secure connections.
- **Kademlia** may provide peer/content/provider discovery.
- **GossipSub** may distribute announcements and topic messages.
- **Pulse** remains the entity-level interaction contract above those transports.

Discovery, transport, gossip, replication, and consensus are separate responsibilities. A received message or gossip announcement is not an authorized state transition. Any persistent effect must be verified and pass through `RequestTransition()`.

- **Outbox durable** conserva entregas pendientes y estado de reintentos. Es un mecanismo de fiabilidad, no la definición semántica de Pulse, no es consenso y no es autoridad.
- **HTTP(S)** es un adaptador de replicación autenticada ya existente en PER.
- **libp2p** puede proporcionar transporte entre pares y conexiones seguras.
- **Kademlia** puede proporcionar descubrimiento de pares, contenido y proveedores.
- **GossipSub** puede distribuir anuncios y mensajes por temas.
- **Pulse** conserva el contrato de interacción a nivel de entidad por encima de esos transportes.

Descubrimiento, transporte, gossip, replicación y consenso son responsabilidades distintas. Un mensaje recibido o un anuncio gossip no constituye una transición de estado autorizada. Todo efecto persistente debe verificarse y pasar por `RequestTransition()`.

## 5. Applications, authentication, and endpoints / Aplicaciones, autenticación y endpoints

Users, credentials, sessions, roles, policies, organizations, endpoint definitions, and domain objects may be modelled as Persistent Entities. Routers and services coordinate requests but do not become alternative authorities over entity state. Endpoint definitions and access policies may themselves be versioned content associated with entities.

This is an architectural application path, not an assertion that authentication entities, role entities, policy entities, or endpoint entities are already implemented in the current branch.

Usuarios, credenciales, sesiones, roles, políticas, organizaciones, definiciones de endpoints y objetos de dominio pueden modelarse como Persistent Entities. Routers y servicios coordinan solicitudes, pero no se convierten en autoridades alternativas sobre el estado de las entidades. Las definiciones de endpoints y políticas de acceso pueden ser contenido versionado asociado a entidades.

Esta es una vía arquitectónica para aplicaciones, no una afirmación de que las entidades de autenticación, roles, políticas o endpoints ya estén implementadas en la rama actual.

## 6. Implementation status / Estado de implementación

Implemented in this slice:
- bounded recursive Zyrion evaluator with trace, cycle/depth/step protection, cancellation, and fail-closed unresolved state;
- adapter that allows only resolved Zyrion value 1 to satisfy a REP invariant;
- typed, canonical Content Manifest per entity version, with immutable CIDv1 raw/SHA-256 blocks;
- local `FileContentStore`, read-after-write verification, and block/manifest integrity checks;
- manifest CID bound to snapshot and causal evidence, checked during journal recovery;
- LISPAI content reads, stored-program evaluation, isolated modules with explicit exports, bounded macros/quasiquote, typed records/maps, JSON data conversion, and content mutation proposals, all snapshot-version-bound and governed by `RequestTransition()`.

Not implemented by this slice:
- IPFS network integration, pinning, provider discovery, remote content-block replication, and garbage collection;
- full LISPAI compatibility with Common Lisp or the complete historical AlsetOS language, declarative type/schema definitions and migrations, compiler/bytecode, and Gene sandbox integration;
- complete Mind/Gene/Pulse implementation and signed Pulse protocol;
- libp2p, Kademlia, GossipSub adapters in PER;
- distributed consensus/quorum, multiwriter conflict resolution, full HA, and Owner rotation.

Implementado en esta etapa:
- evaluador Zyrion recursivo y acotado, con traza, protección de ciclos/profundidad/pasos, cancelación y estado indeterminado fail-closed;
- adaptador que solo permite que el valor Zyrion 1 resuelto satisfaga una invariante REP;
- Content Manifest tipado y canónico por versión de entidad, con bloques CIDv1 raw/SHA-256 inmutables;
- `FileContentStore` local, verificación read-after-write e integridad de bloques/manifiestos;
- CID del manifiesto vinculado al snapshot y a la evidencia causal, y verificado durante la recuperación del journal;
- lectura de contenido, evaluación de programas almacenados, módulos aislados con exportaciones explícitas, macros/quasiquote acotados, records/maps tipados, conversión JSON y propuestas de mutación de contenido desde LISPAI, vinculadas a la versión del snapshot y gobernadas por `RequestTransition()`.

No implementado por esta etapa:
- integración con la red IPFS, pinning, descubrimiento de proveedores, replicación remota de bloques de contenido y garbage collection;
- compatibilidad completa LISPAI con Common Lisp o con todo el lenguaje histórico de AlsetOS, definiciones declarativas de tipos/esquemas y migraciones, compilador/bytecode e integración con sandbox Gene;
- implementación completa de Mind/Gene/Pulse y protocolo Pulse firmado;
- adaptadores libp2p, Kademlia y GossipSub en PER;
- consenso/quórum distribuido, resolución multiwriter, HA completa y rotación de Owner.

## 7. Non-negotiable boundary / Frontera no negociable

The original PER Manifest remains authoritative. No feature in this addendum introduces a second mutation path, makes a transport a source of authority, equates RootCID with a version-specific content CID, or turns internal organism capabilities into independent sovereign services.

El Manifiesto original de PER continúa siendo la autoridad. Ninguna funcionalidad de esta adenda introduce una segunda vía de mutación, convierte un transporte en fuente de autoridad, equipara RootCID con el CID de contenido de una versión específica ni transforma capacidades internas del organismo en servicios soberanos independientes.
