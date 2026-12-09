# PER capability matrix

**Revision audited:** `c58e6f10927eeaf4b14cab0e292e10b1991a5153`  
**Branch:** `feature/per-cognitive-cycle`  
**Audit type:** source/documentation/test inventory. This is not a production certification, performance benchmark, or independent security audit.

This matrix separates what the repository implements from what is demonstrated by automated tests, what is partial, and what remains future work. A test name is evidence of an exercised contract, not proof of every deployment condition.

## Status vocabulary

- **Implemented + tested:** implementation exists and repository tests exercise its principal contract.
- **Implemented, bounded:** working subset with documented limits.
- **Experimental:** demonstrator or narrow domain example; not a production integration.
- **Pending:** no complete implementation evidenced in this revision.
- **Not claimed:** explicitly outside the guarantees of this design/revision.

## Capability matrix

| Capability | Status | Source evidence | Test evidence / boundary |
|---|---|---|---|
| Persistent entity identity and versioned evolution | Implemented + tested | `runtime/entity.go`, `identity.go`, `transition.go`, `evidence.go` | `entity_test.go`, `record_test.go`, `version_overflow_test.go`; RootCID is stable identity, version/content CIDs evolve. |
| Single authorized mutation path | Implemented + tested | `runtime/transition.go`, `authority.go`, `memory.go`, `evidence.go` | `entity_test.go`, `record_test.go`, and integration tests in the package suite; transition validates actor, authority, capability, version, invariants and persists before in-memory commit. |
| Isolated state draft and atomic persistence boundary | Implemented + tested | `runtime/transition.go`, `runtime/ipfs_store.go` | `ipfs_store_test.go`, `record_test.go`; storage batch is atomic within one local Pebble datastore, not a distributed transaction. |
| Content-addressed persistence and commit DAG | Implemented + tested | `runtime/ipfs_store.go`, `docs/IPFS_CONTENT_STORAGE.md` | `ipfs_store_test.go`, `incomplete_dag_recovery_test.go`; CID and dependency validation. |
| Restart recovery and causal history reconstruction | Implemented + tested | `runtime/recovery.go`, `runtime/evidence.go` | `distributed_recovery_integration_test.go`, `incomplete_dag_recovery_test.go`; malformed/incomplete dependencies fail closed. |
| Custody authorization distinct from transport identity | Implemented + tested | `runtime/entity_sync.go`, `docs/CUSTODY_AUTHORIZATION.md` | `recovery_authority_isolation_test.go`, `unauthorized_custodian_recovery_test.go`, `entity_sync_test.go`; provider signature authenticates PeerID, not RootCID authority. |
| Synchronization and stale-version protection | Implemented + tested | `runtime/entity_sync.go`, `runtime/recovery.go` | `entity_sync_test.go`, `stale_custodian_version_test.go`, `multi_custodian_selection_test.go`; no general consensus or quorum custody. |
| Peer block exchange and discovery | Implemented, bounded | `runtime/peer_block_exchange.go`, `runtime/peer_discovery.go` | `peer_block_exchange_test.go`, `peer_discovery_test.go`; LAN/static peer flows have examples. Real multi-machine field validation is a separate manual procedure, not implied by CI. |
| GossipSub head/revocation announcements and outbox redelivery | Implemented, bounded | `runtime/gossipsub.go`, `runtime/entity_event_replicator.go`, `runtime/outbox.go` | `gossipsub_test.go`, `entity_event_replicator_test.go`, `outbox_redelivery_integration_test.go`; announcements are advisory, not durable delivery or consensus. |
| Mind evidence-backed evaluation and proposal boundary | Implemented, bounded | `runtime/mind.go`, `runtime/cognition.go`, `runtime/aos_mind.go` | `mind_test.go`, `cognition_test.go`, `aos_mind_test.go`; bounded rule/evidence evaluation, not general intelligence or an LLM. |
| Zyrion ternary evaluation and indeterminate handling | Implemented, bounded | `runtime/zyrion.go`, `runtime/zyrion_eval.go`, `runtime/zyrion_operators.go` | `zyrion_test.go`, `zyrion_eval_test.go`, `zyrion_operators_test.go`; PER/AlsetOS profile is 0=False, 1=True, 2=Indeterminate. Unresolved 2 cannot authorize Gene execution. |
| PrismaTec-Core epistemic profile bridge | Implemented + tested | `runtime/core_semantics_adapter.go` (if present in this revision), `docs/LISPAI_ZYRION_ORIGINAL_PARITY.md` | `core_semantics_adapter_test.go`; explicit mapping is required because Core and AlsetOS numeric profiles differ. Safety state remains orthogonal. |
| LISPAI parser, evaluator and staged state proposals | Implemented, bounded | `runtime/lispai_parser.go`, `lispai_values.go`, `lispai_eval.go`, `lispai_gene.go` | `lispai_parser_test.go`, `lispai_eval_test.go`, `lispai_gene_test.go`; bounded symbolic language, not full Common Lisp or arbitrary host execution. |
| AOS manifest compilation and immutable definitions | Implemented, bounded | `runtime/lispai_aos_compiler.go`, `aos_manifest.go`, `aos_definition.go` | `lispai_aos_compiler_test.go`, `aos_manifest_test.go`, `aos_definition_test.go`; supported declaration subset only; unsupported forms fail closed. |
| AOS contracts, assembly and Gene binding | Implemented, bounded | `runtime/aos_contracts.go`, `aos_assembly.go`, `aos_gene.go` | `aos_contracts_test.go`, `aos_assembly_test.go`, `aos_gene_test.go`; explicit exact-version bindings; currently narrow operation/effect set. |
| Multi-effect LISPAI transition | Implemented + tested | `runtime/lispai_gene.go`, `runtime/cognition.go`, `runtime/transition.go` | `lispai_gene_test.go`, `cognition_test.go`; ordered effects prevalidated and committed as one transition/version increment. |
| Pulse from committed entity-head events | Implemented + tested | `runtime/pulse.go`, `runtime/gossipsub.go` | `pulse_test.go`, `entity_event_replicator_test.go`; Pulse is advisory and follows successful publication/commit boundaries. |
| Smart-WMS inventory example | Experimental | `examples/smart-wms/inventory/`, `docs/SMART_WMS_EXPERIMENT.md` | Inventory tests exercise receipt/dispatch/adjustment, authority and stock invariants. This is not a complete WMS. |
| Full Alset Studio/UI runtime and rendering | Pending | No complete PER UI renderer/Studio adapter evidenced | UI tree compilation is not UI execution. |
| REST/API, deployment and host-integration adapters | Pending | No complete production adapter suite evidenced | Must remain explicit adapters; manifest declarations do not grant host authority. |
| Confidential block-level access control and encryption | Pending / restricted | `docs/CUSTODY_AUTHORIZATION.md` documents the boundary | Do not publish confidential entity records through the current public block-exchange path. |
| Distributed consensus, quorum custody and global conflict resolution | Not claimed | Explicitly outside current local custody policy | PeerID allowlists and GossipSub do not create consensus. |
| Production-grade multi-site network validation | Pending | `docs/LAN_FIELD_VALIDATION.md`, `docs/ROUTED_NETWORK_FIELD_VALIDATION.md` | Automated loopback tests are not a substitute for two-machine LAN/VPN/Internet field reports. |
| Reproducible performance and capacity numbers | Pending | No audited benchmark report in this revision | Do not publish latency, throughput, storage cost or scale claims before measurement. |

