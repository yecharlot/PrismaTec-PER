# LISPAI symbolic runtime / Runtime simbólico LISPAI

## ES — Capacidades implementadas

## ES — Tipos declarativos y evolución de esquemas

La capa de tipos declarativos añade contratos locales a LISPAI sin convertir los records en objetos mutables del runtime. Cuando se evalúa con `EvaluateWithContent`, el catálogo se conserva en el Content Manifest bajo el espacio reservado `__per/schemas/`; cada esquema se guarda como bloque JSON canónico direccionado por CID. El catálogo se carga y verifica automáticamente desde el manifiesto exacto del snapshot. Una entrada reservada malformada, con huella incorrecta o con ruta/ID inconsistente hace fallar la evaluación (fail-closed). Los builtins ordinarios de contenido no pueden sobrescribir ni borrar ese espacio reservado. Además, el Transition Engine vuelve a comprobar los records JSON tipados del manifiesto antes de persistirlo, y la carga/recuperación repite la verificación; por tanto, un `ContentManifestTransition` construido fuera de LISPAI tampoco puede introducir records tipados inválidos. Los records anidados se validan recursivamente contra sus propios esquemas.

- `deftype` registra un identificador versionado con sufijo obligatorio `@N`, campos ordenados y huella SHA-256 determinista;
- cada campo declara tipo (`string`, `integer`, `number`, `boolean`, `map`, `list`, `record` o `any`), obligatoriedad y restricciones opcionales;
- restricciones implementadas: `min`, `max`, `min-length`, `max-length` y `one-of`;
- `record` valida automáticamente cuando existe un esquema registrado; `record-set` vuelve a validar el resultado; `validate-record` permite una comprobación explícita;
- una evaluación que declara esquemas devuelve sus definiciones y huellas en `LispProgramResult.Schemas`;
- `defmigration` registra una transformación pura y directa entre dos IDs de esquema conocidos, solo hacia una versión superior; `preview-migration` ejecuta la transformación sobre un valor aislado y valida el resultado contra el esquema destino; `migrate-content` lee un record JSON versionado del manifiesto, aplica esa transformación y propone un nuevo bloque en la misma ruta lógica;
- las migraciones no pueden emitir propuestas persistentes; el resultado solo puede convertirse en una propuesta normal y confirmarse mediante `RequestTransition()`.

Las definiciones y migraciones deben almacenarse como programas de contenido versionado para que su origen sea reproducible. `migrate-content` no altera la entidad: el bloque nuevo y el catálogo se incluyen en el `ContentManifestTransition` del plan y solo se vuelven actuales cuando `RequestTransition()` acepta, persiste y replica el registro. El ID versionado y la huella identifican el contrato; el runtime no sobrescribe un esquema ya definido durante una evaluación. Las migraciones implementadas son directas entre dos versiones explícitas: todavía no hay selección automática de rutas, migraciones en cadena, rollback automático ni un registro global de esquemas. `preview-migration` no modifica entidades ni contenido.


LISPAI es una capacidad endógena de la Persistent Entity. Su cometido en PER es representar, transformar, componer y evaluar estructuras y programas simbólicos; no es un servicio externo ni una autoridad paralela.

El runtime acotado incluye:

- parser S-expression con límites de bytes de fuente, tokens y profundidad sintáctica;
- literales de texto, enteros y booleanos;
- quote/eval para tratar expresiones como datos;
- entornos léxicos y closures;
- define, lambda, defun, apply, set!, let, begin/progn, if, cond, and/or, when/unless;
- macros mediante defmacro, quasiquote, unquote, unquote-splicing y macroexpand-1;
- expansión macro acotada por profundidad y pasos; durante la expansión se bloquean las propuestas de efectos persistentes;
- módulos aislados mediante module, con exportaciones explícitas; load-module, module-ref, import-module e import-all;
- caché de módulos por CID inmutable y rechazo fail-closed de dependencias cíclicas;
- igualdad estructural, operaciones de listas y cadenas, aritmética entera con detección de desbordamiento;
- mapas inmutables por copia: map, map-get, map-set, map-keys y map-merge;
- records tipados mediante record, record-type, record-get, record-set y record-fields;
- conversión determinista to-json/from-json para listas, mapas, records y valores escalares, con límites de profundidad y tamaño;
- lectura de snapshots mediante get/has-key? y propuestas de cambios de memoria mediante propose-set/propose-delete;
- integración con Zyrion: el valor 2 indeterminado nunca se convierte silenciosamente en verdadero o falso;
- límites de pasos, profundidad de evaluación, profundidad de llamadas y tamaño de colecciones, además de cancelación por contexto;
- binding obligatorio del plan a la versión exacta del snapshot usado para evaluarlo.

