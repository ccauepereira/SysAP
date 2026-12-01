import { NextRequest, NextResponse } from "next/server";
import { getAccessToken } from "@/lib/auth/cookies";
import { getSession } from "@/lib/auth/session";
import { validateOrigin } from "@/lib/auth/csrf";

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i;

export async function POST(request: NextRequest, context: { params: Promise<{ guardianId: string }> }) {
  if (!validateOrigin(request)) return NextResponse.json({ error: "forbidden" }, { status: 403 });
  const session = await getSession();
  if (session.status !== "authenticated" || session.user.role !== "owner") return NextResponse.json({ error: "access_denied" }, { status: 403 });
  const token = await getAccessToken();
  if (!token) return NextResponse.json({ error: "authentication_required" }, { status: 401 });
  const { guardianId } = await context.params;
  if (!UUID_PATTERN.test(guardianId)) return NextResponse.json({ error: "invalid_request" }, { status: 400 });

  try {
    const apiUrl = process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080";
    const response = await fetch(`${apiUrl}/v1/organizations/${encodeURIComponent(session.user.organizationId)}/guardians/${encodeURIComponent(guardianId)}/manual-recovery`, {
      method: "POST",
      headers: { Authorization: `Bearer ${token}`, "X-Organization-ID": session.user.organizationId },
      cache: "no-store",
    });
    if (!response.ok) return NextResponse.json({ error: "issuance_failed" }, { status: response.status });
    const body: unknown = await response.json();
    if (typeof body !== "object" || body === null || !("enrollment_number" in body) || typeof body.enrollment_number !== "string" || !/^\d{10}$/.test(body.enrollment_number) || !("code" in body) || typeof body.code !== "string" || !/^\d{6}$/.test(body.code) || !("expires_at" in body) || typeof body.expires_at !== "string" || Number.isNaN(Date.parse(body.expires_at))) {
      return NextResponse.json({ error: "invalid_response" }, { status: 502 });
    }
    return NextResponse.json({ enrollment_number: body.enrollment_number, code: body.code, expires_at: body.expires_at }, { status: 201, headers: { "Cache-Control": "no-store" } });
  } catch {
    return NextResponse.json({ error: "issuance_unknown" }, { status: 503 });
  }
}
