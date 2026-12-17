import { DurableObject } from "cloudflare:workers";

interface Env {
  PER_STORE: DurableObjectNamespace<PERStore>;
  PER_PROVIDER_STORAGE_TOKEN: string;
}

interface KVOperation {
  type: "put" | "delete";
  key: string;
  value?: string;
}
interface KVCheck {
  key: string;
  exists: boolean;
  value?: string;
}
interface BatchBody {
  operations?: KVOperation[];
  checks?: KVCheck[];
}

const MAX_KEY_LENGTH = 1024;
const MAX_VALUE_BYTES = 4 * 1024 * 1024;
const MAX_BATCH_BYTES = 8 * 1024 * 1024;
const MAX_BATCH_OPERATIONS = 512;
const MAX_QUERY_PAGE_SIZE = 128;

function response(data: unknown, status = 200): Response {
  return Response.json(data, {
    status,
    headers: { "cache-control": "no-store" },
  });
}

function encodeBytes(bytes: Uint8Array): string {
  let binary = "";
  for (let offset = 0; offset < bytes.length; offset += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(offset, offset + 0x8000));
  }
  return btoa(binary);
}

function decodeBytes(value: string): Uint8Array {
  const binary = atob(value);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
  return bytes;
}

function validKey(key: unknown): key is string {
  return typeof key === "string" && key.length > 0 &&
    key.length <= MAX_KEY_LENGTH && key.startsWith("/");
}

function prefixUpperBound(prefix: string): string | undefined {
  const points = Array.from(prefix, (char) => char.codePointAt(0)!);
  for (let i = points.length - 1; i >= 0; i--) {
    if (points[i] < 0x10ffff) {
      return String.fromCodePoint(...points.slice(0, i), points[i] + 1);
    }
  }
  return undefined;
}

function equalSecret(left: string, right: string): boolean {
  if (left.length !== right.length) return false;
  let difference = 0;
  for (let i = 0; i < left.length; i++) difference |= left.charCodeAt(i) ^ right.charCodeAt(i);
  return difference === 0;
}

export class PERStore extends DurableObject<Env> {
  constructor(ctx: DurableObjectState, env: Env) {
    super(ctx, env);
    this.ctx.storage.sql.exec(
      "CREATE TABLE IF NOT EXISTS per_kv (key TEXT PRIMARY KEY NOT NULL, value BLOB NOT NULL)",
    );
  }

