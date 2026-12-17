import { DurableObject } from "cloudflare:workers";

interface ProviderState {
  publicHost: string;
  peerId?: string;
  contentCID?: string;
  identityFingerprint: string;
  processStartedAt?: number;
  processStatus?: string;
}

interface Env {
  PER_PROVIDER: DurableObjectNamespace<PERProvider>;
  PER_STORE: DurableObjectNamespace<PERStore>;
  PER_PROVIDER_IDENTITY_SEED: string;
  PER_PROVIDER_STORAGE_TOKEN: string;
  PER_PROVIDER_PUBLIC_HOST?: string;
  PER_PROVIDER_PAYLOAD?: string;
}

const CONTROL_PORT = 8080;
const LIBP2P_PORT = 10000;
const INACTIVITY_TIMEOUT_MS = 5 * 60 * 60 * 1000;
const ALARM_INTERVAL_MS = 4 * 60 * 60 * 1000;
const PROVIDER_STATE_KEY = "provider:state";

function json(data: unknown, status = 200): Response {
  return new Response(JSON.stringify(data, null, 2), {
    status,
    headers: { "content-type": "application/json; charset=utf-8", "cache-control": "no-store" },
  });
}

export class PERProvider extends DurableObject<Env> {
  private starting?: Promise<void>;

  constructor(ctx: DurableObjectState, env: Env) {
    super(ctx, env);
  }

  async fetch(request: Request): Promise<Response> {
    const url = new URL(request.url);

    if (url.pathname === "/_per/status") {
      const state = await this.ctx.storage.get<ProviderState>(PROVIDER_STATE_KEY);
      return json({
        service: "per-public-ipfs-provider",
        durableObject: "active",
        containerRunning: this.ctx.container?.running ?? false,
        provider: state ?? null,
      });
    }

    if (!this.env.PER_PROVIDER_IDENTITY_SEED) {
      return json({ error: "PER_PROVIDER_IDENTITY_SEED secret is not configured" }, 503);
    }
    if (!this.env.PER_PROVIDER_STORAGE_TOKEN) {
      return json({ error: "PER_PROVIDER_STORAGE_TOKEN secret is not configured" }, 503);
    }

    try {
      await this.ensureStarted(url.host);
      const port = url.pathname === "/health" || url.pathname === "/status"
        ? CONTROL_PORT
        : LIBP2P_PORT;

      const target = new URL(request.url);
      target.protocol = "http:";
      target.host = "container";
      const forwarded = new Request(target, request);
      forwarded.headers.delete("host");

      return await this.ctx.container!.getTcpPort(port).fetch(forwarded);
    } catch (error) {
      console.error("PER provider request failed", error);
      return json({ error: "PER provider is starting or unavailable" }, 503);
    }
  }

  async alarm(): Promise<void> {
    const state = await this.ctx.storage.get<ProviderState>(PROVIDER_STATE_KEY);
    if (!state?.publicHost || !this.env.PER_PROVIDER_IDENTITY_SEED || !this.env.PER_PROVIDER_STORAGE_TOKEN) return;

    try {
      await this.ensureStarted(state.publicHost);
    } catch (error) {
      console.error("PER provider alarm recovery failed", error);
      await this.ctx.storage.setAlarm(Date.now() + 60_000);
    }
  }

  private async ensureStarted(requestHost: string): Promise<void> {
    this.starting ??= this.startAndWait(requestHost).finally(() => {
      this.starting = undefined;
    });
    await this.starting;
  }

