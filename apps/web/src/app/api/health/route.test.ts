import { afterEach, describe, expect, it, vi } from "vitest";
import { GET } from "./route";

afterEach(() => { vi.unstubAllGlobals(); vi.unstubAllEnvs(); });

describe("operational health", () => {
  it("verifies every dependency and returns only safe states and a commit", async () => {
    vi.stubEnv("SYSAP_API_BASE_URL", "http://127.0.0.1:8080");
    vi.stubEnv("RENDER_GIT_COMMIT", "a".repeat(40));
    vi.stubGlobal("fetch", vi.fn(async (url: string) => new Response(JSON.stringify({
      status: url.endsWith("/healthz") ? "ok" : "ready", service: "sysap-api",
      private_field: "never-forwarded",
    }))));
    const response = await GET();
    expect(response.status).toBe(200);
    expect(response.headers.get("Cache-Control")).toBe("no-store");
    expect(await response.json()).toEqual({ status: "ready", revision: "a".repeat(40), api: "ready", database: "ready", auth: "ready" });
  });
  it("hides errors, provider bodies and malformed revision values", async () => {
    vi.stubEnv("RENDER_GIT_COMMIT", "private-token");
    vi.stubGlobal("fetch", vi.fn(async () => new Response("private-key", { status: 503 })));
    const response = await GET();
    expect(response.status).toBe(503);
    expect(await response.json()).toEqual({ status: "unavailable", revision: null, api: "unavailable", database: "unavailable", auth: "unavailable" });
  });
});
