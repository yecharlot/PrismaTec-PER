# LISPAI symbolic runtime / Runtime simbólico LISPAI

## ES — Capacidades implementadas

LISPAI es una capacidad interna de la Persistent Entity, no un servicio externo ni una autoridad paralela. Su runtime simbólico acotado incluye:

- parser de S-expressions con límites de bytes de fuente, tokens y profundidad sintáctica;
- literales de texto, enteros y booleanos;
- quote/eval para tratar expresiones como datos;
- entornos léxicos y closures;
- define, lambda, defun, apply y set!;
- let, begin/progn, if, cond, and/or, when/unless;
- igualdad estructural, operaciones de listas, longitud y manipulación básica de cadenas;
- aritmética entera con detección de desbordamiento y división no exacta;
- lectura de snapshots mediante get y has-key?;
- propuestas de cambio de memoria mediante propose-set y propose-delete;
- integración con Zyrion: el valor 2 indeterminado nunca se convierte silenciosamente en verdadero o falso;
- límites de pasos, profundidad de evaluación, profundidad de llamadas y tamaño de colecciones, además de cancelación por contexto;
- binding obligatorio del plan a la versión exacta del snapshot usado para evaluarlo.

Con EvaluateWithContent, LISPAI también puede:

- consultar contenido textual del manifiesto de la versión mediante content-get, content-has? y content-list;
- cargar y evaluar un programa simbólico versionado mediante load-content;
- compilar y evaluar una cadena de código mediante eval-string;
- proponer reemplazo o incorporación de bloques de texto mediante propose-content-set;
- proponer retirar referencias del manifiesto siguiente mediante propose-content-delete.

El intérprete no recibe un puntero a Entity. La lectura del estado y del contenido es de solo lectura. Las mutaciones de memoria y contenido se convierten en un plan. Operation() produce una TransitionOperation normal o una ContentManifestTransition vinculada a la versión de origen. El plan solo tiene efecto cuando se presenta a RequestTransition() y supera autenticación, autoridad, capacidad, invariantes, persistencia y replicación.

Los bloques nuevos se almacenan de forma inmutable durante la evaluación. Si la transición se rechaza, pueden quedar bloques sin referencia; no existe todavía garbage collection. Las formas de contenido de LISPAI operan sobre texto UTF-8. El acceso binario se realiza mediante la API de ContentBlockStore, no mediante las formas textuales.

## EN — Implemented capabilities

LISPAI is an internal Persistent Entity capability, not an external service or parallel authority. Its bounded symbolic runtime includes:

- S-expression parsing with source-byte, token-count, and syntax-depth limits;
- text, integer, and boolean literals;
- quote/eval for treating expressions as data;
- lexical environments and closures;
- define, lambda, defun, apply, set!, defmacro, quasiquote, unquote, unquote-splicing, and macroexpand-1;
- let, begin/progn, if, cond, and/or, when/unless;
- structural equality, list operations, length, basic string manipulation, immutable maps, and typed LispRecord values;\n- deterministic to-json/from-json conversion for records, maps, lists, and scalar values, with collection and nesting limits;
- integer arithmetic with overflow and inexact-division detection;
- snapshot reads through get and has-key?;
- memory-change proposals through propose-set and propose-delete;
- Zyrion integration: unresolved value 2 is never silently coerced to true or false;
- step, evaluation-depth, call-depth, and collection-size limits, plus context cancellation;
- mandatory binding of a plan to the exact snapshot version used for evaluation.

With EvaluateWithContent, LISPAI can also:

- inspect versioned manifest text through content-get, content-has?, and content-list;
- load and evaluate a versioned symbolic program through load-content;
- compile and evaluate a code string through eval-string;
- propose replacing or adding text blocks through propose-content-set;
- propose removing references from the next manifest through propose-content-delete.

The interpreter receives no Entity pointer. State and content reads are read-only. Memory and content mutations become a plan. Operation() returns a normal TransitionOperation or a ContentManifestTransition bound to the source version. The plan only takes effect when submitted through RequestTransition() and accepted by authentication, authority, capability, invariants, persistence, and replication.

Macro expansion operates on symbolic syntax, is bounded by the evaluator limits, and cannot propose persistent state/content effects. Modules execute in child lexical environments and expose only explicitly declared exports. New content blocks are stored immutably during evaluation. If the transition is rejected, unreferenced blocks may remain; garbage collection is not implemented yet. LISPAI content forms operate on UTF-8 text. Binary access is provided through the ContentBlockStore API, not through the text forms.

## Límites actuales / Current boundaries

Esto no es una implementación completa de Common Lisp ni una promesa de compatibilidad total con el lenguaje histórico de AlsetOS. Todavía no incluye macros/defmacro, un sistema de módulos, un compilador de bytecode, tipos compuestos persistentes generales, integración con Gene/WASM ni acceso directo a red, filesystem arbitrario, procesos anfitriones o Entity. Estas capacidades requieren contratos propios, pruebas de aislamiento y autorización; no deben añadirse como atajos que eludan RequestTransition().

This is not a complete Common Lisp implementation or a claim of full compatibility with the historical AlsetOS language. It does not yet include full Common Lisp or complete historical AlsetOS compatibility, a bytecode compiler, declarative type/schema definitions and migrations, Gene/WASM integration, or direct access to networking, arbitrary filesystem paths, host processes, or Entity. Those capabilities require explicit contracts, isolation tests, and authorization; they must not be added as shortcuts around RequestTransition().
