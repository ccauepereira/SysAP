import { NextRequest } from "next/server";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { evaluationProxy } from "./evaluation-proxy";

vi.mock("@/lib/auth/cookies", () => ({ getAccessToken: vi.fn() }));
vi.mock("@/lib/auth/session", () => ({ getSession: vi.fn() }));
vi.mock("@/lib/auth/csrf", () => ({ validateOrigin: vi.fn() }));
import { getAccessToken } from "@/lib/auth/cookies";
import { getSession } from "@/lib/auth/session";
import { validateOrigin } from "@/lib/auth/csrf";

const id = "11111111-1111-4111-8111-111111111111";
beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(getAccessToken).mockResolvedValue("server-token");
  vi.mocked(validateOrigin).mockReturnValue(true);
});
afterEach(() => { vi.unstubAllGlobals(); });

describe("evaluation BFF", () => {
  it("rejects a trainer before reading a token or forwarding", async () => {
    vi.mocked(getSession).mockResolvedValue({ status: "authenticated", user: { role: "trainer", organizationId: id } } as never);
    const fetcher = vi.fn(); vi.stubGlobal("fetch", fetcher);
    const response = await evaluationProxy(new NextRequest("http://localhost/api/admin/evaluations", { method: "POST", body: "{}" }), "owner");
    expect(response.status).toBe(403);
    expect(getAccessToken).not.toHaveBeenCalled();
    expect(fetcher).not.toHaveBeenCalled();
  });

  it("rejects cross-origin writes", async () => {
    vi.mocked(validateOrigin).mockReturnValue(false);
    const response = await evaluationProxy(new NextRequest("http://localhost/api/admin/evaluations", { method: "POST", body: "{}" }), "owner");
    expect(response.status).toBe(403);
    expect(getSession).not.toHaveBeenCalled();
  });

  it("forwards the original JSON without changing precision and uses the session tenant", async () => {
    vi.mocked(getSession).mockResolvedValue({ status: "authenticated", user: { role: "owner", organizationId: id } } as never);
    const fetcher = vi.fn().mockResolvedValue({ status: 400, json: async () => ({ error: "invalid_request" }) });
    vi.stubGlobal("fetch", fetcher);
    const raw = '{"grades":[1.00000000000000001]}';
    const response = await evaluationProxy(new NextRequest("http://localhost/api/admin/evaluations", { method: "POST", body: raw }), "owner");
    expect(response.status).toBe(400);
    const [url, init] = fetcher.mock.calls[0]!;
    expect(url).toContain(`/organizations/${id}/evaluations`);
    expect(init.headers["X-Organization-ID"]).toBe(id);
    expect(await new Response(init.body).text()).toBe(raw);
    expect(response.headers.get("Cache-Control")).toBe("no-store");
  });

  it("forwards athlete reads only to the self endpoint", async () => {
    vi.mocked(getSession).mockResolvedValue({ status: "authenticated", user: { role: "athlete", organizationId: id } } as never);
    const fetcher = vi.fn().mockResolvedValue({ status: 404, json: async () => ({ error: "not_found" }) });
    vi.stubGlobal("fetch", fetcher);
    const response = await evaluationProxy(new NextRequest(`http://localhost/api/athlete/evaluations/${id}`), "athlete", id);
    expect(response.status).toBe(404);
    expect(fetcher.mock.calls[0]![0]).toContain(`/v1/me/athlete/evaluations/${id}`);
  });

  it("lists only through the athlete self endpoint and never forwards a supplied athlete ID", async () => {
    vi.mocked(getSession).mockResolvedValue({ status: "authenticated", user: { role: "athlete", organizationId: id } } as never);
    const fetcher = vi.fn().mockResolvedValue({ status: 200, json: async () => ({ items: [], has_more: false }) });
    vi.stubGlobal("fetch", fetcher);
    const bad = await evaluationProxy(new NextRequest(`http://localhost/api/athlete/evaluations?athlete_id=${id}`), "athlete");
    expect(bad.status).toBe(400);
    expect(fetcher).not.toHaveBeenCalled();
    const response = await evaluationProxy(new NextRequest("http://localhost/api/athlete/evaluations?offset=20"), "athlete");
    expect(response.status).toBe(200);
    expect(fetcher.mock.calls[0]![0]).toContain("/v1/me/athlete/evaluations?offset=20");
    expect(fetcher.mock.calls[0]![1].headers["X-Organization-ID"]).toBe(id);
  });

  it("denies a non-athlete list before forwarding", async () => {
    vi.mocked(getSession).mockResolvedValue({ status: "authenticated", user: { role: "owner", organizationId: id } } as never);
    const fetcher = vi.fn(); vi.stubGlobal("fetch", fetcher);
    const response = await evaluationProxy(new NextRequest("http://localhost/api/athlete/evaluations"), "athlete");
    expect(response.status).toBe(403);
    expect(fetcher).not.toHaveBeenCalled();
  });
});
