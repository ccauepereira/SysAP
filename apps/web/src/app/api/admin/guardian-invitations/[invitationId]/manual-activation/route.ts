import { NextRequest, NextResponse } from "next/server";
import { getAccessToken } from "@/lib/auth/cookies";
import { getSession } from "@/lib/auth/session";
import { validateOrigin } from "@/lib/auth/csrf";

export async function POST(request: NextRequest, context: { params: Promise<{ invitationId: string }> }) {
  if (!validateOrigin(request)) return NextResponse.json({ error: "forbidden" }, { status: 403 });
  const session = await getSession();
  if (session.status !== "authenticated" || session.user.role !== "owner") return NextResponse.json({ error: "access_denied" }, { status: 403 });
  const token = await getAccessToken();
  if (!token) return NextResponse.json({ error: "authentication_required" }, { status: 401 });
  const { invitationId } = await context.params;
  if (!/^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(invitationId)) return NextResponse.json({ error: "invalid_request" }, { status: 400 });
  try {
    const response = await fetch(`${process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080"}/v1/organizations/${encodeURIComponent(session.user.organizationId)}/guardian-invitations/${invitationId}/manual-activation`, {
      method: "POST", headers: { Authorization: `Bearer ${token}`, "X-Organization-ID": session.user.organizationId }, cache: "no-store",
    });
    const body: unknown = await response.json();
    if (!response.ok) {
      const code = typeof body === "object" && body !== null && "error" in body && typeof body.error === "object" && body.error !== null && "code" in body.error && typeof body.error.code === "string" ? body.error.code : "issuance_failed";
      return NextResponse.json({ error: code }, { status: response.status });
    }
    if (typeof body !== "object" || body === null || !("access_identifier" in body) || typeof body.access_identifier !== "string" || !/^\d{10}$/.test(body.access_identifier) || !("code" in body) || typeof body.code !== "string" || !/^\d{6}$/.test(body.code) || !("expires_at" in body) || typeof body.expires_at !== "string" || Number.isNaN(Date.parse(body.expires_at))) return NextResponse.json({ error: "invalid_response" }, { status: 502 });
    return NextResponse.json({ access_identifier: body.access_identifier, code: body.code, expires_at: body.expires_at }, { status: 201, headers: { "Cache-Control": "no-store" } });
  } catch {
    return NextResponse.json({ error: "issuance_unknown" }, { status: 503 });
  }
}
