# Zyrion — Modelo de lógica ternaria y resolución fractal

## ES — Propósito

Zyrion es la capacidad lógica nativa del organismo PER. No es un motor de reglas externo ni una etiqueta para un booleano. Su dominio de decisión tiene exactamente tres resultados:

- `0` — Falso.
- `1` — Verdadero.
- `2` — Indeterminado.

El valor `2` es un resultado válido y explícito. No equivale a falso, error, ausencia de dato ni permiso para elegir arbitrariamente. Ninguna API puede convertirlo silenciosamente a `bool`.

## Resolución fractal

Cuando un nivel no puede resolver una proposición y produce `2`, la evaluación puede transferirse al siguiente nivel de resolución, que aplica las mismas reglas lógicas sobre un contexto ampliado. El nivel superior no cambia el significado de los tres valores ni puede falsificar la evidencia del nivel anterior.

Cada escalamiento debe ser explícito, trazable y acotado por una política de evaluación: profundidad máxima, presupuesto de pasos y cancelación. Si se agota el presupuesto, el resultado permanece `2`; no se fuerza una respuesta binaria.

El mecanismo de escalamiento no concede autoridad. Una resolución puede producir una propuesta, pero cualquier cambio en memoria o estado de la entidad sigue pasando por `RequestTransition()`.

## Fronteras de diseño

1. El núcleo lógico debe ser determinista y no tener efectos laterales.
2. Los tres valores deben serializarse de forma estable como 0, 1 y 2.
3. Las operaciones no deben ocultar el estado indeterminado.
4. La expansión fractal conserva las mismas reglas en cada nivel.
5. La evaluación debe ser reproducible y producir evidencia suficiente para auditar qué niveles participaron.
6. No se introduce consenso distribuido ni autoridad nueva por el hecho de consultar otros niveles.

## Contrato de implementación por etapas

- **Etapa Z1:** tipo ternario, validación, serialización y pruebas de valores inválidos.
- **Etapa Z2:** operadores lógicos y tablas de verdad aprobadas como contrato explícito.
- **Etapa Z3:** resolución por niveles, propagación de indeterminación, presupuesto y trazabilidad.
- **Etapa Z4:** integración de resultados con Mind y propuestas de transición, sin acceso directo a memoria.

Las tablas de operadores no se presuponen en esta especificación inicial: deben fijarse y probarse antes de codificar semánticas que puedan alterar el modelo original.

## EN — Purpose

Zyrion is the native logical capability of a PER organism. It is not an external rules engine or a boolean label. Its decision domain has exactly three outcomes: `0` False, `1` True, and `2` Indeterminate.

Value `2` is an explicit, valid result. It is not false, an error, missing data, or permission to choose arbitrarily. No API may silently coerce it to `bool`.

## Fractal resolution

When a level cannot resolve a proposition and produces `2`, evaluation may be handed to the next resolution level, which applies the same logical rules to an expanded context. A higher level does not change the meaning of the three values or falsify evidence from the preceding level.

Escalation must be explicit, traceable, and bounded by an evaluation policy: maximum depth, step budget, and cancellation. If the budget is exhausted, the result remains `2`; no binary answer is forced.

Escalation grants no authority. A resolution may produce a proposal, but every change to entity memory or state still passes through `RequestTransition()`.

## Design boundaries

The logical kernel is deterministic and side-effect free; values serialize stably as 0, 1, and 2; indeterminacy is never hidden; every level preserves the same rules; evaluation is reproducible and auditable; and consulting other levels grants neither consensus nor authority.

## Implementation stages

- **Z1:** ternary type, validation, serialization, and invalid-value tests.
- **Z2:** logical operators and truth tables approved as an explicit contract.
- **Z3:** level-based resolution, indeterminate propagation, budgets, and traceability.
- **Z4:** integration with Mind and transition proposals, without direct memory access.

Operator truth tables are deliberately not assumed in this initial specification. They must be fixed and tested before implementing semantics that could alter the original model.
