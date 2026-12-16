# ARKEA + PER Visual Simulator

A local interactive demonstration that calls the repository's actual ARKEA reasoning and validation functions and commits each run through the actual PER `Entity.RequestTransition` boundary.

## Run

From the repository root:

```sh
go run ./examples/arkea-visual-simulator
```

Open http://127.0.0.1:8789.

## Experiment

1. Click **Ejecutar experimento**.
   - ARKEA receives explicit logistics facts and a transitive supply rule.
   - It derives `warehouse-a supplies warehouse-d`.
   - It also derives `warehouse-x supplies warehouse-z` as Indeterminate because one premise lacks evidence.
   - The three-dimensional validator returns `GATHER_EVIDENCE`.
   - PER commits the experiment marker through `RequestTransition`, advancing the entity version and adding causal evidence.
2. Click **Simular evidencia positiva**.
   - The experiment changes only the declared value of the missing route from Indeterminate to True.
   - ARKEA recomputes the closure; the X-to-Z relation becomes True.
   - The external assessment is now True and the validation unifier returns `ACCEPT`.
   - PER commits another transition while preserving the same RootCID and extending history.

## What is real and what is simulated

Real repository code:
- `arkea.Reason` for bounded recursive Horn-style inference, Zyrion propagation and evidence provenance.
- `arkea.UnifyValidation` for internal, relational and external assessment.
- `runtime.Entity.RequestTransition` for actor authentication, capability check, expected-version check, isolated mutation, causal evidence and commit boundary.
- The UI displays the returned facts, derivations, evidence references, PER RootCID, version and transition hashes.

Demo-only adapters and data:
- The logistics facts and evidence references are synthetic fixtures.
- The authenticator and atomic persister/outbox adapter are in-memory demo adapters.
- State and history disappear when the process exits. This demo does **not** claim IPFS durability, backup/recovery, multi-node replication, MCP execution, general natural-language understanding or autonomous discovery of arbitrary rules.
- The evidence toggle is an experiment input. It is not a real-world sensor or independent verifier.

## Tests

```sh
go test ./examples/arkea-visual-simulator -count=1 -v
go test ./examples/arkea-visual-simulator -race -count=1
``

The test verifies both reasoning outcomes and the PER identity/version/history boundary.
