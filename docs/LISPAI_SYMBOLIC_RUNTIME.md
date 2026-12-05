# LISPAI symbolic execution / Ejecución simbólica LISPAI

## ES — Alcance implementado

LISPAI es una capacidad interna del organismo. Esta primera implementación proporciona un subconjunto Lisp simbólico con:

- parser de S-expressions y literales;
- `quote` / `eval` para tratar código como dato;
- `define`, `lambda` y `apply` para composición;
- `if`, `begin`, `equal?` y `list`;
- lectura de snapshots mediante `get`;
- `propose-set` y `propose-delete`, que producen un plan, no mutaciones directas;
- límites de pasos y profundidad, además de cancelación por contexto.

El resultado de evaluar un programa puede convertirse en un `TransitionOperation`, que solo tiene efecto cuando se presenta a `RequestTransition()` con actor, capacidad y versión esperada válidos. El intérprete no recibe un puntero a Entity ni puede escribir en memoria confirmada, conceder capacidades, acceder a red o ejecutar código anfitrión.

Una condición Zyrion 2 no se convierte implícitamente en verdadero o falso: LISPAI rechaza esa ramificación hasta que la evaluación Zyrion se resuelva.

Este es un subconjunto inicial, no una implementación completa de Common Lisp ni una promesa de compatibilidad con toda la sintaxis histórica de AlsetOS. Macros, tipos compuestos persistentes, módulos, bytecode, sandbox de Gene/WASM y enlace con manifiestos versionados quedan para fases posteriores.

## EN — Implemented scope

LISPAI is an internal organism capability. This first implementation provides a symbolic Lisp subset with:

- an S-expression parser and literals;
- `quote` / `eval` to treat code as data;
- `define`, `lambda`, and `apply` for composition;
- `if`, `begin`, `equal?`, and `list`;
- snapshot reads through `get`;
- `propose-set` and `propose-delete`, which produce a plan rather than direct mutations;
- step/depth limits and context cancellation.

An evaluated program result can be converted into a `TransitionOperation`, which only takes effect when submitted through `RequestTransition()` with a valid actor, capability, and expected version. The interpreter receives no Entity pointer and cannot write committed memory, grant capabilities, access the network, or execute host code.

A Zyrion value 2 is never implicitly converted to true or false: LISPAI rejects that branch until Zyrion evaluation resolves it.

This is an initial subset, not a complete Common Lisp implementation or a promise of compatibility with all historical AlsetOS syntax. Macros, persistent composite types, modules, bytecode, Gene/WASM sandboxing, and integration with versioned manifests remain later phases.
