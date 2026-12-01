import "server-only";
import { NextRequest, NextResponse } from "next/server";
import { getAccessToken } from "@/lib/auth/cookies";
import { validateOrigin } from "@/lib/auth/csrf";
import { getSession } from "@/lib/auth/session";

type AttendanceTarget = "admin" | "open" | "athlete";
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i;
const noStore = { "Cache-Control": "no-store" };

export async function attendanceProxy(request: NextRequest, target: AttendanceTarget) {
  const allowedMethod = target === "open" ? request.method === "POST" : target === "athlete" ? request.method === "GET" : ["GET", "POST"].includes(request.method);
  if (!allowedMethod) return NextResponse.json({ error: "invalid_request" }, { status: 405, headers: noStore });
  if (request.method !== "GET" && !validateOrigin(request)) return NextResponse.json({ error: "forbidden" }, { status: 403, headers: noStore });
  const session = await getSession();
  if (session.status !== "authenticated" || session.user.role !== (target === "athlete" ? "athlete" : "owner")) return NextResponse.json({ error: "access_denied" }, { status: 403, headers: noStore });
  const token = await getAccessToken();
  if (!token) return NextResponse.json({ error: "authentication_required" }, { status: 401, headers: noStore });

  let body: string | undefined;
  if (request.method === "POST") {
    try {
      const text = await request.text();
      if (text.length > 4096) throw new Error("body too large");
      const input: unknown = JSON.parse(text);
      if (typeof input !== "object" || input === null || Array.isArray(input)) throw new Error("invalid body");
      body = JSON.stringify(input);
    } catch { return NextResponse.json({ error: "invalid_request" }, { status: 400, headers: noStore }); }
  }
  const query = new URLSearchParams();
  if (target === "admin" && request.method === "GET") {
    const occurrence = request.nextUrl.searchParams.get("occurrence_id");
    if (occurrence) {
      if (!uuid.test(occurrence)) return NextResponse.json({ error: "invalid_request" }, { status: 400, headers: noStore });
      query.set("occurrence_id", occurrence);
    }
  }
  const organization = encodeURIComponent(session.user.organizationId);
  const path = target === "athlete" ? "/v1/me/athlete/attendance" : `/v1/organizations/${organization}/attendance${target === "open" ? "/open" : ""}`;
  try {
    const base = process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080";
    const response = await fetch(`${base}${path}${query.size ? `?${query}` : ""}`, {
      method: request.method,
      headers: { Authorization: `Bearer ${token}`, "X-Organization-ID": session.user.organizationId, ...(body ? { "Content-Type": "application/json" } : {}) },
      ...(body !== undefined ? { body } : {}),
      cache: "no-store",
    });
    const data: unknown = await response.json();
    return NextResponse.json(data, { status: response.status, headers: noStore });
  } catch {
    return NextResponse.json({ error: "service_unavailable" }, { status: 503, headers: noStore });
  }
}
