# ARKEA node graph explorer

## Scope

The PER node dashboard and its authenticated MCP endpoint can inspect an ARKEA intellectual graph belonging to a locally persisted PER RootCID. The feature reconstructs the entity from its verified record history and then validates the append-only ARKEA graph projection.

This is a read-only surface. It does not grant the node administrator authority over the organism, execute LispAI, alter model weights, create graph objects, or commit a PER transition.

## Dashboard

Open **Grafo intelectual ARKEA** in the node dashboard, enter the organism RootCID, and select **Explorar grafo**. The result includes:

- RootCID and committed PER entity version;
- graph object, relation and derivation counts;
- computational model IDs, graph versions, model revisions, content digests, node counts and synapse counts;
- the validated graph projection, including object payloads and provenance.

The dashboard queries only the active node's configured datastore. A RootCID that is not present locally must first be recovered through the existing authorized entity synchronization workflow. The explorer does not silently query remote custodians.

## HTTP API

`GET /api/v1/arkea/graph?root_cid=<RootCID>`

Requires the node's administrative bearer token. Returns the same inspection structure used by the dashboard. Missing RootCID is rejected. Corrupt or unavailable local entity/graph data is returned as an error; invalid history is never silently omitted.

## MCP

Tool: `per.arkea.graph.inspect`

Input:

```json
{"root_cid":"<RootCID>"}
```

The tool is exposed by the node's existing authenticated MCP endpoint. It returns the verified local graph inspection and has no write counterpart in this feature.

## Authority and consistency

- The inspector calls `IPFSStore.EntityManifest` and `RecoverEntity`, so the entity record chain, evidence hashes, snapshots and AOS references are checked by the existing PER recovery path.
- The reconstructed entity uses an empty authority map and a deny-all authenticator. Even internal graph commit calls cannot pass the PER transition gate.
- The graph is loaded through `PERIntellectualGraph.Load`; graph event CIDs, event linkage, graph versions and graph invariants are verified by the existing ARKEA persistence implementation.
- The endpoint does not claim that a local graph is globally replicated or that referenced evidence CIDs prove truth.
- This is inspection of one RootCID at a time. It does not enumerate every organism in the network or report remote custody.

## Deliberate exclusions

This feature does not implement neuron execution, inference, training, Hebbian learning, distributed scheduling, federated learning, app deployment or LispAI mutation. Those require separate versioned execution contracts, reproducible results and PER-authorized transitions.


## Neural execution preview

The graph inspection now includes locally persisted computational execution summaries: execution ID, pinned model revision, checkpoint revision, step, status, digest, neuron/synapse counts, pending pulse count and pending causal references.

Authenticated HTTP endpoint:

`POST /api/v1/arkea/execution/preview-step`

Start from a committed local checkpoint:

```json
{"root_cid":"<RootCID>","execution_id":"<execution-id>"}
```

Continue a temporary preview by submitting the returned next checkpoint:

```json
{"execution": { "...": "the complete next_execution object returned by the previous preview" }}
```

The response contains the next checkpoint and a digest-bearing step result. The dashboard retains that checkpoint only in page memory, allowing multiple preview steps; resetting or refreshing returns the preview to the committed local checkpoint.

MCP tool: `per.arkea.execution.preview_step`, with root_cid and execution_id. It previews one step from the verified local checkpoint.

**No preview is persisted.** The node recovers the source entity through the read-only inspector and runs the pure step engine. It does not call RequestTransition, change execution revision in the entity, mutate weights, or grant the node administrator authority over the organism. A separate owner-authorized workflow is required to commit checkpoints with model:execute.
