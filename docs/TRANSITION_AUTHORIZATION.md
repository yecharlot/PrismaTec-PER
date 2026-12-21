# Root-scoped signed transition authorization

## Contract

PER can require Ed25519 authorization of every transition with
`Config.RequireSignedTransitions = true`. In this mode, the configured
`Authenticator` must implement both `TransitionProofAuthenticator` and
`TrustedActorKeyResolver`; otherwise `NewEntity` fails closed.

A caller constructs a `TransitionRequest`, obtains the exact bytes with
`TransitionSigningBytes(rootCID, request)`, signs those bytes with the private
key registered for `ActorID`, and places the resulting signature in
`AuthorizationSignature`.

The domain-separated signed payload binds:

- the entity `RootCID`;
- `TransitionID`;
- `ActorID`;
- requested `Capability`;
- `ExpectedVersion`;
- SHA-256 digest of the JSON-serialized operation;
- SHA-256 digest of the exact candidate state after applying the operation;
- digest of transition metadata (cognition and optional AOS definition).

The verifier resolves the actor's public key from its trusted key registry.
A key supplied by the request or record is never trusted as its own authority.
PER independently checks the expected version. In legacy mode, capability checks
use the configured static authority. In strict mode, capability checks use the
persisted RootCID owner/delegation state and its trusted public keys. A valid
signature alone does not grant a capability.

Before signing, the caller computes the candidate state hash with
`ExpectedTransitionStateHash(currentSnapshot.Data(), operation)` and sets it on
`TransitionRequest.ExpectedStateHash`. PER independently executes the operation
on an isolated draft and rejects the proposal if the resulting state hash differs.
The persisted proof records that expected hash; recovery compares it with the
recorded state hash. This prevents a valid operation signature from being paired
with a different committed state. Cognition and AOS definition metadata are also
digested into the signed payload and checked during recovery.

## Persistence and recovery

Accepted strict-mode transitions persist a `TransitionAuthorization` in the
same atomic record/outbox write. Its payload digest is included in causal
`Evidence`, so the evidence hash chain binds the proof reference. Recovery
re-verifies every post-bootstrap proof against the configured trusted actor-key
registry and rejects missing, altered, cross-root, or invalid signatures. Any
pre-bootstrap legacy prefix is checked for chain integrity but is not represented
as cryptographically authenticated; the bootstrap signature adopts its exact
previous evidence head.

The signed operation must have a stable JSON representation and deterministic,
side-effect-free `Apply` behavior. `ExpectedTransitionStateHash` previews the
operation against an isolated copy, and PER applies it again at commit; operations
must therefore be safe to evaluate more than once. Opaque runtime values and
function closures are not suitable signed operations.

## Migration boundary

The default `RequireSignedTransitions` value remains false to preserve existing
callers and persisted histories. Such legacy transitions are **not** upgraded
retroactively and are not cryptographically authenticated by this feature.
Applications must explicitly enable strict mode and provision trusted actor
public keys before claiming signed-transition protection. Strict recovery accepts a legacy prefix only when `AllowRootAuthorityBootstrapMigration`
is explicitly enabled for the migration operation. The bootstrap binds the exact
previous evidence-head hash; all later records require valid proofs. After bootstrap,
recovery requires a pinned `RootAuthorityAnchor` created from the bootstrap evidence
and authority state. The anchor prevents truncation before bootstrap. It does not
pin the latest post-bootstrap head; freshness against replay of an older valid suffix
requires a latest-head checkpoint or independent witness/quorum service. Operators
must never silently relabel legacy records as authenticated.

The current trusted actor-key registry remains process configuration. Strict mode now requires the RootCID authority lifecycle described in `ROOT_AUTHORITY_LIFECYCLE.md`; it does not infer transition authority from ANS owner keys. Nodes must provision the relevant public keys before they can accept or recover strict histories. Automatic distributed key discovery and wall-clock delegation expiry are not implemented; delegation validity uses entity-version intervals for deterministic cross-node verification.


## Fail-closed behavior for bootstrapped entities

Once any committed snapshot contains `RootAuthorityState`, legacy mode is no longer permitted to recover or mutate that RootCID. A non-strict recovery returns `ErrStrictAuthorityRequired`; a legacy transition cannot create the authority state key or write into an entity that already has it. This prevents a process started without strict configuration from silently bypassing owner/delegate checks.

The node manager uses strict read-only recovery when its trusted actor-key registry and RootCID bootstrap anchor are configured. Its verification authenticator rejects writes even after successful proof verification.
