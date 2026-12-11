# PER Cloudflare rollback witness deployment runbook

This runbook is for the Cloudflare-only two-account topology. It does not use Render or another provider.

## Required Cloudflare topology

Prepare two separately administered Cloudflare accounts. Each account gets its own Worker deployment, Durable Object namespace, API token, service identity, Ed25519 witness signing key and bootstrap configuration. Do not reuse tokens, private keys, service IDs or account IDs. The two accounts remain within Cloudflare's shared provider failure domain.

The Worker uses a SQLite-backed Durable Object. Deploy the same reviewed Worker source independently to both accounts. Use distinct Worker names and endpoints, and verify the resulting service identity and signing public key out-of-band before configuring GitHub.

## GitHub Actions secrets

Configure these repository Actions secrets. Secret values must be entered directly in GitHub, never committed or pasted into source control.

| Secret | Purpose |
|---|---|
| `PER_WITNESS_A_CLOUDFLARE_ACCOUNT_ID` | Cloudflare account ID for witness A |
| `PER_WITNESS_B_CLOUDFLARE_ACCOUNT_ID` | Cloudflare account ID for witness B |
| `PER_WITNESS_A_CLOUDFLARE_API_TOKEN` | Separately scoped deployment token for A |
| `PER_WITNESS_B_CLOUDFLARE_API_TOKEN` | Separately scoped deployment token for B |
| `PER_WITNESS_A_SERVICE_ID` | Unique service ID pinned by clients for A |
| `PER_WITNESS_B_SERVICE_ID` | Unique service ID pinned by clients for B |
| `PER_WITNESS_A_AUTHORITY_KEYS` | JSON map of authority PeerID to base64 raw Ed25519 public key |
| `PER_WITNESS_B_AUTHORITY_KEYS` | Same authority allowlist, independently reviewed |
| `PER_WITNESS_A_PRIVATE_KEY_PKCS8` | Base64 DER PKCS#8 Ed25519 signing private key for A |
| `PER_WITNESS_B_PRIVATE_KEY_PKCS8` | Base64 DER PKCS#8 Ed25519 signing private key for B |
| `PER_WITNESS_A_BOOTSTRAP_CHECKPOINTS` | Independently verified bootstrap checkpoint map for A |
| `PER_WITNESS_B_BOOTSTRAP_CHECKPOINTS` | Independently verified bootstrap checkpoint map for B |
| `PER_WITNESS_SMOKE_AUTHORITY_PRIVATE_KEY_PKCS8` | Authority private key used only by the live smoke test; its public key must match both allowlists |

Each bootstrap map is JSON keyed by `<RootCID>|<authority PeerID>`, with `sequence` and `head_cid`. Both accounts must be initialized from the same independently verified tuple. Do not derive a bootstrap anchor merely from the authority snapshot being tested.

## GitHub Actions variables

Configure these repository Actions variables:

| Variable | Purpose |
|---|---|
| `PER_WITNESS_A_URL` | HTTPS endpoint for witness A |
| `PER_WITNESS_B_URL` | HTTPS endpoint for witness B |
| `PER_WITNESS_SMOKE_ROOT_CID` | RootCID used by the acceptance smoke test |
| `PER_WITNESS_SMOKE_AUTHORITY_PEER_ID` | Authority PeerID used by the smoke test |
| `PER_WITNESS_SMOKE_SEQUENCE` | Expected current high-water sequence |
| `PER_WITNESS_SMOKE_HEAD_CID` | Expected current head CID (empty only for sequence zero) |
| `PER_WITNESS_ALLOW_INITIAL_BOOTSTRAP` | Set `true` only for a reviewed first initialization; set `false` after both witnesses are initialized |

## Deployment sequence

1. Verify account ownership and operator access independently for both accounts.
2. Generate distinct Ed25519 witness signing keys and preserve them in the approved secret manager. Verify the public keys and service IDs out-of-band.
3. Establish the bootstrap tuple from independently verified custody evidence. Review it with a second operator before entering it in both bootstrap maps.
4. Add the secrets and variables above in GitHub repository Settings → Secrets and variables → Actions.
5. In Actions, run **Deploy and verify independent PER rollback witnesses** manually.
6. Confirm preflight passes, both matrix deployments finish, and each per-witness smoke result verifies the service ID, nonce-bound signature, expected high-water tuple, rollback rejection and same-sequence fork rejection.
7. Confirm the final `quorum-smoke` job reads both deployed endpoints independently, verifies both Ed25519 signatures and request nonces, and requires an identical RootCID/authority/sequence/head tuple. A missing endpoint, invalid receipt or divergence fails the workflow closed.
8. Immediately set `PER_WITNESS_ALLOW_INITIAL_BOOTSTRAP=false` unless it was already false. Re-run the workflow and verify that it does not reinitialize or advance either witness.

The workflow is not a substitute for the restore drill below. A green deployment/smoke run proves only the checks explicitly reported by that run.

## Required restore and crash-window acceptance

Before operational acceptance, record each account ID, Worker/service ID, Durable Object identity, signed checkpoint receipts, and separately captured Cloudflare recovery bookmarks. Advance both witnesses to a new valid checkpoint. Restore only witness A to its pre-advance bookmark, leaving B current; verify that a fresh PER quorum read fails closed and no custody operation is authorized. Recover A to the current state through a controlled operator procedure, verify exact tuple convergence, and repeat with B as the restored witness.

Also test process termination between (a) witness A commit, (b) witness B commit, and (c) local ledger commit. Exact retry must converge without acknowledging an uncommitted local operation; divergence or an unavailable witness must deny custody authorization.

Retain timestamped logs, signed receipts, restore bookmarks/results, account identities and test outcomes as acceptance evidence. Cloudflare point-in-time recovery is a Cloudflare-managed facility with a bounded recovery window; confirm current account/product availability and retention in the Cloudflare dashboard before relying on it. Two Cloudflare accounts do not protect against a Cloudflare-wide outage.

## Acceptance rule

Keep PR #42 Draft and do not merge it or PR #34 until live two-account deployment, smoke tests, crash-window recovery, one-at-a-time restore/divergence drills, and observed retention evidence all pass.