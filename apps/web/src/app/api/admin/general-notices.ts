import { NextRequest, NextResponse } from "next/server";
import { getAccessToken } from "@/lib/auth/cookies";
import { validateOrigin } from "@/lib/auth/csrf";
import { getSession } from "@/lib/auth/session";

// Route wrappers must pass the notice ID from their own path parameters.
export async function generalNoticesRequest(request: NextRequest, noticeId?: string) {
  if (request.method !== "GET" && !validateOrigin(request)) return NextResponse.json({ error: "forbidden" }, { status: 403 });
  if (!(["GET", "POST", "PUT"].includes(request.method)) || (request.method === "PUT") !== Boolean(noticeId)) return NextResponse.json({ error: "invalid_request" }, { status: 400 });
  if (noticeId && !/^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(noticeId)) return NextResponse.json({ error: "invalid_request" }, { status: 400 });
  const session = await getSession();
  if (session.status !== "authenticated" || session.user.role !== "owner") return NextResponse.json({ error: "access_denied" }, { status: 403 });
  const token = await getAccessToken();
  if (!token) return NextResponse.json({ error: "authentication_required" }, { status: 401 });
  let body: string | null = null;
  if (request.method !== "GET") {
    try {
      const input: unknown = await request.json();
      if (typeof input !== "object" || input === null || Array.isArray(input)) throw new Error("invalid body");
      body = JSON.stringify(input);
      if (body.length > 20000) throw new Error("invalid body");
    } catch { return NextResponse.json({ error: "invalid_request" }, { status: 400 }); }
  }
  try {
    const base = process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080";
    const path = `/v1/organizations/${encodeURIComponent(session.user.organizationId)}/general-notices${noticeId ? `/${encodeURIComponent(noticeId)}` : ""}`;
    const response = await fetch(`${base}${path}`, { method: request.method, headers: { Authorization: `Bearer ${token}`, "X-Organization-ID": session.user.organizationId, "Content-Type": "application/json" }, body, cache: "no-store" });
    const result: unknown = await response.json();
    return NextResponse.json(result, { status: response.status, headers: { "Cache-Control": "no-store" } });
  } catch { return NextResponse.json({ error: "service_unavailable" }, { status: 503 }); }
}
