# Distributed custody ledger: protocol contract

Status: design contract for the next PER phase. This document does not claim that
cross-node revocation propagation or rollback detection is implemented.

## Trust and authority

- A deployment pins the Ed25519 authority public key and its derived libp2p
  PeerID for each RootCID.
- A provider is not an authority merely because it advertises entity content.
- Custody statements remain immutable, RootCID-scoped, signed events. A replica
  accepts only a contiguous extension of its verified local head.
- A different event at an already accepted sequence, a skipped sequence, a
  mismatched previous CID, or a different RootCID is a hard conflict. Never
  select a branch by timestamp or provider preference.

## Pull synchronization

The consumer initiates synchronization with the pinned authority peer, not an
arbitrary content provider. The request identifies the RootCID and the
consumer's last accepted (sequence, head CID). The authority returns a bounded
contiguous suffix plus a signed checkpoint for the resulting head.

The consumer must:
1. verify the authority transport identity against the pinned PeerID;
2. verify every statement signature, RootCID, sequence, previous CID and block
   CID using the same validation rules as local Append;
3. require the returned checkpoint to match the final accepted statement;
4. persist the suffix and new checkpoint atomically;
5. reject a response that is stale, forked, incomplete, oversized or cancelled.

The synchronization API must be explicit and bounded (maximum events, bytes,
and deadline). It must not silently treat a provider's local ledger as the
authority's current ledger.

## Freshness and disconnected nodes

A cached signed ledger proves historical authorization, not that no later
revocation exists. Before remote recovery relies on custody authorization, the
consumer must obtain a fresh authority response bound to a consumer-generated
nonce and the requested RootCID. The authority signs the nonce together with
its current sequence and head CID. A response for another nonce or RootCID is
invalid.

If the authority cannot be reached, the consumer must fail closed for remote
custody recovery when freshness is required. Local access to already recovered
history remains governed by local policy; a network partition must not erase or
rewrite that history. Do not use timestamps alone as proof of freshness.

## Rollback witness

A full datastore restore can roll back both the event index and its local
high-water checkpoint. Detecting that requires a checkpoint held outside the
restored datastore's failure domain.

The witness contract must support monotonic compare-and-advance per RootCID:
- accept a checkpoint only if its sequence is greater than the stored sequence,
  or if both sequence and CID exactly match the current checkpoint;
- reject a lower sequence or a different CID at the same sequence;
- bind the checkpoint to RootCID and the authority identity;
- return a verifiable receipt;
- be independently backed up or operated so restoring the PER datastore alone
  cannot roll it back.

No external witness service is assumed by this design. Until one is configured
and verified, PER must state that whole-store rollback detection is unavailable.

## Required tests before claiming distributed revocation

- grant at authority -> first sync -> authorized recovery;
- revoke while consumer is offline -> reconnect -> sync -> provider denied;
- offline consumer cannot claim freshness from its cached ledger;
- nonce replay, wrong nonce, wrong RootCID and wrong authority rejected;
- out-of-order suffix, skipped sequence, fork and tampered block rejected;
- interrupted transfer leaves the prior checkpoint unchanged;
- concurrent sync attempts converge without sequence regression;
- authority restart preserves the same head;
- restoring an older consumer snapshot is detected when an independent witness
  is configured, and explicitly undetected when it is not;
- three independent PER nodes on distinct hosts/networks validate the protocol.

## Scope boundary

This phase does not introduce consensus, automatic authority election,
delegated sub-authorities, CRDT merging, or timestamp-based conflict resolution.
The pinned authority remains the source of custody decisions. Content discovery
and Bitswap remain separate from custody authority.
