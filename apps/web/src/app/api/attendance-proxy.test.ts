import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { NextRequest } from "next/server";
import { attendanceProxy } from "./attendance-proxy";

vi.mock("@/lib/auth/cookies", () => ({ getAccessToken: vi.fn() }));
vi.mock("@/lib/auth/session", () => ({ getSession: vi.fn() }));
vi.mock("@/lib/auth/csrf", () => ({ validateOrigin: vi.fn() }));
import { getAccessToken } from "@/lib/auth/cookies";
import { getSession } from "@/lib/auth/session";
import { validateOrigin } from "@/lib/auth/csrf";

const org = "11111111-1111-4111-8111-111111111111";
const owner = { status: "authenticated", user: { id: "id", name: "Owner", role: "owner", organizationId: org } } as const;
beforeEach(() => { vi.resetAllMocks(); vi.mocked(getSession).mockResolvedValue(owner); vi.mocked(getAccessToken).mockResolvedValue("synthetic-token"); vi.mocked(validateOrigin).mockReturnValue(true); });
afterEach(() => { vi.unstubAllGlobals(); });

describe("attendance BFF", () => {
  it("recusa escrita sem origem válida antes de acessar sessão ou API", async () => {
    vi.mocked(validateOrigin).mockReturnValue(false);
    const fetcher = vi.fn(); vi.stubGlobal("fetch", fetcher);
    const result = await attendanceProxy(new NextRequest("http://localhost/api/admin/attendance/open", { method: "POST", body: "{}" }), "open");
    expect(result.status).toBe(403); expect(fetcher).not.toHaveBeenCalled(); expect(getSession).not.toHaveBeenCalled();
  });
  it("encaminha abertura usando apenas a organização da sessão e preserva conflito", async () => {
    const fetcher = vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: { code: "attendance_conflict" } }), { status: 409 })); vi.stubGlobal("fetch", fetcher);
    const result = await attendanceProxy(new NextRequest("http://localhost/api/admin/attendance/open", { method: "POST", body: JSON.stringify({ occurrence: "test", organization_id: "untrusted" }) }), "open");
    expect(result.status).toBe(409); expect(result.headers.get("cache-control")).toBe("no-store");
    expect(fetcher.mock.calls[0]![0]).toContain(`/v1/organizations/${org}/attendance/open`);
    expect(fetcher.mock.calls[0]![1].headers["X-Organization-ID"]).toBe(org);
  });
  it("bloqueia atleta na rota administrativa e ignora IDs escolhidos no navegador para consulta própria", async () => {
    vi.mocked(getSession).mockResolvedValue({ ...owner, user: { ...owner.user, role: "athlete" } });
    const fetcher = vi.fn().mockResolvedValue(new Response("[]", { status: 200 })); vi.stubGlobal("fetch", fetcher);
    expect((await attendanceProxy(new NextRequest("http://localhost/api/admin/attendance"), "admin")).status).toBe(403);
    expect(fetcher).not.toHaveBeenCalled();
    expect((await attendanceProxy(new NextRequest("http://localhost/api/athlete/attendance?athlete_profile_id=other"), "athlete")).status).toBe(200);
    expect(fetcher.mock.calls[0]![0]).toMatch(/\/v1\/me\/athlete\/attendance$/);
  });
});