  private async startAndWait(requestHost: string): Promise<void> {
    const container = this.ctx.container;
    if (!container) throw new Error("PER provider Container binding is unavailable");

    const configuredHost = this.env.PER_PROVIDER_PUBLIC_HOST?.trim();
    const current = await this.ctx.storage.get<ProviderState>(PROVIDER_STATE_KEY);
    const publicHost = configuredHost || current?.publicHost || requestHost;
    const identityFingerprint = await this.fingerprint(this.env.PER_PROVIDER_IDENTITY_SEED);

    if (current?.identityFingerprint && current.identityFingerprint !== identityFingerprint) {
      throw new Error("PER provider identity secret changed; refusing silent PeerID rotation");
    }

    if (!publicHost || publicHost.includes("/") || publicHost.includes(":")) {
      throw new Error("Invalid PER_PROVIDER_PUBLIC_HOST");
    }

    if (!current || current.publicHost !== publicHost) {
      await this.ctx.storage.put<ProviderState>(PROVIDER_STATE_KEY, {
        ...current,
        publicHost,
        identityFingerprint,
      });
    }

    if (!container.running) {
      container.start({
        image: container.images.base,
        instance: "lite",
        enableInternet: true,
        env: {
          PER_PROVIDER_IDENTITY_SEED: this.env.PER_PROVIDER_IDENTITY_SEED,
          PER_PROVIDER_STORAGE_ENDPOINT: "https://" + publicHost,
          PER_PROVIDER_STORAGE_TOKEN: this.env.PER_PROVIDER_STORAGE_TOKEN,
          PER_PROVIDER_PUBLIC_HOST: publicHost,
          PER_PROVIDER_CONTROL_PORT: String(CONTROL_PORT),
          PER_PROVIDER_DATA_DIR: "/tmp/per-public-ipfs-provider",
          PORT: String(LIBP2P_PORT),
          ...(this.env.PER_PROVIDER_PAYLOAD
            ? { PER_PROVIDER_PAYLOAD: this.env.PER_PROVIDER_PAYLOAD }
            : {}),
        },
      });
    }

    await container.setInactivityTimeout(INACTIVITY_TIMEOUT_MS);
    const control = container.getTcpPort(CONTROL_PORT);
    let lastError: unknown;

    for (let attempt = 0; attempt < 90; attempt++) {
      try {
        const response = await control.fetch("http://container/health", {
          signal: AbortSignal.timeout(1_000),
        });
        await response.body?.cancel();
        if (!response.ok) throw new Error(`Provider health returned ${response.status}`);

        const statusResponse = await control.fetch("http://container/status", {
          signal: AbortSignal.timeout(2_000),
        });
        if (statusResponse.ok) {
          const status = await statusResponse.json() as {
            status?: string;
            peer_id?: string;
            content_cid?: string;
          };
          await this.ctx.storage.put<ProviderState>(PROVIDER_STATE_KEY, {
            publicHost,
            identityFingerprint,
            peerId: status.peer_id,
            contentCID: status.content_cid,
            processStatus: status.status,
            processStartedAt: Date.now(),
          });
        }

        await this.ctx.storage.setAlarm(Date.now() + ALARM_INTERVAL_MS);
        return;
      } catch (error) {
        lastError = error;
        await new Promise((resolve) => setTimeout(resolve, 500));
      }
    }

    throw new Error("PER provider Container did not become healthy", { cause: lastError });
  }

  private async fingerprint(value: string): Promise<string> {
    const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(value));
    return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
  }
}


const MAX_VALUE_BYTES = 4 * 1024 * 1024;
const MAX_BATCH_OPERATIONS = 10_000;

