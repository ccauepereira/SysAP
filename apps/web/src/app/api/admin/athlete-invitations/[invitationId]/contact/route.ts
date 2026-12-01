import { NextRequest, NextResponse } from "next/server";
import { getAccessToken } from "@/lib/auth/cookies";
import { getSession } from "@/lib/auth/session";
import { validateOrigin } from "@/lib/auth/csrf";

const uuidPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i;

function normalizePhone(raw: string): string {
  const trimmed = raw.trim();
  if (/[^0-9\s\-().+]/.test(trimmed)) return "";
  const digits = trimmed.replace(/\D/g, "");
  if (digits.length < 8 || digits.length > 15) return "";
  if (trimmed.startsWith("+")) return `+${digits}`;
  if (digits.length === 10 || digits.length === 11) return `+55${digits}`;
  if ((digits.length === 12 || digits.length === 13) && digits.startsWith("55")) return `+${digits}`;
  return "";
}

export async function PATCH(request: NextRequest, context: { params: Promise<{ invitationId: string }> }) {
  if (!validateOrigin(request)) return NextResponse.json({ error: "forbidden" }, { status: 403 });
  const session = await getSession();
  if (session.status !== "authenticated" || session.user.role !== "owner") return NextResponse.json({ error: "access_denied" }, { status: 403 });
  const token = await getAccessToken();
  if (!token) return NextResponse.json({ error: "authentication_required" }, { status: 401 });
  const { invitationId } = await context.params;
  if (!uuidPattern.test(invitationId)) return NextResponse.json({ error: "resource_not_found" }, { status: 404 });

  try {
    const body: unknown = await request.json();
    if (typeof body !== "object" || body === null || !("email" in body) || !("phone_e164" in body)
      || typeof body.email !== "string" || typeof body.phone_e164 !== "string") {
      return NextResponse.json({ error: "validation_failed" }, { status: 422 });
    }
    const email = body.email.trim();
    const phone = normalizePhone(body.phone_e164);
    if (!email || !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email) || !phone) {
      return NextResponse.json({ error: "validation_failed" }, { status: 422 });
    }
    const apiUrl = process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080";
    const response = await fetch(`${apiUrl}/v1/athlete-invitations/${invitationId}/contact`, {
      method: "PATCH",
      headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json", "X-Organization-ID": session.user.organizationId },
      body: JSON.stringify({ email, phone_e164: phone }),
      cache: "no-store",
    });
    if (response.status === 204) return new NextResponse(null, { status: 204, headers: { "Cache-Control": "no-store" } });
    const status = response.status;
    return NextResponse.json({ error: status === 409 ? "contact_change_not_allowed" : status === 403 ? "access_denied" : status === 422 ? "validation_failed" : status === 404 ? "resource_not_found" : "contact_update_unavailable" }, { status });
  } catch {
    return NextResponse.json({ error: "contact_update_unavailable" }, { status: 503 });
  }
}
