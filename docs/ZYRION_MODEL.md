# Zyrion — Modelo de lógica ternaria y resolución fractal

## ES — Propósito

Zyrion es la capacidad lógica nativa del organismo PER. Su dominio tiene exactamente tres resultados:

- `0` — Falso.
- `1` — Verdadero.
- `2` — Indeterminado.

El valor `2` es un resultado válido, no un error ni un booleano. Nunca se convierte silenciosamente a `bool`.

## Z2 — Álgebra ternaria inicial

La primera álgebra lógica implementa la lógica fuerte de Kleene (K3). Se adopta como semántica explícita y determinista para esta etapa, no como afirmación de que toda lógica futura del organismo deba limitarse a K3.

### Negación

| A | NOT A |
|---:|---:|
| 0 | 1 |
| 1 | 0 |
| 2 | 2 |

### Conjunción

| AND | 0 | 1 | 2 |
|---|---:|---:|---:|
| **0** | 0 | 0 | 0 |
| **1** | 0 | 1 | 2 |
| **2** | 0 | 2 | 2 |

### Disyunción

| OR | 0 | 1 | 2 |
|---|---:|---:|---:|
| **0** | 0 | 1 | 2 |
| **1** | 1 | 1 | 1 |
| **2** | 2 | 1 | 2 |

Estas tablas conservan la indeterminación cuando la evidencia disponible no basta. En AND, un falso conocido determina el resultado; en OR, un verdadero conocido lo determina. Los operadores son puros, simétricos para AND/OR y no producen efectos laterales.

No se incluyen XOR, implicación, equivalencia ni cuantificadores en Z2: requieren especificación separada. Los operadores no escalan niveles automáticamente.

## Resolución fractal

Cuando una evaluación produce `2`, un coordinador de resolución podrá transferirla explícitamente al siguiente nivel, aplicando las mismas reglas a un contexto ampliado. El nivel superior no cambia el significado de los valores ni falsifica evidencia anterior.

El escalamiento debe ser trazable y acotado por profundidad, presupuesto de pasos y cancelación. Al agotar presupuesto, el resultado permanece `2`. Escalar no concede autoridad ni muta memoria.

## Fronteras

1. Núcleo determinista y sin efectos laterales.
2. Serialización estable como 0, 1 y 2.
3. Indeterminación nunca oculta ni convertida a autorización.
4. Mismas reglas en cada nivel.
5. Evidencia reproducible de niveles consultados.
6. Toda mutación sigue pasando por `RequestTransition()`.

## EN — Purpose and semantics

Zyrion is PER's native ternary logic capability: `0` False, `1` True, `2` Indeterminate. Indeterminate is a valid result, never an error or a boolean, and is never silently coerced.

### Initial Z2 algebra

The first operator set adopts strong Kleene three-valued logic (K3) as an explicit, deterministic baseline. This does not claim that every future organism logic must be limited to K3.

- NOT: 0→1, 1→0, 2→2.
- AND: false dominates; true requires both operands true; otherwise the result is indeterminate.
- OR: true dominates; false requires both operands false; otherwise the result is indeterminate.

The tables are the exact transpose of the Spanish tables above. Operators are pure, deterministic, and side-effect free. XOR, implication, equivalence, and quantifiers are intentionally excluded pending separate specifications. Operators do not trigger fractal escalation automatically.

## Fractal resolution

A coordinator may explicitly pass an indeterminate result to the next resolution level with expanded context, applying the same rules. Escalation is traceable and bounded by depth, step budget, and cancellation. Exhaustion leaves the result indeterminate. Escalation grants no authority and cannot mutate memory.

Every state mutation remains subject to `RequestTransition()`.
