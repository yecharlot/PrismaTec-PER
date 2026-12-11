import { createPrivateKey, createPublicKey, randomBytes, sign, verify } from "node:crypto";

const required = [
  "WITNESS_URL", "WITNESS_SERVICE_ID", "WITNESS_PRIVATE_KEY_PKCS8",
  "WITNESS_BOOTSTRAP_CHECKPOINTS", "AUTHORITY_PRIVATE_KEY_PKCS8", "ROOT_CID", "AUTHORITY_PEER_ID",
  "EXPECTED_SEQUENCE", "ALLOW_INITIAL_BOOTSTRAP",
];
for (const key of required) {
  if (!process.env[key]) throw new Error(`missing required environment variable: ${key}`);
}
if (process.env.EXPECTED_HEAD_CID === undefined) {
  throw new Error("missing required environment variable: EXPECTED_HEAD_CID");
}
const parsedURL = new URL(process.env.WITNESS_URL);
if (parsedURL.protocol !== "https:") throw new Error("witness endpoint must use HTTPS");
const url = process.env.WITNESS_URL.replace(/\/$/, "");
const serviceID = process.env.WITNESS_SERVICE_ID;
const root = process.env.ROOT_CID;
const authority = process.env.AUTHORITY_PEER_ID;
const sequence = Number(process.env.EXPECTED_SEQUENCE);
const headCID = process.env.EXPECTED_HEAD_CID;
const bootstrapMap = JSON.parse(process.env.WITNESS_BOOTSTRAP_CHECKPOINTS);
const bootstrap = bootstrapMap[root + "|" + authority];
if (!bootstrap || !Number.isSafeInteger(Number(bootstrap.sequence)) || Number(bootstrap.sequence) < 0 ||
    typeof bootstrap.head_cid !== "string" ||
    (Number(bootstrap.sequence) === 0) !== (bootstrap.head_cid === "")) {
  throw new Error("invalid independently verified bootstrap tuple");
}
const bootstrapSequence = Number(bootstrap.sequence);
const bootstrapHeadCID = bootstrap.head_cid;
if (!Number.isSafeInteger(sequence) || sequence < bootstrapSequence ||
    (sequence === 0) !== (headCID === "") ||
    (sequence === bootstrapSequence && headCID !== bootstrapHeadCID)) {
  throw new Error("invalid expected current checkpoint");
}
const witnessPrivate = createPrivateKey({ key: Buffer.from(process.env.WITNESS_PRIVATE_KEY_PKCS8, "base64"), format: "der", type: "pkcs8" });
const witnessPublicDER = createPublicKey(witnessPrivate).export({ format: "der", type: "spki" });
const witnessPublicRaw = witnessPublicDER.subarray(witnessPublicDER.length - 32);
const authorityPrivate = createPrivateKey({ key: Buffer.from(process.env.AUTHORITY_PRIVATE_KEY_PKCS8, "base64"), format: "der", type: "pkcs8" });

function canonical(value) { return Buffer.from(JSON.stringify(value)); }
function verifyReceipt(receipt, expected) {
  const payload = {
    schema_version: 1, service_id: serviceID, root_cid: root,
    authority_peer_id: authority, sequence: expected.sequence,
    head_cid: expected.head_cid, nonce: expected.nonce, status: expected.status,
  };
  if (receipt.service_id !== serviceID || receipt.root_cid !== root ||
      receipt.authority_peer_id !== authority || receipt.sequence !== expected.sequence ||
      receipt.head_cid !== expected.head_cid || receipt.nonce !== expected.nonce ||
      receipt.status !== expected.status ||
      !verify(null, canonical(payload), { key: Buffer.concat([
        Buffer.from("302a300506032b6570032100", "hex"), witnessPublicRaw,
      ]), format: "der", type: "spki" }, Buffer.from(receipt.witness_signature, "base64"))) {
    throw new Error("invalid witness signature or receipt tuple");
  }
}
function signAuthority(payload) {
  return sign(null, canonical(payload), authorityPrivate).toString("base64");
}
async function getCheckpoint() {
  const nonce = randomBytes(32).toString("base64");
  const query = new URLSearchParams({ root_cid: root, authority_peer_id: authority, nonce });
  const response = await fetch(`${url}/v1/checkpoint?${query}`);
  if (!response.ok) throw new Error(`witness read failed: HTTP ${response.status}`);
  const receipt = await response.json();
  if (!["read", "uninitialized"].includes(receipt.status)) {
    throw new Error("witness returned an unknown read status");
  }
  verifyReceipt(receipt, {
    sequence: receipt.sequence, head_cid: receipt.head_cid, nonce, status: receipt.status,
  });
  return receipt;
}
async function publish(seq, head, expectedStatuses) {
  const nonce = randomBytes(32).toString("base64");
  const payload = { schema_version: 1, root_cid: root, authority_peer_id: authority, sequence: seq, head_cid: head, nonce };
  const response = await fetch(`${url}/v1/checkpoint`, {
    method: "POST", headers: { "content-type": "application/json" },
    body: JSON.stringify({ ...payload, authority_signature: signAuthority(payload) }),
  });
  if (!expectedStatuses.includes(response.status)) {
    throw new Error(`witness publish returned HTTP ${response.status}, expected ${expectedStatuses.join("/")}`);
  }
  if (response.ok) {
    const receipt = await response.json();
    verifyReceipt(receipt, { sequence: seq, head_cid: head, nonce, status: receipt.status });
    if (!["accepted", "idempotent"].includes(receipt.status)) throw new Error("unexpected witness publish status");
  }
}

let checkpoint = await getCheckpoint();
if (checkpoint.status === "uninitialized") {
  if (process.env.ALLOW_INITIAL_BOOTSTRAP !== "true") {
    throw new Error("witness has no persisted checkpoint; refusing implicit initialization");
  }
  await publish(bootstrapSequence, bootstrapHeadCID, [200]);
  checkpoint = await getCheckpoint();
  if (checkpoint.status !== "read") {
    throw new Error("witness did not persist its independently verified bootstrap checkpoint");
  }
} else if (checkpoint.status !== "read") {
  throw new Error("witness did not return an initialized checkpoint");
}
if (checkpoint.sequence < bootstrapSequence ||
    (checkpoint.sequence === bootstrapSequence && checkpoint.head_cid !== bootstrapHeadCID)) {
  throw new Error("witness is behind or conflicts with the independently verified bootstrap anchor");
}
if (checkpoint.sequence !== sequence || checkpoint.head_cid !== headCID) {
  throw new Error("deployed witness does not match the expected current checkpoint; refusing to advance or repair it during acceptance");
}
if (sequence > 0) await publish(sequence - 1, sequence === 1 ? "" : "bafkrollbackprobe", [409]);
if (sequence > 0) await publish(sequence, "bafkforkprobe", [409]);
console.log(JSON.stringify({
  service_id: serviceID, root_cid: root, authority_peer_id: authority,
  sequence: checkpoint.sequence, head_cid: checkpoint.head_cid,
  receipt_signature_verified: true, nonce_read_verified: true,
  rollback_rejected: sequence > 0, same_sequence_fork_rejected: sequence > 0,
}));
