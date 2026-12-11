import { createPrivateKey, createPublicKey, randomBytes, sign, verify } from "node:crypto";

const required = [
  "WITNESS_URL", "WITNESS_SERVICE_ID", "WITNESS_PRIVATE_KEY_PKCS8",
  "AUTHORITY_PRIVATE_KEY_PKCS8", "ROOT_CID", "AUTHORITY_PEER_ID",
  "BOOTSTRAP_SEQUENCE",
];
for (const key of required) {
  if (!process.env[key]) throw new Error(`missing required environment variable: ${key}`);
}
if (process.env.BOOTSTRAP_HEAD_CID === undefined) {
  throw new Error("missing required environment variable: BOOTSTRAP_HEAD_CID");
}
const url = process.env.WITNESS_URL.replace(/\/$/, "");
const serviceID = process.env.WITNESS_SERVICE_ID;
const root = process.env.ROOT_CID;
const authority = process.env.AUTHORITY_PEER_ID;
const sequence = Number(process.env.BOOTSTRAP_SEQUENCE);
const headCID = process.env.BOOTSTRAP_HEAD_CID;
if (!Number.isSafeInteger(sequence) || sequence < 0 || (sequence === 0) !== (headCID === "")) {
  throw new Error("invalid bootstrap tuple");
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
  verifyReceipt(receipt, { sequence: receipt.sequence, head_cid: receipt.head_cid, nonce, status: "read" });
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
if (checkpoint.sequence < sequence) {
  await publish(sequence, headCID, [200]);
  checkpoint = await getCheckpoint();
}
if (checkpoint.sequence !== sequence || checkpoint.head_cid !== headCID) {
  throw new Error("deployed witness does not match the independently verified bootstrap checkpoint");
}
if (sequence > 0) await publish(sequence - 1, "bafkrollbackprobe", [409]);
if (sequence > 0) await publish(sequence, "bafkforkprobe", [409]);
console.log(JSON.stringify({
  service_id: serviceID, root_cid: root, authority_peer_id: authority,
  sequence: checkpoint.sequence, head_cid: checkpoint.head_cid,
  receipt_signature_verified: true, nonce_read_verified: true,
  rollback_rejected: sequence > 0, same_sequence_fork_rejected: sequence > 0,
}));
