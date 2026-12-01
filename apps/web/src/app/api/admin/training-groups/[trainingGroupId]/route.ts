import { NextRequest, NextResponse } from "next/server";
import { getAccessToken } from "@/lib/auth/cookies";
import { validateOrigin } from "@/lib/auth/csrf";
import { getSession } from "@/lib/auth/session";

export async function PATCH(request: NextRequest, context: { params: Promise<{ trainingGroupId: string }> }) {
  if (!validateOrigin(request)) return NextResponse.json({ error: "forbidden" }, { status: 403 });
  const session = await getSession();
  if (session.status !== "authenticated" || session.user.role !== "owner") return NextResponse.json({ error: "access_denied" }, { status: 403 });
  const token = await getAccessToken();
  if (!token) return NextResponse.json({ error: "authentication_required" }, { status: 401 });
  const { trainingGroupId } = await context.params;
  let body: unknown;
  try { body = await request.json(); } catch { return NextResponse.json({ error: "invalid_request" }, { status: 400 }); }
  if (typeof body !== "object" || body === null || !("name" in body) || typeof body.name !== "string" || !("location" in body) || typeof body.location !== "string" || !("schedule" in body) || !Array.isArray(body.schedule)) return NextResponse.json({ error: "invalid_request" }, { status: 400 });
  try {
    const apiUrl = process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080";
    const response = await fetch(`${apiUrl}/v1/organizations/${encodeURIComponent(session.user.organizationId)}/training-groups/${encodeURIComponent(trainingGroupId)}`, { method: "PATCH", headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json", "X-Organization-ID": session.user.organizationId }, body: JSON.stringify(body), cache: "no-store" });
    const payload = await response.json().catch(() => null);
    return NextResponse.json(payload ?? { error: "invalid_response" }, { status: response.status, headers: { "Cache-Control": "no-store" } });
  } catch { return NextResponse.json({ error: "service_unavailable" }, { status: 503 }); }
}

export async function DELETE(request: NextRequest, context: { params: Promise<{ trainingGroupId: string }> }) {
  if (!validateOrigin(request)) return NextResponse.json({ error: "forbidden" }, { status: 403 });
  const session = await getSession();
  if (session.status !== "authenticated" || session.user.role !== "owner") return NextResponse.json({ error: "access_denied" }, { status: 403 });
  const token = await getAccessToken();
  if (!token) return NextResponse.json({ error: "authentication_required" }, { status: 401 });
  const { trainingGroupId } = await context.params;
  try {
    const apiUrl = process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080";
    const response = await fetch(`${apiUrl}/v1/organizations/${encodeURIComponent(session.user.organizationId)}/training-groups/${encodeURIComponent(trainingGroupId)}`, {
      method: "DELETE",
      headers: { Authorization: `Bearer ${token}`, "X-Organization-ID": session.user.organizationId },
      cache: "no-store",
    });
    const payload: unknown = await response.json().catch(() => null);
    if (response.ok && (typeof payload !== "object" || payload === null || !("action" in payload) || (payload.action !== "archived" && payload.action !== "deleted"))) {
      return NextResponse.json({ error: "invalid_response" }, { status: 502 });
    }
    return NextResponse.json(payload ?? { error: "invalid_response" }, { status: response.status, headers: { "Cache-Control": "no-store" } });
  } catch {
    return NextResponse.json({ error: "service_unavailable" }, { status: 503 });
  }
}
