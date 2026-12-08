# PrismaTec-Core Belief and Evidence Model

## Purpose

This increment introduces the first typed epistemic object from PrismaTec-Core into PER. It is a semantic and validation primitive, not yet a persistent belief graph or a complete Mind implementation.

The model preserves the source profile:

| Core value | Meaning |
|---:|---|
| 0 | Negated |
| 1 | Unknown |
| 2 | Affirmed |

It does not reuse PER Zyrion's numeric meanings. Conversion is explicit through `CoreBelief.ToZyrion()` / `AdaptCoreEpistemicValue()`:

| Core | PER Zyrion |
|---:|---:|
| 0 Negated | 0 False |
| 1 Unknown | 2 Indeterminate |
| 2 Affirmed | 1 True |

Core Safety (OK/Escalate/Block) is not a field of a belief and remains an independent policy/safety domain.

## Typed object

`CoreBelief` contains:

- schema version and explicit epistemic profile;
- stable organism `RootCID`;
- subject, relation and object;
- the Core epistemic value;
- one or more immutable evidence references;
- observation timestamp.

`CoreEvidenceRef` contains a CID, declared source kind, declared source ID and observation timestamp. References are sorted for canonical serialization and defensively copied by the constructor.

The relation vocabulary is intentionally not closed in this increment. The source lineage includes `es`, `es_un`, `implica`, `parte_de`, `tiene`, `no_es`, `requiere`, `causa`, `genera` and `usa`; a future vocabulary/ruleset contract must version those semantics rather than silently hard-code an incomplete list.

## Integrity and trust boundaries

- Belief payloads have deterministic JSON serialization and can be addressed using PER's CIDv1/raw/SHA-256 `ContentCID` format.
- Evidence references must be CIDv1/raw and include declared provenance fields.
- `IPFSStore.VerifyCoreBeliefEvidence` verifies that every referenced block exists locally and its bytes match the referenced CID.
- CID verification proves byte integrity, not who created the bytes, whether the source is truthful, or whether the source is authorized.
- Source ID/kind and observation time are provenance claims at this stage. Cryptographic source attestations, trust policy, and revocation are not implemented by this increment.
- A belief is not a transition, capability, policy decision, or permission to execute Gene.
- Converting a Core value to Zyrion does not alter the source belief or create authority.
- This increment does not yet persist beliefs as first-class entity records or atomically link them to RootCID commit history. The CID helper only calculates the address; a later persistence increment must include the belief block and references in the accepted entity commit/DAG.

## Deliberate exclusions

This increment does not implement:

- inference or deduction;
- first-class `InferenceRecord` persistence;
- ruleset registry/version resolution;
- evidence invalidation/recalculation;
- Mind lifecycle or ActionRequest integration;
- Safety policy evaluation;
- source signatures, trust, or revocation.

These remain separate stages so epistemic state, evidence integrity, provenance authenticity, and execution authority cannot collapse into one mechanism.

## Acceptance criteria for this increment

- Core and PER Zyrion profiles remain distinct and explicitly adapted.
- Invalid values, missing provenance, missing evidence, and malformed CIDs are rejected.
- Canonical payloads do not depend on evidence input ordering.
- Evidence blocks are verified against their actual CID content before they can be treated as locally available.
- The implementation has no direct mutation path into Entity state and no implicit authority.
