# PrismaTec PER

**PrismaTec PER — Persistent Entity Runtime** es la formalización de la continuidad de autoridad: procesos, aplicaciones y nodos pueden ser temporales; la entidad persiste como unidad soberana de evolución.

**PrismaTec PER — Persistent Entity Runtime** formalizes continuity of authority: processes, applications, and nodes may be temporary; the entity persists as the sovereign unit of evolution.

## Principio / Principle

Toda mutación pasa por `RequestTransition()`. La entidad autentica al actor, verifica autoridad y capacidad, evalúa invariantes, ejecuta sobre un borrador aislado, produce evidencia causal, solicita persistencia atómica y solo entonces confirma el nuevo estado en memoria. No se exponen escrituras directas al estado confirmado.

Every mutation passes through `RequestTransition()`. The entity authenticates the actor, checks authority and capability, evaluates invariants, executes against an isolated draft, produces causal evidence, requests atomic persistence, and only then commits the new in-memory state. Confirmed state has no direct-write API.

## Arquitectura: claridad antes que ceremonia / Architecture: clarity before ceremony

PER utiliza una estructura por responsabilidades en el núcleo y feature-first en los dominios. Los archivos del paquete `runtime` se separan por concepto para que el flujo sea fácil de encontrar y revisar, sin fragmentar la implementación en capas innecesarias. Los dominios mantienen juntas sus entidades, reglas e invariantes; la infraestructura se conecta mediante puertos explícitos.

PER uses a responsibility-based core and feature-first domain structure. `runtime` files are separated by concept so the flow is easy to find and review, without fragmenting the implementation into unnecessary layers. Domains keep their entities, rules, and invariants together; infrastructure connects through explicit ports.

Consulta [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) para el mapa y las convenciones del repositorio.

## Modelo / Model

- `RootCID`: identidad conceptual persistente y estable.
- `NodeID`: custodio actual.
- `PeerID`: identidad de transporte.
- `Version`: posición causal de la evolución de una entidad.
- `ContentCID`: CIDv1 del bloque que contiene un registro o contenido concreto.
- `CommitCID`: CIDv1 del manifiesto de commit que enlaza el contenido, la outbox y el commit anterior.

RootCID, version and content CIDs are distinct: a new version creates new content blocks without changing the entity's conceptual identity.

Una entidad reúne identidad, memoria, historia, autoridad, capacidades e invariantes. Mind decide; Gene ejecuta; Pulse interactúa; Memory conserva continuidad; Capability delimita autoridad. Son capacidades internas, no servicios soberanos separados.

## Persistencia de contenido / Content persistence

`runtime.IPFSStore` guarda registros, mensajes outbox y manifiestos como bloques inmutables CIDv1/raw/SHA-256, siguiendo el formato de `PrismaTec-Core/storage/cid`. Usa el datastore Pebble de IPFS, con escritura sincronizada, en línea con el sustrato persistente empleado por AlsetOS. No utiliza SQLite ni tablas relacionales.

El nuevo `CommitCID` encadena los CID de contenido y outbox; un puntero de cabeza identifica el commit vigente. La transición, el mensaje outbox y el nuevo puntero se escriben en un único batch atómico de Pebble. La recuperación verifica los CID y reconstruye memoria e historia. Consulta [`docs/IPFS_CONTENT_STORAGE.md`](docs/IPFS_CONTENT_STORAGE.md).

`runtime.IPFSStore` también ofrece `ExportBackup` y `RestoreBackup`: exportación lógica consistente de todos los pares clave/valor, validación de CID, historial y outbox, y restauración verificada en un almacén vacío mediante un entorno aislado temporal. El archivo incluye datos de aplicación y puede contener ciphertext privado; debe protegerse y cifrarse fuera del runtime. Procedimiento y límites: [`docs/BACKUP-RESTORE.md`](docs/BACKUP-RESTORE.md).

`runtime.IPFSStore` also provides `ExportBackup` and `RestoreBackup`: a consistent logical export of all key/value pairs, CID/history/outbox validation, and verified restoration into an empty store through an isolated temporary environment. The archive contains application data and may include private ciphertext; protect and encrypt it outside the runtime. Procedure and limits: [`docs/BACKUP-RESTORE.md`](docs/BACKUP-RESTORE.md).

`IPFSStore` es el bloque local direccionado por contenido y persistente. `runtime.PeerBlockExchange` conecta este almacén con libp2p y transfiere bloques por un protocolo de stream propio. El descubrimiento puede usar `runtime.PeerDiscovery`: mDNS propio para nodos PER en la misma LAN o direcciones de pares configuradas explícitamente para Internet, VPN y redes administradas. El ejemplo `examples/lan-peer-validation` admite ambos modos (`--discovery mdns|static`); para el recorrido estático, el consumidor fija el PeerID autorizado y una multiaddress alcanzable mediante `--provider-addr`. Consulta `docs/PEER_DISCOVERY.md`, `docs/LAN_FIELD_VALIDATION.md`, `docs/ROUTED_NETWORK_FIELD_VALIDATION.md` y `docs/PUBLIC_NETWORK_ASSISTANCE.md` para la configuración explícita de AutoNAT v2, hole punching, mapeo NAT y Circuit Relay v2 opcional. Kademlia sigue siendo un adaptador opcional, no un requisito. El receptor verifica el CID antes de persistir. La aplicación conserva la propiedad del host y del servicio de descubrimiento. Consulta [`docs/LIBP2P_BLOCK_EXCHANGE.md`](docs/LIBP2P_BLOCK_EXCHANGE.md) y [`docs/PEER_DISCOVERY.md`](docs/PEER_DISCOVERY.md).

