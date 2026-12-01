import { beforeEach, describe, expect, it, vi } from "vitest";
import { NextRequest } from "next/server";
import { GET } from "./route";

vi.mock("@/lib/auth/cookies", () => ({ getAccessToken: vi.fn() }));
vi.mock("@/lib/auth/session", () => ({ getSession: vi.fn() }));

import { getAccessToken } from "@/lib/auth/cookies";
import { getSession } from "@/lib/auth/session";

describe("GET /api/admin/training-sessions", () => {
  beforeEach(() => {
    vi.resetAllMocks();
    vi.mocked(getAccessToken).mockResolvedValue("opaque-server-token");
  });

  it("denies trainer sessions before forwarding a request to the API", async () => {
    vi.mocked(getSession).mockResolvedValue({
      status: "authenticated",
      user: { role: "trainer", organizationId: "org-id" },
    } as never);
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);

    const response = await GET(new NextRequest("http://localhost/api/admin/training-sessions?from=2026-11-03&to=2026-11-05"));

    expect(response.status).toBe(403);
    expect(await response.json()).toEqual({ error: "access_denied" });
    expect(fetchMock).not.toHaveBeenCalled();
    expect(getAccessToken).not.toHaveBeenCalled();
  });
});