Con EvaluateWithContent, LISPAI también puede inspeccionar el manifiesto versionado y sus bloques de texto mediante content-get, content-has? y content-list; evaluar código almacenado con load-content/eval-string; cargar módulos desde contenido con load-module; y proponer cambios de contenido mediante propose-content-set/propose-content-delete.

El intérprete no recibe un puntero a Entity. La lectura del estado y del contenido es de solo lectura. Las mutaciones de memoria y contenido se convierten en un plan. Operation() produce una TransitionOperation normal o una ContentManifestTransition vinculada a la versión de origen. El plan solo tiene efecto cuando se presenta a RequestTransition() y supera autenticación, autoridad, capacidad, invariantes, persistencia y replicación.

Los records y mapas son valores simbólicos estructurados. Para persistirlos entre versiones se convierten a JSON textual dentro de bloques inmutables direccionados por CID y se referencian desde el Content Manifest. No se presentan como una ampliación del mapa string-string de Snapshot.

Los bloques nuevos se almacenan de forma inmutable durante la evaluación. Si la transición se rechaza, pueden quedar bloques sin referencia; todavía no existe garbage collection. Las formas de contenido de LISPAI operan sobre texto UTF-8. El acceso binario se realiza mediante la API ContentBlockStore, no mediante las formas textuales.

## EN — Implemented capabilities

## EN — Declarative types and schema evolution

The declarative type layer adds local contracts to LISPAI without turning records into mutable runtime objects:

- `deftype` registers a versioned identifier with a mandatory `@N` suffix, ordered fields, and a deterministic SHA-256 fingerprint. With `EvaluateWithContent`, the catalog is persisted under the reserved `__per/schemas/` namespace in the version-bound Content Manifest. Schema blocks are canonical JSON, CID-addressed, and automatically loaded and verified from the exact snapshot manifest. Corrupt, tampered, or path/ID-mismatched catalog entries fail closed; ordinary content builtins cannot overwrite or delete the reserved namespace. The Transition Engine revalidates typed JSON records before manifest persistence, and manifest loading/recovery repeats the check, so a hand-built `ContentManifestTransition` cannot bypass schema validation. Nested records are recursively checked against their own schemas;
- each field declares a type (`string`, `integer`, `number`, `boolean`, `map`, `list`, `record`, or `any`), required/optional status, and optional constraints;
- implemented constraints: `min`, `max`, `min-length`, `max-length`, and `one-of`;
- `record` validates automatically when a schema is registered; `record-set` revalidates the result; `validate-record` performs an explicit check;
- evaluations that declare schemas return their definitions and fingerprints through `LispProgramResult.Schemas`;
- `defmigration` registers a pure direct transformation between two known schema IDs, only toward a higher version; `preview-migration` runs it on an isolated value and validates the result against the target schema; `migrate-content` reads a versioned JSON record from the manifest, applies that transformation, and proposes a new block at the same logical path;
- migrations cannot emit persistent proposals; their result can only become a normal proposal and be committed through `RequestTransition()`.

Definitions and migrations should be stored as versioned content programs so their origin is reproducible. `migrate-content` does not mutate the entity: the new block and catalog are included in the plan's `ContentManifestTransition` and become current only when `RequestTransition()` accepts, persists, and replicates the record. The versioned ID and fingerprint identify the contract; the runtime does not overwrite a schema already defined in an evaluation. Implemented migrations are direct between two explicit versions: automatic path selection, chained migrations, automatic rollback, and a global schema registry do not exist yet. `preview-migration` does not mutate entities or content.


