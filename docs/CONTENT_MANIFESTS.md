# Versioned content manifests / Manifiestos de contenido versionado

## 1. Identity and version contract / Contrato de identidad y versión

PER keeps three identifiers distinct:

- **RootCID** is the stable identity of the Persistent Entity. It does not change when state, programs, or content evolve.
- **Entity Version** advances by one for every committed transition.
- **Content Manifest CID** identifies the canonical manifest for one RootCID + Entity Version pair.

A manifest contains a schema version, RootCID, entity version, and a sorted set of logical entries. Each entry contains a logical path, media type, immutable block CID, and byte size. The Go API keeps ContentManifestCID and ContentCID as distinct types. The path is a name inside the manifest, not a filesystem path.

PER's current block identifiers use CIDv1, base32 multibase, the raw codec, and SHA2-256 multihash. This is a content-addressed CID representation compatible with raw CIDv1 blocks; it does not itself implement IPFS networking, DAG codecs, pinning, or provider discovery.

PER mantiene separados tres identificadores:

- **RootCID** es la identidad estable de la Persistent Entity. No cambia cuando evolucionan el estado, los programas o el contenido.
- **Entity Version** avanza en uno por cada transición confirmada.
- **Content Manifest CID** identifica el manifiesto canónico de un par RootCID + Entity Version.

Un manifiesto contiene una versión de esquema, RootCID, versión de entidad y un conjunto ordenado de entradas lógicas. Cada entrada contiene ruta lógica, tipo MIME, CID del bloque inmutable y tamaño en bytes. La API Go mantiene ContentManifestCID y ContentCID como tipos distintos. La ruta es un nombre dentro del manifiesto, no una ruta del sistema de archivos.

Los identificadores de bloque actuales de PER utilizan CIDv1, multibase base32, codec raw y multihash SHA2-256. Esta es una representación CID direccionada por contenido compatible con bloques raw CIDv1; no implementa por sí sola la red IPFS, codecs DAG, pinning ni descubrimiento de proveedores.

## 2. Commit protocol / Protocolo de confirmación

For an entity configured with ContentBlockStore:

1. Genesis creates and persists an empty version-0 manifest before persisting the genesis record.
2. A content producer stores immutable blocks first and receives their CIDs.
3. A proposed ContentManifestTransition supplies the complete next manifest, optionally alongside an ordinary state operation.
4. RequestTransition() verifies actor authentication, capability, expected version, and entity invariants.
5. The runtime verifies every referenced block, canonicalizes the manifest, writes it to the content store, and reads it back.
6. The manifest CID is included in both the next Snapshot and causal Evidence; the evidence hash therefore commits to the manifest reference.
7. The record is persisted and replicated using the existing transition pipeline. Local memory advances only after the replication boundary succeeds.
8. Recovery validates the journal chain and verifies the manifest and every referenced block for each version.

An ordinary state transition also creates a new manifest for the next entity version, carrying forward the previous entries. A content transition can combine content changes and ordinary state changes in the same governed commit.

Para una entidad configurada con ContentBlockStore:

1. Génesis crea y persiste un manifiesto vacío de versión 0 antes de persistir el registro génesis.
2. Un productor de contenido almacena primero los bloques inmutables y recibe sus CID.
3. Una ContentManifestTransition propuesta suministra el manifiesto completo siguiente, opcionalmente junto con una operación ordinaria de estado.
4. RequestTransition() verifica autenticación del actor, capacidad, versión esperada e invariantes de la entidad.
5. El runtime verifica cada bloque referenciado, canonicaliza el manifiesto, lo escribe en el almacén y lo lee de nuevo.
6. El CID del manifiesto se incluye tanto en el Snapshot siguiente como en la Evidence causal; por tanto, el hash de evidencia compromete la referencia al manifiesto.
7. El registro se persiste y replica mediante el pipeline de transición existente. La memoria local solo avanza después de que la frontera de replicación tenga éxito.
8. La recuperación valida la cadena del journal y verifica el manifiesto y cada bloque referenciado de cada versión.

Una transición ordinaria de estado también crea un manifiesto nuevo para la siguiente versión de entidad, conservando las entradas anteriores. Una transición de contenido puede combinar cambios de contenido y cambios ordinarios de estado en una misma confirmación gobernada.

## 3. LISPAI integration / Integración LISPAI

EvaluateWithContent(ctx, snapshot, rootCID, store, limits) gives LISPAI a read-only view of the manifest and content blocks associated with the supplied snapshot. It does not pass an Entity pointer to the interpreter.

Content forms:

- content-get: reads UTF-8 text by logical path.
- content-has?: checks whether a path is present.
- content-list: returns logical paths in the current manifest.
- load-content: compiles and evaluates a stored LISPAI program within the current bounded evaluation.
- eval-string: compiles and evaluates a string as symbolic source.
- propose-content-set: stores a new immutable text block and proposes replacing/adding its manifest entry.
- propose-content-delete: proposes removing an entry from the next manifest; it does not delete the immutable block.

When content proposals are present, LispProgramResult.Operation() returns a ContentManifestTransition that preserves the snapshot-version binding. The plan has no effect until submitted through RequestTransition() with valid actor authority and capability.

New immutable blocks may remain unreferenced if evaluation or the later entity transition is rejected. They cannot mutate an existing block; garbage collection is not implemented. LISPAI's content forms currently operate on UTF-8 text; binary content can be managed through the lower-level block-store API.

EvaluateWithContent(ctx, snapshot, rootCID, store, limits) entrega a LISPAI una vista de solo lectura del manifiesto y los bloques asociados al snapshot suministrado. El intérprete no recibe un puntero a Entity.

