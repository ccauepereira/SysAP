import { NextResponse } from "next/server";
import { getAccessToken } from "@/lib/auth/cookies";
import { getSession } from "@/lib/auth/session";

export async function GET() {
  const session = await getSession();
  if (session.status !== "authenticated" || session.user.role !== "guardian") return NextResponse.json({ error: "access_denied" }, { status: 403 });
  const token = await getAccessToken();
  if (!token) return NextResponse.json({ error: "authentication_required" }, { status: 401 });
  try {
    const response = await fetch(`${process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080"}/v1/me/guardian/athletes`, { headers: { Authorization: `Bearer ${token}`, "X-Organization-ID": session.user.organizationId }, cache: "no-store" });
    if (!response.ok) return NextResponse.json({ error: response.status === 403 ? "access_denied" : "service_unavailable" }, { status: response.status });
    const data: unknown = await response.json();
    return NextResponse.json(data, { headers: { "Cache-Control": "no-store" } });
  } catch { return NextResponse.json({ error: "service_unavailable" }, { status: 503 }); }
}
