export interface Env {
  PER_WITNESS: DurableObjectNamespace;
  WITNESS_AUTHORITY_KEYS: string;
  WITNESS_PRIVATE_KEY_PKCS8: string;
  WITNESS_SERVICE_ID: string;
  WITNESS_BOOTSTRAP_CHECKPOINTS: string;
}

type Checkpoint = {
  schema_version: 1;
  root_cid: string;
  authority_peer_id: string;
  sequence: number;
  head_cid: string;
  nonce: string;
  authority_signature: string;
};

function validText(value: unknown, max = 256): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= max;
}
function decodeBase64(value: string): Uint8Array {
  const raw = atob(value);
  return Uint8Array.from(raw, c => c.charCodeAt(0));
}
function encodeBase64(value: Uint8Array): string {
  let raw = "";
  for (const byte of value) raw += String.fromCharCode(byte);
  return btoa(raw);
}
function canonical(value: object): Uint8Array {
  return new TextEncoder().encode(JSON.stringify(value));
}
function payload(checkpoint: Checkpoint) {
  return {
    schema_version: checkpoint.schema_version,
    root_cid: checkpoint.root_cid,
    authority_peer_id: checkpoint.authority_peer_id,
    sequence: checkpoint.sequence,
    head_cid: checkpoint.head_cid,
    nonce: checkpoint.nonce,
  };
}
async function verifyAuthority(checkpoint: Checkpoint, env: Env): Promise<boolean> {
  let keys: Record<string, string>;
  try { keys = JSON.parse(env.WITNESS_AUTHORITY_KEYS) as Record<string, string>; }
  catch { return false; }
  const encodedKey = keys[checkpoint.authority_peer_id];
  if (!validText(encodedKey, 256)) return false;
  try {
    const key = await crypto.subtle.importKey("raw", decodeBase64(encodedKey), { name: "Ed25519" }, false, ["verify"]);
    return await crypto.subtle.verify("Ed25519", key, decodeBase64(checkpoint.authority_signature), canonical(payload(checkpoint)));
  } catch { return false; }
}

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    const url = new URL(request.url);
    if (url.pathname !== "/v1/checkpoint") return new Response("not found", { status: 404 });
    if (request.method === "GET") {
      const root = url.searchParams.get("root_cid") ?? "";
      const authority = url.searchParams.get("authority_peer_id") ?? "";
      const nonce = url.searchParams.get("nonce") ?? "";
      if (!validText(root, 256) || !validText(authority, 256) || !validText(nonce, 256))
        return new Response("invalid checkpoint query", { status: 400 });
      const id = env.PER_WITNESS.idFromName(root + "|" + authority);
      return env.PER_WITNESS.get(id).fetch("https://witness.internal/checkpoint?root_cid=" + encodeURIComponent(root) + "&authority_peer_id=" + encodeURIComponent(authority) + "&nonce=" + encodeURIComponent(nonce), { method: "GET" });
    }
    if (request.method !== "POST") return new Response("method not allowed", { status: 405 });
    const declaredLength = request.headers.get("content-length");
    if (declaredLength !== null && (!/^\d+$/.test(declaredLength) || Number(declaredLength) > 16384))
      return new Response("checkpoint request too large", { status: 413 });
    let checkpoint: Checkpoint;
    try {
      const body = await request.arrayBuffer();
      if (body.byteLength > 16384) return new Response("checkpoint request too large", { status: 413 });
      checkpoint = JSON.parse(new TextDecoder().decode(body)) as Checkpoint;
    } catch { return new Response("invalid JSON", { status: 400 }); }
    if (checkpoint.schema_version !== 1 || !validText(checkpoint.root_cid, 256) ||
      !validText(checkpoint.authority_peer_id, 256) || !Number.isSafeInteger(checkpoint.sequence) ||
      checkpoint.sequence < 0 || typeof checkpoint.head_cid !== "string" || checkpoint.head_cid.length > 256 ||
      !validText(checkpoint.nonce, 256) || !validText(checkpoint.authority_signature, 256) ||
      (checkpoint.sequence === 0 && checkpoint.head_cid !== "") ||
      (checkpoint.sequence > 0 && checkpoint.head_cid === "")) {
      return new Response("invalid checkpoint", { status: 400 });
    }
    if (!await verifyAuthority(checkpoint, env)) return new Response("authority proof rejected", { status: 401 });
    let bootstraps: Record<string, { sequence: number; head_cid: string }>;
    try { bootstraps = JSON.parse(env.WITNESS_BOOTSTRAP_CHECKPOINTS) as Record<string, { sequence: number; head_cid: string }>; }
    catch { return new Response("witness bootstrap configuration invalid", { status: 503 }); }
    const bootstrap = bootstraps[checkpoint.root_cid + "|" + checkpoint.authority_peer_id];
    if (!bootstrap || !Number.isSafeInteger(bootstrap.sequence) || bootstrap.sequence < 0 ||
      typeof bootstrap.head_cid !== "string" ||
      (bootstrap.sequence === 0 && bootstrap.head_cid !== "") ||
      (bootstrap.sequence > 0 && bootstrap.head_cid.length === 0)) {
      return new Response("independently verified bootstrap checkpoint required", { status: 412 });
    }
    const id = env.PER_WITNESS.idFromName(checkpoint.root_cid + "|" + checkpoint.authority_peer_id);
    return env.PER_WITNESS.get(id).fetch("https://witness.internal/checkpoint", {
      method: "POST", headers: { "content-type": "application/json" },
      body: JSON.stringify({
        ...payload(checkpoint), service_id: env.WITNESS_SERVICE_ID,
        bootstrap_sequence: bootstrap.sequence, bootstrap_head_cid: bootstrap.head_cid,
      }),
    });
  },
};