Formas de contenido:

- content-get: lee texto UTF-8 por ruta lógica.
- content-has?: comprueba si una ruta está presente.
- content-list: devuelve las rutas lógicas del manifiesto actual.
- load-content: compila y evalúa un programa LISPAI almacenado dentro de la evaluación acotada actual.
- eval-string: compila y evalúa una cadena como código fuente simbólico.
- propose-content-set: almacena un nuevo bloque de texto inmutable y propone reemplazar/agregar su entrada en el manifiesto.
- propose-content-delete: propone retirar una entrada del manifiesto siguiente; no elimina el bloque inmutable.

Cuando existen propuestas de contenido, LispProgramResult.Operation() devuelve una ContentManifestTransition que conserva el vínculo con la versión del snapshot. El plan no produce efecto hasta presentarse mediante RequestTransition() con autoridad y capacidad válidas del actor.

Pueden quedar bloques inmutables sin referencia si la evaluación o la transición posterior de la entidad es rechazada. No pueden modificar un bloque existente; todavía no existe garbage collection. Las formas de contenido de LISPAI operan actualmente sobre texto UTF-8; el contenido binario puede gestionarse mediante la API de nivel inferior del almacén de bloques.

## 4. Storage and distribution boundary / Frontera de almacenamiento y distribución

ContentBlockStore is the storage contract. FileContentStore is the current local implementation. It writes blocks atomically, applies restrictive file permissions, syncs file and directory metadata, and verifies the CID on reads.

HTTP replication now transfers the manifest block and every referenced content block before sending the corresponding entity record. Each block envelope is Ed25519-signed over signer NodeID, RootCID, entity version, manifest CID, block CID, and bytes. The receiver checks the pinned signer key, CID hash, manifest identity/version, and that each non-manifest block is listed with the expected size in that manifest. It persists the entity record only after the complete manifest and all referenced blocks are locally available.

HTTP history synchronization also fetches missing manifest and content blocks from the signed history source, verifies each signed block response, checks the local history prefix, and only then appends the missing records. The transfer is idempotent and can resume after partial delivery.

The current FileContentStore remains local storage, not IPFS. HTTP(S) block transfer provides a PER-to-PER distribution path, but it is not IPFS networking, Kademlia discovery, GossipSub, or a content-addressed provider network. Current block transfer is limited to 16 MiB per block; there is no chunked DAG/file protocol, pinning service, provider discovery, or garbage collection. Integration tests use independent journals/content stores behind local HTTP/TLS test servers; they do not yet constitute a cross-host network-partition or production-key-management test.

ContentBlockStore es el contrato de almacenamiento. FileContentStore es la implementación local actual. Escribe bloques atómicamente, aplica permisos restrictivos, sincroniza los metadatos de archivo y directorio y verifica el CID durante las lecturas.

La replicación HTTP ahora transfiere el bloque del manifiesto y todos los bloques referenciados antes de enviar el registro de entidad correspondiente. Cada sobre de bloque se firma con Ed25519 sobre el NodeID firmante, RootCID, versión de entidad, CID del manifiesto, CID del bloque y bytes. El receptor comprueba la clave fijada del firmante, el hash del CID, la identidad/versión del manifiesto y que cada bloque distinto del manifiesto aparezca en él con el tamaño esperado. El registro de entidad solo se persiste cuando el manifiesto completo y todos sus bloques están disponibles localmente.

La sincronización HTTP de historial también descarga los manifiestos y bloques faltantes desde la fuente de historial firmada, verifica cada respuesta de bloque, comprueba primero el prefijo del historial local y solo entonces añade los registros faltantes. La transferencia es idempotente y puede reanudarse tras una entrega parcial.

FileContentStore sigue siendo almacenamiento local, no IPFS. La transferencia HTTP(S) de bloques proporciona una vía de distribución PER-a-PER, pero no es la red IPFS, descubrimiento Kademlia, GossipSub ni una red de proveedores direccionados por contenido. La transferencia actual limita cada bloque a 16 MiB; no existe protocolo de archivos/DAG fragmentados, servicio de pinning, descubrimiento de proveedores ni garbage collection. Las pruebas de integración utilizan journals y almacenes de contenido independientes detrás de servidores HTTP/TLS locales; todavía no constituyen una prueba de particiones de red entre hosts ni de gestión de claves de producción.

## 5. Compatibility and legacy journals / Compatibilidad y journals históricos

The new snapshot field and evidence field are optional in JSON. Historical records without content_manifest_cid decode as an empty reference and retain their original evidence hash calculation. New records verify that the snapshot and evidence contain the same manifest CID. Once a journal starts using manifests, recovery rejects a later record that silently drops the reference.

A journal with manifest references requires a configured ContentBlockStore during recovery and requires every referenced manifest and block to be present and valid. This is fail-closed behavior; it does not silently reconstruct missing content.

El nuevo campo del snapshot y el campo de evidencia son opcionales en JSON. Los registros históricos sin content_manifest_cid se decodifican como referencia vacía y conservan el cálculo original de su hash de evidencia. Los registros nuevos verifican que el snapshot y la evidencia contengan el mismo CID de manifiesto. Una vez que un journal comienza a utilizar manifiestos, la recuperación rechaza un registro posterior que elimine silenciosamente la referencia.

Un journal con referencias a manifiestos requiere un ContentBlockStore configurado durante la recuperación y exige que cada manifiesto y bloque referenciado esté presente y sea válido. Este comportamiento falla de forma segura; no reconstruye silenciosamente contenido ausente.
