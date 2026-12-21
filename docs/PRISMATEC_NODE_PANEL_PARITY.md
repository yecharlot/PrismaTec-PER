# PrismaTEC node panel: original capability parity and PER evolution

## Purpose

The node panel is the operational workspace of PrismaTEC, not merely a node-health dashboard. It must preserve the useful workflows in the original `research/original-prismatec/index.html` while replacing unsafe or ephemeral mechanisms with PER-owned identity, persistence, authorization, evidence, and recovery.

This document is an implementation inventory and acceptance contract. A panel section is not considered implemented merely because it has a heading, mock data, or a disabled control. Each capability must have a real API/MCP contract, authorization boundary, persistence semantics, tests, and an honest UI state.

## Architectural invariants

1. **PER owns identity and durable state.** RootCID is the organism's continuity; NodeID is custody; PeerID is transport. The panel must not conflate them.
2. **One mutation path.** Every durable change to an organism, model, execution, app, relation, or authority must pass through `Entity.RequestTransition`. Preview and compilation may produce immutable candidates, never hidden commits.
3. **ARKEA reasons; it does not acquire authority.** ARKEA graph exploration, decomposition, inference, and simulation remain proposals until an authorized PER transition commits the result.
4. **LispAI is endogenous, not a shell.** It may inspect, compose, stage, and request declared capabilities. It must not become arbitrary native command execution.
5. **Evidence and recovery are first-class.** Durable artifacts need content digests/CIDs, version lineage, authorization evidence, and reproducible recovery.
6. **Capability honesty.** The panel must distinguish available, local-only, preview-only, experimental, unsupported, and unavailable features. It must not imply replication, execution, certification, or global discovery where only local state exists.
7. **Security by default.** Admin and MCP remain authenticated; destructive actions require explicit confirmation; secrets never enter browser logs or organism payloads.

## Original-to-current capability inventory

Status refers to the current node manager on `main` at the time this inventory was written.

| Original workspace capability | Current PER/ARKEA coverage | Required panel evolution |
|---|---|---|
| Node identity and login | Partial: admin bearer token and node status | Show RootCID, NodeID, PeerID separately; identity provenance, key status, custody and recovery status |
| P2P mesh scan, peers, topology | Partial: connected peers, DHT count, connect/disconnect | Live topology graph, peer capabilities, routes, provider relationships, connection diagnostics and clear connected-vs-provider distinction |
| Neural node state/configuration | Partial: computational models, persisted execution checkpoints, and a panel catalog/topology inspector that reads models directly from PER even before ARKEA graph projection | Dynamic membrane state inspector, thresholds, refractory state, pulse queues, step history, and model lineage controls |
| Synapse creation/cleanup | Partial: directed synapses and weights are visible in a read-only topology inspector | Safe model editor with validation, draft diff, owner approval, revision history and rollback by a new transition |
| Distributed/local inference | Partial: deterministic pulse-step preview plus a local feed-forward evaluator with explicit inputs, outputs, trace, and result digest | Persistent inference sessions, execution budget/TTL, multi-node routing and provenance; no claim of distributed inference until actually exercised |
| Model creation and Lisp model generation | Partial: computational model entities are persisted and discoverable in the panel; topology can be inspected without prior ARKEA projection | Model designer, typed nodes, activations, directed weighted edges, validation, version diff and graph projection |
| Hebbian training and training parameters | Not yet exposed as an operational workflow | Evidence-backed learning proposals, reproducible datasets/episodes, before/after weights, bounded updates, explicit approval and replayable training history |
| Inference test panel | Partial: local feed-forward input/output workbench with deterministic trace and digest | Fixed test suites, expected-output assertions, metrics, batch evaluation, deterministic replay evidence and export |
| VC seal / verifier / revocation | Not present as a complete node-admin workflow | Credential issuance, verification, status and revocation contracts with issuer authority, expiry, schema and evidence; never label a local signature as external certification |
| DNS/ANS register, resolve, list, delete | Partial: local/global ANS registration and resolution | Full record list/detail/history, ownership proof, transfer history, expiry/status and clear local-vs-global resolution |
| UTXO agents and agent modification/transfer | Not present as an integrated PER workflow | Map agent identity and assets to persistent entities; signed capability-limited transfers, replay protection, history and recovery |
| RootCID assignment/query | Partial: RootCID-based persistent entities and inspection | Entity creation/import, ownership bootstrap, lineage, custody changes, migration and safe recovery wizard |
| Web viewer | Not present as a first-class panel workflow | Preview only authorized, content-addressed apps with explicit origin and execution isolation |
| IPFS upload/fetch/blockstore | Covered in part: CID explorer, upload/download, provider lookup, remote and peer retrieval | Pin/unpin policy, DAG explorer, storage accounting, integrity status, local/remote availability and retrieval provenance |
| LispAI editor and dApp conversion | Partial: Lisp evaluate, stage and commit | Editor with syntax/AST feedback, immutable candidate, capability manifest, tests, package and deployment lifecycle |
| Terminal / arbitrary command execution | Intentionally not carried forward as a privileged feature | Replace with typed, audited operational actions. No browser-to-shell bridge |
| dApp deploy and RootCID publication | Partial: static app serving/ANS paths exist, but no complete builder lifecycle | Build, validate, package, store, publish, resolve, serve, version, unpublish and recover with owner approval |
| Proof of Humanity | Not present | Treat as a separate protocol/integration requiring a defined trust model; do not simulate proof or imply verification |
| Audit / forensic event log | Partial: PER causal evidence and history exist, but not a complete panel | Searchable append-only event view, actor, RootCID, version, transition, proof, digest, export and verification status |
| Web Apps: upload/register/server apps | Partial: static app serving exists, no full management UI | Upload, inspect manifest, register, activate, list, version, disable and verify content hash |
| Visual editor: modules/entities/relations/canvas | Partial: ARKEA intellectual graph is inspectable; not a visual authoring environment | Node-and-edge canvas, component palette, property editor, relation editor, preview, validation and commit-as-transition |
| Entity and relation management | Partial: persistent PER entities and ARKEA graph are separate layers | Entity registry, typed relations, lineage, graph queries and safe edits through PER |
| Help and practical examples | Not yet complete | Contextual help, API/MCP examples, security model, storage semantics and runnable offline examples |

