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

## Continuidad con PrismaTec-Core, PrismaTec y Alset

LispAI no sustituye las demás capacidades cognitivas y de interacción del ecosistema. En PER se integra con ellas mediante contratos explícitos:

1. **LispAI — representación y metaprogramación:** expresa conocimiento, reglas, programas como datos, declaraciones de organismos, transformaciones y solicitudes de efecto.
2. **PrismaTec reasoning — hechos e inferencia:** conserva hechos sujeto–relación–objeto, confianza ternaria, reglas de deducción, premisas, conclusiones y procedencia. Las inferencias deben poder explicarse, versionarse, invalidarse y recalcularse cuando cambie la evidencia.
3. **Mind — ciclo cognitivo:** recibe observaciones; actualiza creencias con evidencia; evalúa reglas versionadas; propone una acción o se abstiene; registra el resultado. Mind no autoriza ni ejecuta.
4. **Zyrion — evaluación ternaria:** evalúa evidencia, condiciones y reglas. La semántica de cada origen se identifica mediante un perfil versionado; no se mezclan valores numéricos de perfiles incompatibles.
5. **Core / Transition Engine — identidad y autoridad:** conserva RootCID, estado, memoria, capacidades, policy, custodia y procedencia. Solo una transición autorizada puede confirmar mutaciones.
6. **Gene — ejecución de capacidad:** ejecuta una solicitud únicamente cuando el runtime la autentica, autoriza y acepta.
7. **Pulse / AIP — interacción dirigida:** comunica cambios y estímulos a identidades concretas; no reemplaza la persistencia ni la autoridad de la entidad.
8. **Alset surface runtime — proyección reactiva:** conserva identidad de nodos de interfaz, estado reactivo y actualizaciones localizadas. Los PIN/keys de UI son identidades de superficie vinculables, pero distintas del RootCID de la entidad.

### Perfiles Zyrion no intercambiables

- Perfil AlsetOS adoptado por el Zyrion actual de PER: `0=False`, `1=True`, `2=Indeterminate`.
- Perfil epistemológico de PrismaTec-Core: `0=Negated`, `1=Unknown`, `2=Affirmed`, con `Safety` como dominio ortogonal.
- Adaptación explícita requerida: `Negated→False`, `Unknown→Indeterminate`, `Affirmed→True`. Nunca interpretar Core `1=Unknown` como PER `1=True`; nunca convertir Core `SafetyBlock` en una creencia epistemológica.

El objetivo es conservar la semántica de cada origen sin forzar una equivalencia falsa. Los hechos e inferencias de PrismaTec deben seguir siendo conocimiento explicable, no permisos. Un resultado verdadero o una conclusión `puede_ejecutar` nunca reemplaza la evaluación de policy.

## Límites de seguridad

- `EvaluateLisp` recibe una vista de memoria comprometida que el llamador debe mantener inmutable durante la evaluación. El intérprete la consulta de forma perezosa y no clona entradas que la expresión no lee; los bytes de valores decodificados se contabilizan contra el presupuesto de lectura.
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


## Current PER integration status

The first L5 bridge is implemented in `runtime/lispai_gene.go`. `PrepareLispGenePlan` evaluates a single LISPAI memory effect against an immutable entity snapshot, requires one unambiguous True Mind/Zyrion proposal matching the canonical effect, and builds a `LispGeneOperation`. The operation has no entity or persistence handle and is committed only through `RequestTransition`. Both `recordar` and `borrar` are covered; multi-effect programs are rejected rather than partially applied.

`runtime.PulseHub` restores local identity-directed delivery with bounded history, exact-target subscriptions, payload limits, defensive copies, and stable-ID deduplication. Authenticated committed entity-head events are adapted into Pulses after successful downstream outbox replication and when received from peers. This does not yet implement the full Alset-JS reactive UI surface, arbitrary Pulse transport, or a durable remote inbox/acknowledgement protocol.

Quote/macros, AOS organism declarations, full reactive state forms, and versioned language/module compatibility remain pending.

## L4 implementation increment — code as data

The PER reader now accepts both `(quote form)` and the reader shorthand `'form`. The shorthand is normalized by the canonical printer to the explicit `(quote form)` representation. Quoting never evaluates the enclosed form and cannot produce effects.

The bounded symbolic toolkit currently includes:

- Constructors and sequence operations: `list`, `cons`, `car`, `cdr`, `append`, `length`.
- Inspection and structural comparison: `symbol?`, `atom?`, `equal?`.
- Recursive structural replacement: `subst`.

These operations return immutable-by-interface LispAI values. They do not invoke generated forms, host functions, files, network, or processes. Structural comparison and `subst` traversal consume the evaluator's step/depth budget. The ordinary parser, input-size, and evaluator limits continue to apply.

This is a deliberately bounded L4 foundation, not a general macro expander: `eval`, reader macros, quasiquote/unquote, dynamic symbol creation, and arbitrary host interop are intentionally absent.