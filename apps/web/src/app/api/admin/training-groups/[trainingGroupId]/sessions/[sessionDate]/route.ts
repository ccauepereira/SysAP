import { NextRequest, NextResponse } from "next/server";
import { getAccessToken } from "@/lib/auth/cookies";
import { validateOrigin } from "@/lib/auth/csrf";
import { getSession } from "@/lib/auth/session";

export async function PATCH(request: NextRequest, context: { params: Promise<{ trainingGroupId: string; sessionDate: string }> }) {
  if (!validateOrigin(request)) return NextResponse.json({ error: "forbidden" }, { status: 403 });
  const session = await getSession(); if (session.status !== "authenticated" || session.user.role !== "owner") return NextResponse.json({ error: "access_denied" }, { status: 403 });
  const token = await getAccessToken(); if (!token) return NextResponse.json({ error: "authentication_required" }, { status: 401 });
  const { trainingGroupId, sessionDate } = await context.params; let body: unknown;
  try { body = await request.json(); } catch { return NextResponse.json({ error: "invalid_request" }, { status: 400 }); }
  try {
    const apiUrl = process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080";
    const response = await fetch(`${apiUrl}/v1/organizations/${encodeURIComponent(session.user.organizationId)}/training-groups/${encodeURIComponent(trainingGroupId)}/sessions/${encodeURIComponent(sessionDate)}`, { method: "PATCH", headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json", "X-Organization-ID": session.user.organizationId }, body: JSON.stringify(body), cache: "no-store" });
    return NextResponse.json(await response.json(), { status: response.status, headers: { "Cache-Control": "no-store" } });
  } catch { return NextResponse.json({ error: "service_unavailable" }, { status: 503 }); }
}