LISPAI is an endogenous Persistent Entity capability. Its purpose in PER is to represent, transform, compose, and evaluate symbolic structures and programs; it is not an external service or a parallel authority.

The bounded runtime includes:

- S-expression parsing with source-byte, token-count, and syntax-depth limits;
- text, integer, and boolean literals;
- quote/eval for treating expressions as data;
- lexical environments and closures;
- define, lambda, defun, apply, set!, let, begin/progn, if, cond, and/or, when/unless;
- macros through defmacro, quasiquote, unquote, unquote-splicing, and macroexpand-1;
- macro expansion bounded by depth and steps; persistent-effect proposals are blocked during expansion;
- isolated modules through module with explicit exports; load-module, module-ref, import-module, and import-all;
- module caching by immutable CID and fail-closed rejection of cyclic dependencies;
- structural equality, list and string operations, and integer arithmetic with overflow detection;
- copy-on-write maps: map, map-get, map-set, map-keys, and map-merge;
- typed records through record, record-type, record-get, record-set, and record-fields;
- deterministic to-json/from-json conversion for lists, maps, records, and scalar values, with nesting and size limits;
- snapshot reads through get/has-key? and memory-change proposals through propose-set/propose-delete;
- Zyrion integration: unresolved value 2 is never silently coerced to true or false;
- step, evaluation-depth, call-depth, and collection-size limits, plus context cancellation;
- mandatory binding of a plan to the exact snapshot version used for evaluation.

With EvaluateWithContent, LISPAI can inspect the versioned manifest and text blocks through content-get, content-has?, and content-list; evaluate stored code through load-content/eval-string; load modules from content through load-module; and propose content changes through propose-content-set/propose-content-delete.

The interpreter receives no Entity pointer. State and content reads are read-only. Memory and content mutations become a plan. Operation() returns a normal TransitionOperation or a ContentManifestTransition bound to the source version. The plan only takes effect when submitted through RequestTransition() and accepted by authentication, authority, capability, invariants, persistence, and replication.

Records and maps are structured symbolic values. To persist them across versions, they are converted to textual JSON inside immutable CID-addressed blocks and referenced by the Content Manifest. This does not claim that Snapshot's string-to-string state map has been replaced.

New blocks are stored immutably during evaluation. If the transition is rejected, unreferenced blocks may remain; garbage collection is not implemented yet. LISPAI content forms operate on UTF-8 text. Binary access is provided through the ContentBlockStore API, not through the text forms.

## Límites actuales / Current boundaries

Esto no es una implementación completa de Common Lisp ni una promesa de compatibilidad total con el lenguaje histórico de AlsetOS. Los macros actuales son de aridad fija y no higiénicos; la expansión quasiquote anidada no cubre toda la semántica Common Lisp. Los módulos no tienen todavía un gestor externo de dependencias. Los esquemas declarativos, validación de records y preview de migraciones directas ya están implementados; aún no existe un registro global ni migraciones encadenadas, selección automática de rutas o rollback automático. Tampoco incluye compilador de bytecode, integración con Gene/WASM ni acceso directo a red, filesystem arbitrario, procesos anfitriones o Entity. Los módulos actuales son unidades de código versionadas por contenido, no paquetes con gestor externo de dependencias. Estas capacidades requieren contratos propios, pruebas de aislamiento y autorización; no deben añadirse como atajos que eludan RequestTransition().

This is not a complete Common Lisp implementation or a claim of full compatibility with the historical AlsetOS language. Current macros are fixed-arity and unhygienic; nested quasiquote does not implement the full Common Lisp semantics. Modules do not yet have an external dependency manager. Declarative schemas, record validation, and direct migration previews are now implemented; a global registry, chained migrations, automatic route selection, and automatic rollback are not yet available. The runtime also lacks a bytecode compiler, Gene/WASM integration, and direct access to networking, arbitrary filesystem paths, host processes, or Entity. Current modules are content-versioned code units, not packages with an external dependency manager. Those capabilities require explicit contracts, isolation tests, and authorization; they must not be added as shortcuts around RequestTransition().
