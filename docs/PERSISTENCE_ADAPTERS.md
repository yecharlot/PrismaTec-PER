# PER Persistence Adapter Contract

## Purpose

PER owns identity, authority, transition validation, causal evidence and recovery semantics. A provider owns durable representation and storage mechanics. Changing providers must not change RootCID, grant custody or authorize a transition.

The primary composition boundary is runtime.PersistenceStore. It composes contracts for atomic transition/outbox persistence, ordered Record loading, CID block storage, private-block metadata, backup/restore, AOS definition blocks, cognitive evidence verification, capability revocations, entity DAG installation, capability declarations and resource closing.

## Current providers

| Mode | Authority | Replica/cache | Default |
|---|---|---|---|
| Native Pebble | Local Pebble | None | Yes |
| Cloudflare DO SQLite | Remote DO namespace | None | No |
| Mirror | Cloudflare | Local Pebble replica | No |
| DHT store | Independent selector; Pebble by default | Depends on selected mode | Pebble |

The local node selects entity storage with PER_PROVIDER_STORAGE_MODE and DHT storage separately with PER_PROVIDER_DHT_STORAGE_MODE. Credentials do not implicitly switch modes.

## Mandatory guarantees

A complete provider must truthfully declare:
1. Durable writes.
2. Atomic transition + Outbox commit at its declared scope.
3. Content-addressed blocks and CID verification.
4. Complete ordered history recovery.
5. Durable Outbox leases and lease-owner validation.
6. Private-block isolation.
7. Verified backup and restore.
8. AOS definition storage and cognitive evidence verification.
9. Durable capability revocation state.
10. Entity manifest and DAG installation.

Cross-root atomicity is separate and must not be inferred from per-store or per-RootCID atomicity. No capability declaration implies consensus, leader election or fork resolution.

## Provider semantics

### Pebble

The native store uses go-ds-pebble with pebble.Sync. One process owns a datastore path at a time. The entity commit, Outbox envelope, manifest, pins, indexes and head pointer are written in a single datastore batch.

### Cloudflare Durable Objects

The Worker in cloudflare-do exposes authenticated key/value operations. Each namespace maps to a SQLite-backed Durable Object; batch conditions and writes run inside one SQLite transaction. The Worker does not implement PER semantics or run libp2p.

### Mirror

Cloudflare is authoritative. A batch commits remotely first and then locally to Pebble. There is no distributed transaction. If the remote commit succeeds and local replication fails, MirrorCommitError means the remote transition may already be committed. Recover from the remote authority before retrying. Full automatic replica reconciliation is not implemented.

## Failure and security rules

- A successful persistence call means the new head and all referenced content are durable at the provider's declared boundary.
- An error must not be interpreted as proof that a remote request did not commit; recover by reading the authoritative head.
- Remote adapters use request contexts and conditional commits where supported.
- Never log tokens or credentials.
- Private-block access must enforce RootCID and namespace boundaries.
- Provider-level snapshots do not replace PER CID/history/Outbox verification.

## Conformance

Every adapter must run the same behavioral contract tests for atomic commits, CID round trips, corruption rejection, private-block isolation, ordered recovery, Outbox lease ownership and verified backup/restore. Provider-specific tests must run against the real service. Capability declarations alone are insufficient.

## Storage efficiency boundary

The provider contract does not require a specific compression or garbage-collection strategy. The current native implementation retains pinned immutable blocks and has no block GC. Record payload is currently embedded in the Outbox envelope as well as stored separately. These are known storage costs, not guarantees required by the adapter contract. See docs/STORAGE_AUDIT.md.
