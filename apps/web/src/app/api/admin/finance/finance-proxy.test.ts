import { beforeEach, describe, expect, it, vi } from "vitest";
import { financeProxy } from "./proxy";
import { getAccessToken } from "@/lib/auth/cookies";
import { getSession } from "@/lib/auth/session";
import { validateOrigin } from "@/lib/auth/csrf";

vi.mock("@/lib/auth/cookies", () => ({ getAccessToken: vi.fn() }));
vi.mock("@/lib/auth/session", () => ({ getSession: vi.fn() }));
vi.mock("@/lib/auth/csrf", () => ({ validateOrigin: vi.fn() }));

const org = "11111111-1111-4111-8111-111111111111";
const athlete = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const charge = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
function request(method: string, body?: object) {
  return new Request("http://localhost/api/admin/finance", { method, ...(body ? { body: JSON.stringify(body), headers: { "content-type": "application/json" } } : {}) });
}

describe("finance BFF", () => {
  beforeEach(() => {
    vi.resetAllMocks();
    vi.stubGlobal("fetch", vi.fn());
    vi.mocked(validateOrigin).mockReturnValue(true);
    vi.mocked(getAccessToken).mockResolvedValue("fixture-token");
    vi.mocked(getSession).mockResolvedValue({ status: "authenticated", user: { id: "owner", name: "Owner", role: "owner", organizationId: org } });
  });
  it("blocks invalid origin and non-owner without forwarding", async () => {
    vi.mocked(validateOrigin).mockReturnValueOnce(false);
    expect((await financeProxy(request("PUT", { amount_cents: 100, due_day: 5 }), "settings", athlete)).status).toBe(403);
    expect(getSession).not.toHaveBeenCalled();
    vi.mocked(getSession).mockResolvedValueOnce({ status: "authenticated", user: { id: "trainer", name: "Trainer", role: "trainer", organizationId: org } });
    expect((await financeProxy(request("GET"), "charges", athlete)).status).toBe(403);
    expect(fetch).not.toHaveBeenCalled();
  });
  it("uses only session organization and token and accepts exact 204", async () => {
    vi.mocked(fetch).mockResolvedValueOnce(new Response(null, { status: 204 }));
    const result = await financeProxy(request("PUT", { amount_cents: 12345, due_day: 28 }), "settings", athlete);
    expect(result.status).toBe(204);
    const [url, init] = vi.mocked(fetch).mock.calls[0]!;
    expect(String(url)).toContain(`/v1/organizations/${org}/athletes/${athlete}/finance/settings`);
    expect(init?.headers).toMatchObject({ Authorization: "Bearer fixture-token", "X-Organization-ID": org });
    expect(init?.body).toBe(JSON.stringify({ amount_cents: 12345, due_day: 28 }));
  });
  it("rejects invalid values, unconfirmed payment and unexpected success", async () => {
    expect((await financeProxy(request("PUT", { amount_cents: Number.MAX_SAFE_INTEGER + 1, due_day: 1 }), "settings", athlete)).status).toBe(400);
    expect((await financeProxy(request("PUT", { amount_cents: 100, due_day: 29 }), "settings", athlete)).status).toBe(400);
    expect((await financeProxy(request("POST", { amount_cents: 100, paid_on: "2026-11-01", method: "cash", note: "", confirmed: false }), "payment", charge)).status).toBe(400);
    expect(fetch).not.toHaveBeenCalled();
    vi.mocked(fetch).mockResolvedValueOnce(new Response("{}", { status: 200 }));
    expect((await financeProxy(request("PUT", { amount_cents: 100, due_day: 1 }), "settings", athlete)).status).toBe(502);
  });
  it("propagates pending policy and rejects unsafe or wrong-athlete data", async () => {
    vi.mocked(fetch).mockResolvedValueOnce(Response.json({ error: { code: "future_charge_policy_pending" } }, { status: 422 }));
    const pending = await financeProxy(request("POST", { competence: "2099-01" }), "charges", athlete);
    expect(await pending.json()).toEqual({ error: "future_charge_policy_pending" });
    vi.mocked(fetch).mockResolvedValueOnce(Response.json({ items: [{ id: charge, athlete_id: athlete, competence: "2026-11", due_date: "2026-11-10", amount_cents: Number.MAX_SAFE_INTEGER + 1, status: "pending", paid_on: null, paid_by_membership_id: null }] }));
    expect((await financeProxy(request("GET"), "charges", athlete)).status).toBe(502);
    vi.mocked(fetch).mockResolvedValueOnce(Response.json({ items: [{ id: charge, athlete_id: org, competence: "2026-11", due_date: "2026-11-10", amount_cents: 100, status: "pending", paid_on: null, paid_by_membership_id: null }] }));
    expect((await financeProxy(request("GET"), "charges", athlete)).status).toBe(502);
  });
  it("forwards a confirmed integral payment and rejects a mismatched generated competence", async () => {
    vi.mocked(fetch).mockResolvedValueOnce(new Response(null, { status: 204 }));
    const payment = { amount_cents: 12345, paid_on: "2026-11-15", method: "cash", note: "", confirmed: true };
    expect((await financeProxy(request("POST", payment), "payment", charge)).status).toBe(204);
    expect(String(vi.mocked(fetch).mock.calls[0]![0])).toContain(`/v1/organizations/${org}/finance/charges/${charge}/payment`);
    vi.mocked(fetch).mockResolvedValueOnce(Response.json({ id: charge, athlete_id: athlete, competence: "2026-10", due_date: "2026-10-10", amount_cents: 12345, status: "pending", paid_on: null, paid_by_membership_id: null }, { status: 201 }));
    expect((await financeProxy(request("POST", { competence: "2026-11" }), "charges", athlete)).status).toBe(502);
  });
});
