# Arquitectura de PrismaTec PER / PrismaTec PER Architecture

## ES — Una estructura que explica el sistema

PER adopta una **arquitectura por responsabilidades, organizada por dominio y orientada a features**. No busca maximizar capas ni dividir cada función en una abstracción. La regla de legibilidad es: una persona debe poder encontrar una idea en el directorio que lleva su nombre, seguir la transición sin perseguir referencias por todo el repositorio y distinguir con claridad teoría, núcleo y experimento.

### Principios de estructura

1. **Feature-first en el dominio:** cada feature agrupa su modelo, reglas e invariantes; las dependencias externas se mantienen en el borde.
2. **Clean Architecture pragmática:** el dominio no importa infraestructura. El runtime define puertos pequeños (`Authenticator`, `Persister`, `Replicator`); los adaptadores concretos se conectan desde el borde.
3. **Un concepto, un archivo cuando mejora la lectura:** el paquete `runtime` se divide por responsabilidades (`identity.go`, `authority.go`, `memory.go`, `evidence.go`, `transition.go`). Los archivos colaboran dentro del mismo paquete para conservar encapsulación y evitar interfaces/capas prematuras.
4. **Servicios coordinan, entidades deciden:** los orquestadores componen propuestas; las reglas e invariantes siguen siendo propiedad de las entidades.
5. **No crear estructura vacía:** no agregar capas, directorios o patrones hasta que exista una responsabilidad concreta y un límite que proteger.

### Mapa actual

```text
runtime/                 Núcleo PER; puerta única de transición y conceptos transversales
  entity.go              Entidad soberana y construcción/lecturas seguras
  transition.go          Propuesta y flujo único RequestTransition
  identity.go            RootCID, NodeID y PeerID
  authority.go           Autoridad y autenticación
  memory.go              Snapshot, borrador aislado y copias
  evidence.go            Evidencia causal y record
  adapters.go            Puertos de persistencia, replicación y reconciliación
  outbox.go              Outbox durable y recuperación de entregas
  replication_http.go    Transporte HTTP(S) autenticado y receptor
  errors.go              Errores estables del runtime
  *_test.go              Pruebas de contratos del núcleo
examples/smart-wms/      Experimento de dominio; crecerá por feature
  inventory/             Reglas e invariantes de inventario
  wms.go                 Composición/orquestación del experimento

docs/                    Teoría y especificaciones bilingües
```

### Cómo crecer sin volverlo monolítico

Al implementar Smart-WMS, organizar por feature —por ejemplo `inventory/`, `purchaseorder/`, `salesorder/`, `transfer/`, `warehouse/`— y dentro de cada feature mantener juntas entidad, reglas, transiciones y pruebas. Si aparece persistencia real, agregar adaptadores bajo el borde de infraestructura y conectarlos mediante los puertos del runtime; no importar almacenamiento desde el dominio. Extraer un paquete compartido únicamente cuando haya una regla realmente común y estable.

Cada feature debe documentar en español e inglés qué hace, por qué existe, qué principio preserva, qué propiedad permite y cómo integra el modelo PER. Los tests del runtime prueban contratos; los tests del feature prueban reglas del dominio.

### Sello de desarrollo de yecharlot

El sello es **claridad antes que ceremonia**: nombres que cuentan el modelo, archivos pequeños con una responsabilidad legible, comentarios bilingües que explican el porqué, invariantes al lado de la entidad que protegen y un camino de mutación único y fácil de auditar. Esta convención guía futuras contribuciones; no sustituye la teoría de continuidad de autoridad.

## EN — A structure that explains the system

PER uses a **responsibility-based architecture organized by domain and oriented around features**. It does not seek to maximize layers or split every function into an abstraction. The readability rule is: a person should find an idea in the directory named for it, follow a transition without chasing references across the repository, and clearly distinguish theory, core, and experiment.

### Structural principles

1. **Feature-first domain:** each feature groups its model, rules, and invariants; external dependencies stay at the edge.
2. **Pragmatic Clean Architecture:** the domain does not import infrastructure. The runtime defines small ports (`Authenticator`, `Persister`, `Replicator`); concrete adapters connect at the edge.
3. **One concept per file when it improves reading:** `runtime` is split by responsibility (`identity.go`, `authority.go`, `memory.go`, `evidence.go`, `transition.go`). Files collaborate in one package to preserve encapsulation and avoid premature interfaces/layers.
4. **Services coordinate; entities decide:** orchestrators compose proposals; rules and invariants remain owned by entities.
5. **Do not create empty structure:** add layers, directories, or patterns only when a concrete responsibility and boundary exist.

### Current map

```text
runtime/                 PER core; sole transition gate and cross-cutting concepts
  entity.go              Sovereign entity and safe construction/reads
  transition.go          Proposal and sole RequestTransition flow
  identity.go            RootCID, NodeID, and PeerID
  authority.go           Authority and authentication
  memory.go              Snapshot, isolated draft, and copies
  evidence.go            Causal evidence and record
  adapters.go            Persistence, replication, and reconciliation ports
  outbox.go              Durable outbox and delivery recovery
  replication_http.go    Authenticated HTTP(S) transport and receiver
  errors.go              Stable runtime errors
  *_test.go              Core contract tests
examples/smart-wms/      Domain experiment; grows by feature
  inventory/             Inventory rules and invariants
  wms.go                 Experiment composition/orchestration

docs/                    Bilingual theory and specifications
```

### How to grow without becoming a monolith

As Smart-WMS is implemented, organize by feature—for example `inventory/`, `purchaseorder/`, `salesorder/`, `transfer/`, and `warehouse/`—and keep each feature's entity, rules, transitions, and tests together. If real persistence appears, add adapters at the infrastructure edge and connect them through runtime ports; do not import storage from the domain. Extract a shared package only when a genuinely common, stable rule exists.

Each feature should document in Spanish and English what it does, why it exists, which principle it preserves, what property it enables, and how it integrates with PER. Runtime tests verify contracts; feature tests verify domain rules.

### yecharlot's development signature

The signature is **clarity before ceremony**: names that express the model, small files with a readable responsibility, bilingual comments that explain why, invariants next to the entity they protect, and one mutation path that is easy to audit. This convention guides future contributions; it does not replace the theory of continuity of authority.
