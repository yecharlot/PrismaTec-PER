# Zyrion and symbolic runtime foundation / Fundamento lógico y simbólico

## ES — Contrato de Zyrion

Zyrion es una primitiva lógica interna del organismo, no un servicio soberano externo.

- `0`: falso / no.
- `1`: verdadero / sí.
- `2`: indeterminado.

En REP, `2` no se degrada silenciosamente a falso ni se trata como una autorización. Exige una expansión explícita a un nuevo marco de evaluación. El mismo `ZyrionRule` se aplica sin cambios en cada nivel. Cuando un nivel terminal devuelve 0 o 1, ese resultado se propaga como resultado resuelto. Si no puede producirse la expansión, hay ciclo, se cancela el contexto o se alcanza un límite, la evaluación permanece indeterminada y devuelve un error; nunca se inventa una respuesta.

La implementación actual es un evaluador genérico de expansión recursiva. No impone tablas de verdad ni operadores de combinación que todavía no estén definidos por el contrato original de Zyrion. Los límites de profundidad y pasos protegen recursos y no alteran la semántica lógica.

## EN — Zyrion contract

Zyrion is an internal logical primitive of the organism, not an external sovereign service.

- `0`: false / no.
- `1`: true / yes.
- `2`: indeterminate.

In PER, `2` is never silently coerced to false or treated as authorization. It requires an explicit expansion into a new evaluation frame. The same `ZyrionRule` is applied unchanged at every level. When a terminal level returns 0 or 1, that result propagates as the resolved result. If expansion is unavailable, a cycle is detected, the context is cancelled, or a resource limit is reached, evaluation remains indeterminate and returns an error; no answer is fabricated.

The current implementation is a generic recursive expansion evaluator. It does not impose truth tables or combination operators that are not yet defined by Zyrion's original contract. Depth and step limits protect resources without changing logical semantics.

## Implementation boundary

The evaluator is pure with respect to PER entity state. It cannot mutate memory, grant capabilities, execute Genes, or bypass `RequestTransition()`. Integration into authorization and invariant evaluation must be explicit and fail closed. LISPAI parsing/evaluation, content manifests, IPFS adapters, Pulse transports, and distributed coordination are separate implementation steps and are not claimed as implemented by this slice.

## Verification

Run `gofmt`, `go test ./...`, `go test -race ./...`, and `go vet ./...`.