function equalSecret(left: string, right: string): boolean {
  if (left.length !== right.length) return false;
  let difference = 0;
  for (let i = 0; i < left.length; i++) difference |= left.charCodeAt(i) ^ right.charCodeAt(i);
  return difference === 0;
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
        if (key === null) return new Response("missing key", { status: 400 });
        const row = this.ctx.storage.sql.exec<{ value: ArrayBuffer }>(
          "SELECT value FROM per_kv WHERE key = ?", key,
        ).toArray()[0];
        if (!row) return new Response("not found", { status: 404 });
        return Response.json({ value: encodeBytes(new Uint8Array(row.value)) });
      }

      if (request.method === "GET" && route === "get-public") {
        const cid = url.searchParams.get("cid");
        if (!cid || cid.length > 256) return new Response("invalid CID", { status: 400 });
        let value: Uint8Array | undefined;
        let privateFound = false;
        this.ctx.storage.transactionSync(() => {
          privateFound = !!this.ctx.storage.sql.exec(
            "SELECT key FROM per_kv WHERE key = ?", "/ipfs/private/" + cid,
          ).toArray()[0];
          if (!privateFound) {
            const row = this.ctx.storage.sql.exec<{ value: ArrayBuffer }>(
              "SELECT value FROM per_kv WHERE key = ?", "/ipfs/blocks/" + cid,
            ).toArray()[0];
            if (row) value = new Uint8Array(row.value);
          }
        });
        if (privateFound) return new Response("private block requires capability exchange", { status: 403 });
        if (!value) return new Response("not found", { status: 404 });
        return Response.json({ value: encodeBytes(value) });
      }

      if (request.method === "GET" && route === "query") {
        const prefix = url.searchParams.get("prefix") ?? "";
        if (prefix.length > 1024) return new Response("prefix too long", { status: 400 });
        const rows = this.ctx.storage.sql.exec<{ key: string; value: ArrayBuffer }>(
          "SELECT key, value FROM per_kv WHERE substr(key, 1, ?) = ? AND key <> ? ORDER BY key",
          prefix.length, prefix, prefix,
        ).toArray();
        return Response.json({
          entries: rows.map((row) => ({ key: row.key, value: encodeBytes(new Uint8Array(row.value)) })),
        });
      }

      if (request.method === "POST" && route === "batch") {
        const raw = await request.text();
        if (new TextEncoder().encode(raw).byteLength > 16 * 1024 * 1024) {
          return new Response("batch body too large", { status: 413 });
        }
        const body = JSON.parse(raw) as {
          operations?: Array<{ type: string; key: string; value?: string }>;
          checks?: Array<{ key: string; exists: boolean; value?: string }>;
        };
        const operations = body.operations ?? [];
        const checks = body.checks ?? [];
        if (!Array.isArray(operations) || operations.length > MAX_BATCH_OPERATIONS ||
            !Array.isArray(checks) || checks.length > MAX_BATCH_OPERATIONS) {
          return new Response("invalid batch", { status: 400 });
        }
        for (const operation of operations) {
          if (!operation || typeof operation.key !== "string" ||
              operation.key.length < 1 || operation.key.length > 1024 ||
              !operation.key.startsWith("/") ||
              (operation.type !== "put" && operation.type !== "delete") ||
              (operation.type === "put" && typeof operation.value !== "string")) {
            return new Response("invalid operation", { status: 400 });
          }
          if (operation.type === "put") {
            try {
              if (decodeBytes(operation.value!).byteLength > MAX_VALUE_BYTES) {
                return new Response("value exceeds 4 MiB Durable Object limit", { status: 413 });
              }
            } catch {
              return new Response("invalid base64 value", { status: 400 });
            }
          }
        }
        for (const check of checks) {
          if (!check || typeof check.key !== "string" || check.key.length > 1024 ||
              !check.key.startsWith("/") || typeof check.exists !== "boolean" ||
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
      console.error("PER Durable Object storage request failed", error);
      return new Response("Durable Object storage operation failed", { status: 500 });
    }
  }
}


export default {
  fetch(request: Request, env: Env): Promise<Response> {
    const path = new URL(request.url).pathname;
    if (path.startsWith("/v1/")) {
      const expected = "Bearer " + (env.PER_PROVIDER_STORAGE_TOKEN ?? "");
      if (!env.PER_PROVIDER_STORAGE_TOKEN ||
          !equalSecret(request.headers.get("Authorization") ?? "", expected)) {
        return Promise.resolve(new Response("unauthorized", { status: 401 }));
      }
      const parts = path.split("/").filter(Boolean);
      if (parts.length !== 3 || parts[0] !== "v1" ||
          !/^[a-zA-Z0-9._:-]{1,128}$/.test(parts[1])) {
        return Promise.resolve(new Response("invalid persistence route", { status: 400 }));
      }
      return env.PER_STORE.get(env.PER_STORE.idFromName(parts[1])).fetch(request);
    }
    return env.PER_PROVIDER.getByName("public-provider").fetch(request);
  },
} satisfies ExportedHandler<Env>;