export class PERWitness {
  private readonly sql: SqlStorage;
  constructor(private readonly ctx: DurableObjectState, private readonly env: Env) {
    this.sql = ctx.storage.sql;
    this.sql.exec("CREATE TABLE IF NOT EXISTS high_water (singleton INTEGER PRIMARY KEY CHECK(singleton=1), root_cid TEXT NOT NULL, authority_peer_id TEXT NOT NULL, sequence INTEGER NOT NULL, head_cid TEXT NOT NULL)");
  }

  async fetch(request: Request): Promise<Response> {
    if (request.method === "GET") {
      const readURL = new URL(request.url);
      const nonce = readURL.searchParams.get("nonce") ?? "";
      const root = readURL.searchParams.get("root_cid") ?? "";
      const authority = readURL.searchParams.get("authority_peer_id") ?? "";
      if (!validText(nonce, 256) || !validText(root, 256) || !validText(authority, 256)) return new Response("root, authority and nonce required", { status: 400 });
      const current = this.sql.exec<{ root_cid: string; authority_peer_id: string; sequence: number; head_cid: string }>(
        "SELECT root_cid,authority_peer_id,sequence,head_cid FROM high_water WHERE singleton=1"
      ).toArray()[0];
      const receiptPayload = {
        schema_version: 1, service_id: this.env.WITNESS_SERVICE_ID,
        root_cid: current?.root_cid ?? root, authority_peer_id: current?.authority_peer_id ?? authority,
        sequence: current?.sequence ?? 0, head_cid: current?.head_cid ?? "",
        nonce, status: current ? "read" as const : "uninitialized" as const,
      };
      const privateKey = await crypto.subtle.importKey(
        "pkcs8", decodeBase64(this.env.WITNESS_PRIVATE_KEY_PKCS8),
        { name: "Ed25519" }, false, ["sign"]
      );
      const signature = await crypto.subtle.sign("Ed25519", privateKey, canonical(receiptPayload));
      return Response.json({ ...receiptPayload, witness_signature: encodeBase64(new Uint8Array(signature)) });
    }
    if (request.method !== "POST") return new Response("method not allowed", { status: 405 });
    const declaredLength = request.headers.get("content-length");
    if (declaredLength !== null && (!/^\d+$/.test(declaredLength) || Number(declaredLength) > 16384))
      return new Response("internal checkpoint request too large", { status: 413 });
    let input: {
      schema_version: number; root_cid: string; authority_peer_id: string;
      sequence: number; head_cid: string; nonce: string; service_id: string;
      bootstrap_sequence: number; bootstrap_head_cid: string;
    };
    try {
      const body = await request.arrayBuffer();
      if (body.byteLength > 16384) return new Response("internal checkpoint request too large", { status: 413 });
      input = JSON.parse(new TextDecoder().decode(body)) as typeof input;
    } catch { return new Response("invalid internal request", { status: 400 }); }
    if (input.service_id !== this.env.WITNESS_SERVICE_ID ||
      !validText(input.root_cid, 256) || !validText(input.authority_peer_id, 256) ||
      !Number.isSafeInteger(input.sequence) || input.sequence < 0 ||
      !validText(input.nonce, 256) || !Number.isSafeInteger(input.bootstrap_sequence) ||
      input.bootstrap_sequence < 0 || typeof input.head_cid !== "string" || input.head_cid.length > 256 ||
      typeof input.bootstrap_head_cid !== "string" || input.bootstrap_head_cid.length > 256 ||
      (input.sequence === 0 && input.head_cid !== "") ||
      (input.sequence > 0 && input.head_cid === "") ||
      (input.bootstrap_sequence === 0 && input.bootstrap_head_cid !== "") ||
      (input.bootstrap_sequence > 0 && input.bootstrap_head_cid === "")) {
      return new Response("invalid internal checkpoint", { status: 400 });
    }
    const outcome: { status: "accepted" | "idempotent" | "rollback" | "fork" | "bootstrap_mismatch" } = { status: "accepted" };
    try {
      this.ctx.storage.transactionSync(() => {
        const current = this.sql.exec<{ sequence: number; head_cid: string }>(
          "SELECT sequence,head_cid FROM high_water WHERE singleton=1"
        ).toArray()[0];
        if (!current && (input.sequence !== input.bootstrap_sequence || input.head_cid !== input.bootstrap_head_cid)) {
          outcome.status = "bootstrap_mismatch";
          return;
        }
        if (current && input.sequence < current.sequence) { outcome.status = "rollback"; return; }
        if (current && input.sequence === current.sequence) {
          if (input.head_cid !== current.head_cid) outcome.status = "fork";
          else outcome.status = "idempotent";
          return;
        }
        this.sql.exec(
          "INSERT INTO high_water(singleton,root_cid,authority_peer_id,sequence,head_cid) VALUES(1,?,?,?,?) ON CONFLICT(singleton) DO UPDATE SET root_cid=excluded.root_cid,authority_peer_id=excluded.authority_peer_id,sequence=excluded.sequence,head_cid=excluded.head_cid",
          input.root_cid, input.authority_peer_id, input.sequence, input.head_cid
        );
      });
      if (outcome.status === "bootstrap_mismatch") return new Response("checkpoint does not match independently verified bootstrap", { status: 412 });
      if (outcome.status === "rollback") return new Response("checkpoint rollback", { status: 409 });
      if (outcome.status === "fork") return new Response("same-sequence checkpoint fork", { status: 409 });
      const receiptPayload = {
        schema_version: 1, service_id: input.service_id, root_cid: input.root_cid,
        authority_peer_id: input.authority_peer_id, sequence: input.sequence,
        head_cid: input.head_cid, nonce: input.nonce, status: outcome.status,
      };
      const privateKey = await crypto.subtle.importKey(
        "pkcs8", decodeBase64(this.env.WITNESS_PRIVATE_KEY_PKCS8),
        { name: "Ed25519" }, false, ["sign"]
      );
      const signature = await crypto.subtle.sign("Ed25519", privateKey, canonical(receiptPayload));
      return Response.json({ ...receiptPayload, witness_signature: encodeBase64(new Uint8Array(signature)) });
    } catch {
      return new Response("witness storage or signing failure", { status: 500 });
    }
  }
}
