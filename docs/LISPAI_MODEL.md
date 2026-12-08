# LispAI — Lenguaje simbólico y metaprogramación endógena

## ES — Propósito

LispAI es el lenguaje simbólico propio del organismo y una capacidad endógena de su runtime. Su función es representar, inspeccionar y transformar estructuras simbólicas, expresar programas como datos y permitir metaprogramación bajo las reglas de autoridad del organismo.

LispAI no es un envoltorio de un LLM ni depende de un servicio externo para interpretar sus expresiones. Tampoco debe confundirse con una interfaz textual que ejecuta código arbitrario del sistema anfitrión.

## Núcleo semántico propuesto

La primera implementación debe ser pequeña, determinista y auditable:

1. **Símbolos:** identificadores internados o representados de forma estable.
2. **Formas:** listas y átomos que representan expresiones.
3. **Datos y código:** una expresión puede inspeccionarse y transformarse sin ejecutarse.
4. **Entorno:** asociación explícita entre símbolos y valores.
5. **Evaluación:** intérprete acotado, sin acceso implícito al sistema operativo, red, archivos ni reflexión irrestricta.
6. **Metaprogramación:** construcción y transformación de formas simbólicas; la evaluación de una forma transformada es una operación separada y sujeta a presupuesto.
7. **Efectos:** cualquier operación que afecte memoria, identidad, autoridad, persistencia o comunicación se expresa como una propuesta tipada hacia las capacidades del runtime y nunca como escritura directa.

## Integración con PER y Zyrion

LispAI expresa y transforma propuestas simbólicas. Zyrion evalúa condiciones y devuelve `0`, `1` o `2`. Un resultado indeterminado no se convierte automáticamente en verdadero ni habilita una operación.

Mind coordina la decisión nativa; Gene ejecuta una operación autorizada; Pulse representa interacción y continuidad. Estas capacidades permanecen subordinadas a la identidad, autoridad, invariantes y Transition Engine de la entidad.

El intérprete no concede capacidades por nombrarlas. Una forma como `(write ...)` no puede realizar una escritura por existir en el lenguaje: necesita una capacidad explícita, un actor autenticado y una transición aceptada por `RequestTransition()`.

## Límites de seguridad

- Sin `eval` irrestricto ni ejecución de comandos del host.
- Sin acceso implícito a archivos, red, procesos o variables de entorno.
- Límites configurables de profundidad, pasos, tamaño de forma y memoria.
- Evaluación cancelable y determinista para el subconjunto puro.
- Separación entre analizar, transformar, evaluar y solicitar efectos.
- Errores de sintaxis, límites y capacidades diferenciados; nunca se reinterpretan como `true`.
- Las expresiones persistidas deben tener una representación canónica y versionada antes de considerarse compatibles entre nodos.

## Contrato de implementación por etapas

- **L1:** tipos de valores, símbolos, listas y representación canónica.
- **L2:** parser y printer con round-trip y límites de recursos.
- **L3:** entorno léxico e intérprete puro mínimo.
- **L4:** quote y transformaciones simbólicas controladas.
- **L5:** puente tipado hacia Zyrion y propuestas de transición PER.
- **L6:** versionado, evidencia y compatibilidad de expresiones persistidas.

La gramática exacta, el conjunto de formas especiales y la política de compatibilidad se fijarán mediante pruebas antes de ampliar el lenguaje.

## EN — Purpose

LispAI is the organism's own symbolic language and an endogenous runtime capability. It represents, inspects, and transforms symbolic structures, treats programs as data, and enables metaprogramming under the organism's authority rules.

LispAI is neither an LLM wrapper nor a textual interface for arbitrary host execution. Its first implementation must be small, deterministic, and auditable.

## Initial semantic core

The initial implementation consists of stable symbols, list and atom forms, inspectable code-as-data, explicit environments, a bounded interpreter with no implicit host access, controlled symbolic transformations, and typed effect proposals. Effects on memory, identity, authority, persistence, or communication never bypass the runtime.

## Integration with PER and Zyrion

LispAI expresses and transforms symbolic proposals. Zyrion evaluates conditions and returns `0`, `1`, or `2`. Indeterminate is never silently coerced to true or treated as authorization.

Mind coordinates native decisions; Gene executes an authorized operation; Pulse represents interaction and continuity. These capabilities remain subordinate to entity identity, authority, invariants, and the Transition Engine.

Naming a capability in an expression does not grant it. A form such as `(write ...)` cannot write merely because it exists in the language: it requires an explicit capability, an authenticated actor, and a transition accepted by `RequestTransition()`.

## Security boundaries

No unrestricted eval or host command execution; no implicit file, network, process, or environment access; configurable depth, step, form-size, and memory limits; cancellable deterministic evaluation for the pure subset; separation of parsing, transformation, evaluation, and effect requests; distinct syntax, limit, and capability errors; and canonical versioned representations before persisted expressions are considered interoperable.

## Implementation stages

- **L1:** value, symbol, list, and canonical representation types.
- **L2:** parser and printer with round-trip and resource-bound tests.
- **L3:** lexical environment and minimal pure interpreter.
- **L4:** quote and controlled symbolic transformations.
- **L5:** typed bridge to Zyrion and PER transition proposals.
- **L6:** versioning, evidence, and compatibility for persisted expressions.

The exact grammar, special forms, and compatibility policy will be fixed through tests before the language is expanded.