  async fetch(request: Request): Promise<Response> {
    const url = new URL(request.url);
    const route = url.pathname.split("/").filter(Boolean).at(-1) ?? "";

    try {
      if (request.method === "GET" && route === "get") {
        const key = url.searchParams.get("key");
        if (!validKey(key)) return new Response("invalid key", { status: 400 });
        const row = this.ctx.storage.sql.exec<{ value: ArrayBuffer }>(
          "SELECT value FROM per_kv WHERE key = ?", key,
        ).toArray()[0];
        if (!row) return new Response("not found", { status: 404 });
        return response({ value: encodeBytes(new Uint8Array(row.value)) });
      }

      if (request.method === "GET" && route === "get-public") {
        const cid = url.searchParams.get("cid");
        if (!cid || cid.length > 256) return new Response("invalid CID", { status: 400 });
        const privateFound = this.ctx.storage.sql.exec(
          "SELECT 1 AS found FROM per_kv WHERE key = ?", "/ipfs/private/" + cid,
        ).toArray().length > 0;
        if (privateFound) return new Response("private block requires capability exchange", { status: 403 });
        const row = this.ctx.storage.sql.exec<{ value: ArrayBuffer }>(
          "SELECT value FROM per_kv WHERE key = ?", "/ipfs/blocks/" + cid,
        ).toArray()[0];
        if (!row) return new Response("not found", { status: 404 });
        return response({ value: encodeBytes(new Uint8Array(row.value)) });
      }

      if (request.method === "GET" && route === "query") {
        const prefix = url.searchParams.get("prefix") ?? "";
        const cursor = url.searchParams.get("cursor") ?? "";
        const rawLimit = Number(url.searchParams.get("limit") ?? MAX_QUERY_PAGE_SIZE);
        if (prefix.length > MAX_KEY_LENGTH || cursor.length > MAX_KEY_LENGTH ||
            !Number.isInteger(rawLimit) || rawLimit < 1) {
          return new Response("invalid query", { status: 400 });
        }
        const limit = Math.min(rawLimit, MAX_QUERY_PAGE_SIZE);
        const upper = prefixUpperBound(prefix);
        const rows = upper === undefined
          ? this.ctx.storage.sql.exec<{ key: string; value: ArrayBuffer }>(
              "SELECT key, value FROM per_kv WHERE key >= ? AND key > ? AND key <> ? ORDER BY key LIMIT ?",
              prefix, cursor, prefix, limit + 1,
            ).toArray()
          : this.ctx.storage.sql.exec<{ key: string; value: ArrayBuffer }>(
              "SELECT key, value FROM per_kv WHERE key >= ? AND key < ? AND key > ? AND key <> ? ORDER BY key LIMIT ?",
              prefix, upper, cursor, prefix, limit + 1,
            ).toArray();
        const hasMore = rows.length > limit;
        const page = hasMore ? rows.slice(0, limit) : rows;
        return response({
          entries: page.map((row) => ({
            key: row.key,
            value: encodeBytes(new Uint8Array(row.value)),
          })),
          nextCursor: hasMore ? page[page.length - 1].key : null,
        });
      }

      if (request.method === "POST" && route === "batch") {
        const raw = await request.text();
        if (new TextEncoder().encode(raw).byteLength > MAX_BATCH_BYTES) {
          return new Response("batch body too large", { status: 413 });
        }
        const body = JSON.parse(raw) as BatchBody;
        const operations = body.operations ?? [];
        const checks = body.checks ?? [];
        if (!Array.isArray(operations) || operations.length > MAX_BATCH_OPERATIONS ||
            !Array.isArray(checks) || checks.length > MAX_BATCH_OPERATIONS) {
          return new Response("invalid batch", { status: 400 });
        }
        for (const operation of operations) {
          if (!operation || !validKey(operation.key) ||
              (operation.type !== "put" && operation.type !== "delete") ||
              (operation.type === "put" && typeof operation.value !== "string")) {
            return new Response("invalid operation", { status: 400 });
          }
          if (operation.type === "put") {
            try {
              if (decodeBytes(operation.value!).byteLength > MAX_VALUE_BYTES) {
                return new Response("value exceeds 4 MiB limit", { status: 413 });
              }
            } catch {
              return new Response("invalid base64 value", { status: 400 });
            }
          }
        }
        for (const check of checks) {
          if (!check || !validKey(check.key) || typeof check.exists !== "boolean" ||
              (check.exists && typeof check.value !== "string")) {
            return new Response("invalid condition", { status: 400 });
          }
        }

        this.ctx.storage.transactionSync(() => {
          for (const check of checks) {
            const row = this.ctx.storage.sql.exec<{ value: ArrayBuffer }>(
              "SELECT value FROM per_kv WHERE key = ?", check.key,
            ).toArray()[0];
            const exists = !!row;
            if (exists !== check.exists ||
                (exists && encodeBytes(new Uint8Array(row!.value)) !== check.value)) {
              throw new Error("PER_CONDITION_FAILED");
            }
          }
          for (const operation of operations) {
            if (operation.type === "delete") {
              this.ctx.storage.sql.exec("DELETE FROM per_kv WHERE key = ?", operation.key);
            } else {
              this.ctx.storage.sql.exec(
                "INSERT INTO per_kv(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
                operation.key, decodeBytes(operation.value!),
              );
            }
          }
        });
        return new Response(null, { status: 204 });
      }
      return new Response("not found", { status: 404 });
    } catch (error) {
      if (error instanceof Error && error.message === "PER_CONDITION_FAILED") {
        return new Response("conditional commit conflict", { status: 409 });
      }
      console.error("PER SQLite Durable Object request failed", error);
      return new Response("Durable Object storage operation failed", { status: 500 });
    }
  }
}

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    const url = new URL(request.url);
    if (url.pathname === "/health") {
      if (request.method !== "GET" && request.method !== "HEAD") {
        return new Response("method not allowed", { status: 405 });
      }
      return new Response(request.method === "HEAD" ? null : "ok\n", {
        headers: { "cache-control": "no-store" },
      });
    }

    if (!url.pathname.startsWith("/v1/")) return new Response("not found", { status: 404 });
    const expected = "Bearer " + (env.PER_PROVIDER_STORAGE_TOKEN ?? "");
    if (!env.PER_PROVIDER_STORAGE_TOKEN ||
        !equalSecret(request.headers.get("Authorization") ?? "", expected)) {
      return new Response("unauthorized", { status: 401 });
    }

    const parts = url.pathname.split("/").filter(Boolean);
    if (parts.length !== 3 || parts[0] !== "v1" ||
        !/^[a-zA-Z0-9._:-]{1,128}$/.test(parts[1])) {
      return new Response("invalid persistence route", { status: 400 });
    }
    const stub = env.PER_STORE.get(env.PER_STORE.idFromName(parts[1]));
    return stub.fetch(request);
  },
} satisfies ExportedHandler<Env>;
