# LISPAI symbolic runtime / Runtime simbólico LISPAI

## ES — Capacidades implementadas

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

Esto no es una implementación completa de Common Lisp ni una promesa de compatibilidad total con el lenguaje histórico de AlsetOS. Los macros actuales son de aridad fija y no higiénicos; la expansión quasiquote anidada no cubre toda la semántica Common Lisp. Los módulos no tienen todavía un gestor externo de dependencias. Los records no sustituyen definiciones declarativas de tipos/esquemas con validación y migraciones. Tampoco incluye compilador de bytecode, integración con Gene/WASM ni acceso directo a red, filesystem arbitrario, procesos anfitriones o Entity. Los módulos actuales son unidades de código versionadas por contenido, no paquetes con gestor externo de dependencias. Estas capacidades requieren contratos propios, pruebas de aislamiento y autorización; no deben añadirse como atajos que eludan RequestTransition().

This is not a complete Common Lisp implementation or a claim of full compatibility with the historical AlsetOS language. Current macros are fixed-arity and unhygienic; nested quasiquote does not implement the full Common Lisp semantics. Modules do not yet have an external dependency manager. Records do not replace declarative type/schema definitions with validation and migrations. The runtime also lacks a bytecode compiler, Gene/WASM integration, and direct access to networking, arbitrary filesystem paths, host processes, or Entity. Current modules are content-versioned code units, not packages with an external dependency manager. Those capabilities require explicit contracts, isolation tests, and authorization; they must not be added as shortcuts around RequestTransition().
