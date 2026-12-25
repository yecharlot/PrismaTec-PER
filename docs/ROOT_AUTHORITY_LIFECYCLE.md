# RootCID authority lifecycle

## Trust anchor

Strict signed-transition mode requires an explicit RootCID authority bootstrap before any new strict-mode mutation. For a new entity this is the first committed transition. For an existing legacy entity, it is an owner-signed migration transition after the legacy history.

The bootstrap operation carries the owner actor ID and Ed25519 public key, plus the exact previous evidence-head hash when adopting a legacy history. That key is not trusted because it appears in the operation. It must already be present in the node's trusted `Ed25519TransitionAuthenticator` actor-key registry. PER checks that the proposed owner key exactly matches that trusted key, verifies the owner signature over the RootCID-scoped transition, and commits the initial authority state through `Entity.RequestTransition`.

The authority state is stored under `prismatec:root-authority:v1` inside the entity snapshot. It includes the RootCID, owner actor/key, owner epoch, bootstrap version, adopted legacy-head hash, authority-state version, and ordered delegation records. The signed expected-state hash binds this authority state to the transition proof and causal evidence.

No normal strict-mode transition is accepted before bootstrap. The node's process configuration remains the external actor-key trust anchor; a public key embedded only in a record is never accepted as self-authenticating. Strict recovery also requires a `RootAuthorityAnchor` pinned outside the entity history. Build it from the bootstrap evidence and authority state with `NewRootAuthorityAnchor`, then store it in trusted node configuration. This prevents a history truncated before the bootstrap record from silently falling back to an unbootstrapped legacy prefix. `AllowRootAuthorityBootstrapMigration` is an explicit temporary recovery mode for adopting a legacy prefix; disable it after bootstrap and pin the anchor.

## Owner operations

- **Bootstrap**: one-time initialization at entity version zero; creates owner epoch one.
- **Delegate**: owner grants one actor a public key and a finite capability set. The delegate key must also be pinned in the node's trusted actor-key registry.
- **Revoke**: owner marks a delegation revoked at the next entity version. The grant remains in history, preserving auditability.
- **Rotate**: current owner signs a transition that changes owner actor/key and increments the owner epoch. Rotation uses a new actor ID so the trusted registry can retain the historical key and add the new key without ambiguity. The new key must be pinned in the trusted registry before rotation is accepted.

All these changes are ordinary typed PER operations and pass through `RequestTransition`; there is no parallel authority database or direct state mutation path.

## Delegation semantics

A delegation is scoped to the RootCID because it is stored in that entity's authority state. Its capabilities are explicit, and the `authority:` namespace is reserved to the owner.

Validity is deterministic and version-based:

`ValidFromVersion <= currentVersion < ExpiresAfterVersion`

If `RevokedAtVersion` is set, the delegation is inactive at and after that version. This avoids wall-clock disagreement between nodes during recovery. It is not a wall-clock expiry mechanism.

Delegates can perform only the capabilities listed in their grant. They cannot bootstrap, grant, revoke, or rotate root authority.

## Recovery and node configuration

Strict recovery walks the complete ordered PER history. A pre-bootstrap prefix may contain legacy records without authorization proofs; it is checked for ordinary CID/state/evidence-chain integrity but is explicitly not treated as cryptographically authenticated. The bootstrap transition must sign the exact previous evidence head and resulting state, adopting that legacy state under the pinned owner key. After bootstrap, every record must carry a valid strict proof. For each record it:

1. verifies the CID/state/evidence chain;
2. verifies the Ed25519 transition proof and signed resulting-state hash;
3. validates the authority state against the preceding entity snapshot;
4. checks that the actor key matches the trusted registry and was owner/delegate-authorized at that historical version;
5. validates bootstrap, delegation, revocation, and owner-rotation transitions.

Every node that must verify a strict entity needs the bootstrap anchor, owner key, and any delegate keys needed to verify its history. Retain prior owner keys in the trusted registry so historical signatures remain verifiable after rotation. The current implementation does not discover or distribute trusted keys automatically. The bootstrap anchor prevents rollback to a prefix before bootstrap, but it does not pin the latest post-bootstrap head: an older, internally valid post-bootstrap prefix can still be replayed. Detecting that requires a latest-head checkpoint or independent witness/quorum freshness service, which remains a production gap.

## Migration and compatibility

- Legacy mode remains available with `RequireSignedTransitions=false`; it is not cryptographically authenticated.
- Strict mode requires a proof-capable authenticator, a trusted actor-key resolver, and the RootCID bootstrap as the first committed record.
- Existing legacy histories cannot be silently upgraded to strict mode. Migration requires an explicit owner-approved bootstrap/transition plan and a complete recovery test.
- ANS owner keys are a separate application-name authority and are not implicitly reused as PER root-transition authority.

## Operational rule

The panel may display owner, epoch, delegations, validity ranges, and verification state. It must not expose a delegate or owner mutation control until the node is configured with the required trusted keys and the transition can be signed by the corresponding private key. Private keys never leave the user's signing environment.


## Strict verification in the node management panel

The node process can load public trust configuration from two local JSON files:

- `PER_TRANSITION_TRUSTED_KEYS_FILE`: JSON object mapping actor IDs to hex-encoded Ed25519 public keys.
- `PER_ROOT_AUTHORITY_ANCHORS_FILE`: JSON object mapping RootCIDs to their pinned `RootAuthorityAnchor` values.

Both variables must be configured together. These files contain public keys and public evidence anchors, never private signing keys. Keep the files owner-controlled and restrict filesystem access (for example, mode `0600`).

The node manager treats histories without RootAuthorityState or signed authorization proofs as `legacy-integrity-only`: their content-addressed chain and state digests are checked, but no owner authority is claimed. If any record contains a signed authorization proof without the RootCID authority lifecycle, legacy recovery is rejected and an explicit strict migration/recovery path is required; the panel never silently skips signature verification. If a history contains RootAuthorityState, the panel requires a matching trusted actor-key registry and bootstrap anchor and performs strict cryptographic recovery. It refuses to fall back to legacy inspection when strict verification is unavailable or fails.

The strict read-only authenticator verifies historical proofs but rejects all new transitions from the management panel. The panel therefore cannot use its inspection configuration to mutate an entity.
