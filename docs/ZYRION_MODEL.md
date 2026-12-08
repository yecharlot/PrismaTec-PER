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

Cuando una evaluación produce `2`, ese valor es simultáneamente **Indeterminado** y el **activador de resolución fractal autosimilar**. No es falso, no es verdadero, no es error y no puede convertirse por coerción booleana.

El coordinador transfiere explícitamente el estado `2` al siguiente nivel de resolución. Cada nivel vuelve a aplicar las mismas reglas Zyrion, con la misma semántica y estructura de evaluación, sobre un contexto/evidencia ampliado. La autosimilitud significa que el nivel superior no inventa operadores privilegiados ni cambia el significado de 0, 1 o 2: replica el mismo mecanismo a otra escala.

El sumidero conserva el estado indeterminado mientras no exista evidencia suficiente para resolverlo. Si el siguiente nivel devuelve `2`, el resultado vuelve a activar el mismo proceso en el nivel posterior. Si devuelve `0` o `1`, la resolución termina con ese resultado, preservando la cadena de evidencia y los niveles recorridos. Si se alcanza el límite de profundidad, pasos o cancelación antes de resolverlo, el sumidero retiene `2`; nunca lo sustituye por falso, verdadero ni una decisión por defecto.

El escalamiento debe ser trazable y acotado por profundidad, presupuesto de pasos y cancelación. Escalar no concede autoridad ni muta memoria. Una resolución `1` tampoco autoriza una acción: toda mutación sigue sujeta a policy y `RequestTransition()`.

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

Value `2` is both **Indeterminate** and the **trigger for self-similar fractal resolution**. It is not false, true, an error, or a value that may be coerced to boolean.

The coordinator explicitly passes `2` to the next resolution level. Every level reapplies the same Zyrion rules and evaluation structure to expanded context/evidence. Self-similarity means no privileged operators or changed meanings for 0, 1, or 2 are introduced at higher levels.

The sink retains Indeterminate while evidence is insufficient. If the next level returns `2`, it triggers the same process at the following level. If it returns `0` or `1`, resolution ends with that value and preserves the evidence chain and visited levels. If depth, step budget, or cancellation is reached first, the sink retains `2`; it never substitutes false, true, or a default decision.

Escalation is traceable and bounded. It grants no authority and cannot mutate memory. A resolved `1` is not action authorization: every mutation remains subject to policy and `RequestTransition()`.

Every state mutation remains subject to `RequestTransition()`.
