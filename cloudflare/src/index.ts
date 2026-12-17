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
  PER_PROVIDER_IDENTITY_SEED: string;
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
    if (!state?.publicHost || !this.env.PER_PROVIDER_IDENTITY_SEED) return;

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

export default {
  fetch(request: Request, env: Env): Promise<Response> {
    return env.PER_PROVIDER.getByName("public-provider").fetch(request);
  },
} satisfies ExportedHandler<Env>;
