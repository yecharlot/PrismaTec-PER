import { createPrivateKey, createPublicKey, randomBytes, verify } from "node:crypto";

const required = [
  "A_URL", "B_URL", "A_SERVICE_ID", "B_SERVICE_ID",
  "A_SIGNING_KEY", "B_SIGNING_KEY", "ROOT_CID", "AUTHORITY_PEER_ID",
  "EXPECTED_SEQUENCE", "EXPECTED_HEAD_CID",
];
for (const name of required) {
  if (process.env[name] === undefined || process.env[name] === "") {
    throw new Error(`missing required environment variable: ${name}`);
  }
}
if (process.env.A_URL === process.env.B_URL ||
    process.env.A_SERVICE_ID === process.env.B_SERVICE_ID) {
  throw new Error("quorum requires distinct witness endpoints and service IDs");
}

const root = process.env.ROOT_CID;
const authority = process.env.AUTHORITY_PEER_ID;
const expectedSequence = Number(process.env.EXPECTED_SEQUENCE);
const expectedHead = process.env.EXPECTED_HEAD_CID;
if (!Number.isSafeInteger(expectedSequence) || expectedSequence < 0 ||
    (expectedSequence === 0) !== (expectedHead === "")) {
  throw new Error("expected checkpoint sequence/head tuple is invalid");
}

function loadWitness(label) {
  const url = new URL(process.env[label + "_URL"]);
  if (url.protocol !== "https:") throw new Error(label + " witness endpoint must use HTTPS");
  const serviceID = process.env[label + "_SERVICE_ID"];
  const privateKey = createPrivateKey({
    key: Buffer.from(process.env[label + "_SIGNING_KEY"], "base64"),
    format: "der",
    type: "pkcs8",
  });
  if (privateKey.asymmetricKeyType !== "ed25519") {
    throw new Error(label + " witness key must be Ed25519");
  }
  const publicDER = createPublicKey(privateKey).export({ format: "der", type: "spki" });
  const publicRaw = publicDER.subarray(publicDER.length - 32);
  const publicKey = createPublicKey({
    key: Buffer.concat([Buffer.from("302a300506032b6570032100", "hex"), publicRaw]),
    format: "der",
    type: "spki",
  });
  return { label, url: url.toString().replace(/\/$/, ""), serviceID, publicKey, publicRaw };
}

const witnesses = [loadWitness("A"), loadWitness("B")];
if (witnesses[0].publicRaw.equals(witnesses[1].publicRaw)) {
  throw new Error("quorum witness signing keys are not cryptographically independent");
}

function canonical(value) {
  return Buffer.from(JSON.stringify(value));
}
async function readCheckpoint(witness) {
  const nonce = randomBytes(32).toString("base64");
  const query = new URLSearchParams({
    root_cid: root,
    authority_peer_id: authority,
    nonce,
  });
  const response = await fetch(
    witness.url + "/v1/checkpoint?" + query,
    { redirect: "error", signal: AbortSignal.timeout(15000) },
  );
  if (!response.ok) throw new Error(witness.label + " witness read failed: HTTP " + response.status);
  const bytes = Buffer.from(await response.arrayBuffer());
  if (bytes.length > 16384) throw new Error(witness.label + " witness response exceeded 16 KiB");
  let receipt;
  try { receipt = JSON.parse(bytes.toString("utf8")); }
  catch { throw new Error(witness.label + " witness returned invalid JSON"); }

  const payload = {
    schema_version: 1,
    service_id: witness.serviceID,
    root_cid: root,
    authority_peer_id: authority,
    sequence: receipt.sequence,
    head_cid: receipt.head_cid,
    nonce,
    status: "read",
  };
  if (receipt.schema_version !== 1 ||
      receipt.service_id !== witness.serviceID ||
      receipt.root_cid !== root ||
      receipt.authority_peer_id !== authority ||
      receipt.sequence !== expectedSequence ||
      receipt.head_cid !== expectedHead ||
      receipt.nonce !== nonce ||
      receipt.status !== "read" ||
      typeof receipt.witness_signature !== "string" ||
      !verify(null, canonical(payload), witness.publicKey,
        Buffer.from(receipt.witness_signature, "base64"))) {
    throw new Error(witness.label + " witness receipt, nonce, signature or checkpoint tuple is invalid");
  }
  return { sequence: receipt.sequence, head_cid: receipt.head_cid };
}

const checkpoints = await Promise.all(witnesses.map(readCheckpoint));
if (checkpoints[0].sequence !== checkpoints[1].sequence ||
    checkpoints[0].head_cid !== checkpoints[1].head_cid) {
  throw new Error("rollback witness quorum diverged; refusing acceptance");
}
console.log(JSON.stringify({
  quorum_read: "success",
  witness_a: witnesses[0].serviceID,
  witness_b: witnesses[1].serviceID,
  sequence: checkpoints[0].sequence,
  head_cid: checkpoints[0].head_cid,
  signatures_verified: true,
  nonce_binding_verified: true,
  independent_signing_keys: true,
}));