`runtime.EntityEventBus` añade señalización entre nodos mediante GossipSub sobre el host libp2p existente. `NewEntityEventBus(ctx, host, store, networkID)` separa topics por red lógica y negocia identificadores de protocolo propios de PER, no los del GossipSub público predeterminado. Publica avisos compactos de cabeza y revocaciones Ed25519 firmadas; `EntityEventReplicator` enlaza los avisos de cabeza con `OutboxDispatcher` después de replicar correctamente. Las revocaciones se guardan durablemente y se vuelven a anunciar cada 30 segundos para facilitar la reconciliación tras reconexiones. Los avisos de cabeza no son órdenes de sincronización: el consumidor debe usar `EntitySync` con autorización explícita. El bus espera al menos un peer suscrito antes de publicar, pero GossipSub no es una cola durable ni garantiza entrega cuando no queda ningún custodio disponible. Consulta `docs/REPLICATION_MODEL.md`.

`runtime.EntitySync` añade la sincronización de organismos completos. Publica un localizador determinista derivado de `RootCID`, sirve un manifiesto de cabeza y anuncia los bloques de commits, registros y outbox. Otro nodo descubre custodios, compara secuencias anunciadas, recupera el DAG completo y verifica CID, continuidad causal, versiones, evidencia y mensajes antes de instalar la nueva cabeza en un único batch Pebble. Consulta [`docs/ROOTCID_ENTITY_SYNC.md`](docs/ROOTCID_ENTITY_SYNC.md).

Límites explícitos: mDNS cubre descubrimiento local; en Internet los pares deben conocerse mediante multiaddresses alcanzables, VPN, port forwarding o relays configurados por los operadores. Esta fase no afirma resolver automáticamente NAT restrictivo. Los manifiestos se firman con la identidad libp2p del proveedor; las aplicaciones deben usar `NewEntitySyncWithCustodyAuthorizer` y una política de confianza explícita para autorizar custodios. El constructor heredado `NewEntitySync` conserva compatibilidad, pero no aplica autorización de custodia. El protocolo no proporciona consenso, elección de líder ni resolución de forks. El contenido privado dispone de bloques cifrados y capabilities vinculadas al PeerID, RootCID, namespace y CID exacto; el custodio aplica autorización antes de servirlos. La distribución de claves mediante envelopes sigue siendo responsabilidad de la aplicación. Consulta `docs/PRIVATE_CONTENT.md` y `docs/CAPABILITY_MODEL.md`. La prueba de integración usa hosts libp2p independientes y direcciones de pares explícitas sin DHT; la prueba mDNS se ejecuta cuando el entorno permite multicast. Consulta [`docs/CUSTODY_AUTHORIZATION.md`](docs/CUSTODY_AUTHORIZATION.md) y [`docs/PRIVATE_CONTENT.md`](docs/PRIVATE_CONTENT.md).

## Desarrollo / Development

Requiere Go 1.26 o posterior para mantener la misma línea de dependencias del datastore persistente de AlsetOS. Ejecuta `go test ./...`, `go test -race ./...` y `go vet ./...`.

Requires Go 1.26 or later to align with AlsetOS's persistent datastore dependency line. Run `go test ./...`, `go test -race ./...`, and `go vet ./...`.

## Documentación / Documentation

La integración declarativa de AlsetOS y LISPAI-AOS se formaliza en [docs/LISPAI_AOS_MANIFEST.md](docs/LISPAI_AOS_MANIFEST.md): `CompileLISPAIAOS` compila declaraciones tipadas ligadas a RootCID; `ResolveAOSContracts` exige bindings explícitos; `AssembleAOSManifest` produce una composición determinista; y `AOSGeneRegistry` enlaza operaciones instaladas con Mind/Zyrion sin convertir capacidades declaradas en permisos. La definición y el AssemblyCID quedan versionados en el DAG de la entidad. La representación/renderizado UI, ejecución REST, despliegue y compatibilidad completa con todas las formas de Studio siguen siendo adaptadores pendientes. La paridad de las formas originales y el único camino LISPAI → Mind/Zyrion → Gene → RequestTransition se documentan en [docs/LISPAI_RUNTIME_PARITY.md](docs/LISPAI_RUNTIME_PARITY.md); el puente ejecutable está en `runtime/lispai_gene.go`. El evaluador también incorpora `set-state`, `get-state`, `incf-state`, `toggle-state`, `when-state` y `states`, con overlay de lectura/escritura durante una evaluación y confirmación de toda la secuencia como una transición atómica.

La coordinación cognitiva Mind está descrita en [`docs/MIND_MODEL.md`](docs/MIND_MODEL.md). Mind combina creencias de PrismaTec-Core, coordina la lógica ternaria y fractal de Zyrion, y emite propuestas sin autoridad propia. Los registros cognitivos pueden adjuntarse al mismo commit IPFS/Pebble que la transición autorizada; `Entity.CognitiveHistory()` y `RecoverEntity` conservan esa historia tras reinicios. Gene debe declarar la propuesta exacta que ejecuta, y la autenticación, las capacidades y las invariantes siguen siendo obligatorias.

Consulta los documentos en [`docs/`](docs/): manifiesto, teoría, modelos de entidad, autoridad, memoria, capacidades, evolución, gobernanza, replicación, identidades y herencias de PrismaTEC-Core y AlsetOS, además del experimento Smart-WMS. Cada documento es bilingüe.