## Target information architecture

The panel should be organized around the organism lifecycle, with node operations always available:

- **Overview:** node health, storage, network, identity tuple, alerts and recent evidence.
- **Network:** peers, topology, provider discovery, connectivity diagnostics and replication/retrieval state.
- **Organisms:** create/import, RootCID, ownership, custody, history, recovery, publish/provide and sync.
- **Data:** CID/DAG explorer, upload/download, pin policy, integrity, storage usage and provenance.
- **Intelligence:** computational models, neurons, synapses, executions, pulse traces, inference and learning experiments.
- **ARKEA:** intellectual graph, abstractions, derivations, inquiries, proposals and their evidence.
- **LispAI / AOS:** editor, compiler, candidate staging, capability declarations, activation and version history.
- **Applications:** visual builder, modules, entities, relations, app packages, preview, deployment and ANS publication.
- **Identity & trust:** owner keys, delegates, capabilities, credentials, verification and revocation.
- **Audit:** causal timeline, authorization proofs, integrity verification and export.
- **MCP & integrations:** discoverable tools, scopes, connection state and audit trail.
- **Help:** concepts, safe workflows and API/MCP references.

## Delivery order and acceptance gates

### A. Security and identity foundation
- Complete RootCID-scoped owner bootstrap, transfer/rotation, delegation and revocation.
- Verify authority history on recovery; never trust a public key merely because it is embedded in a record.
- Expose read-only owner/key/capability status in the panel before exposing mutation controls.
- Preserve legacy history through an explicit migration path; do not silently enable strict mode on existing nodes.

### B. Restore the original intelligence workspace
- Expose validated model topology and dynamic execution state.
- Add deterministic inference and training experiments with immutable inputs/results.
- Add a commit path for approved execution checkpoints and learning updates, always through PER.
- Prove single-node behavior first; label multi-node execution experimental until a real multi-peer test demonstrates it.

### C. Restore application and visual authoring
- Build the visual graph editor on the ARKEA/PER graph contracts, not a parallel mutable database.
- Make modules, entities and relations typed graph objects with schema validation and provenance.
- Generate LispAI/AOS candidates from the canvas; compile, test, stage and activate through explicit PER transitions.
- Add application packaging and ANS publication only after owner authority is verifiable.

### D. Trust, audit and operator workflows
- Implement credential workflows only after defining issuer trust, schemas and revocation semantics.
- Add a complete causal audit explorer and export verification.
- Add operational health checks and recovery diagnostics without exposing privileged shell execution.

### E. Compatibility and release gate
- Every panel feature has API and MCP parity where appropriate.
- Every write action has authorization, expected-version checks, validation, evidence, atomic persistence and recovery tests.
- Browser tests cover login/logout, errors, empty states, narrow screens and dangerous-action confirmation.
- Tests include three repeated runs for new deterministic core paths, race checks, `go vet`, and static AMD64/ARM64 builds.
- Documentation states precisely what is local, replicated, preview-only, experimental or production-ready.
- Only merge a capability when its contract and tests are complete; do not mark a placeholder as done.

## Current known API/MCP surface

The current node manager exposes status, peer management, CID block operations, RootCID entity inspection/provision/sync, local/global ANS, LispAI evaluation/staging/commit, AOS compile/activation, ARKEA graph inspection, and ARKEA execution preview. These are useful foundations, but do not constitute full parity with the original panel.

The existing dashboard is embedded in `nodeadmin/dashboard.go`; the original blueprint remains preserved in `research/original-prismatec/index.html`. Future UI work should extract reusable templates/assets where practical, keep the node-admin HTTP surface loopback-bound by default, and add tests alongside each API and panel feature.

## Explicit non-goals

- Do not restore an unrestricted terminal or arbitrary JavaScript/native execution.
- Do not equate peer connectivity with data replication.
- Do not equate a model stored as an entity with a trained or useful model.
- Do not equate a previewed execution step with a committed execution.
- Do not equate an ANS name, a VC, or a signed record with universal trust.
- Do not introduce a second state authority alongside PER.