> Audit note: the matrix references files that exist at the audited revision. If a cited test file is renamed or removed in a later revision, update this matrix with the code change.

## Highest-value remaining validation

1. **Field networking:** run the documented two-machine LAN test and record commit SHA, PeerIDs, outputs and logs; then run a separate routed/VPN scenario.
2. **Security boundary:** add block-level authorization/encryption before treating private content exchange as production-safe; separately design delegation, revocation and key rotation.
3. **Cognitive semantics:** add cross-profile golden tests that prove Core epistemic values never get confused with AlsetOS/PER's 0/1/2 profile and that Safety is orthogonal.
4. **Application proof:** complete a second-node Smart-WMS lifecycle demonstration: create entity, evolve under explicit authority, replicate, stop/restart, recover, and continue without identity substitution.
5. **Performance:** establish baselines before optimization.

## Benchmark plan (no invented results)

Create benchmarks only after fixing representative fixtures and documenting machine/runtime details. Suggested Go benchmark groups:

- `BenchmarkTransition/Noop`, `BenchmarkTransition/SingleEffect`, `BenchmarkTransition/MultiEffect`
- `BenchmarkRecovery/History_10`, `History_100`, `History_1000`
- `BenchmarkEntitySync/Blocks_10`, `Blocks_100`, `Blocks_1000`
- `BenchmarkMind/Evidence_10`, `Evidence_100`
- `BenchmarkZyrion/Rules_10`, `Rules_100`
- `BenchmarkLispAI/Eval_Small`, `Eval_Sequence`

Record at minimum: Go version, OS/architecture, CPU, RAM, storage type, commit SHA, benchmark command, warm/cold cache condition, fixture sizes, allocations/op, bytes/op, ns/op, and repeated-run variance. Separate CPU evaluation from durable persistence and network transfer. Never compare a memory-only transition against a persisted or networked transition as if they were equivalent.

## Release-readiness gate

PER should not be described as production-ready until the following are independently evidenced:

- real two-node field validation on LAN and at least one routed/private network;
- block-level confidentiality controls appropriate to the data class;
- documented operational procedures for backup, key custody/rotation, revocation and recovery;
- workload-specific performance and resource measurements;
- a complete end-to-end application scenario with explicit failure/restart tests;
- external review of threat model, authorization and recovery semantics.

This is a living engineering inventory, not a marketing scorecard.
