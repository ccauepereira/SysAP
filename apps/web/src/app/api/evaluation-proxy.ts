import { NextRequest, NextResponse } from "next/server";
import { getAccessToken } from "@/lib/auth/cookies";
import { validateOrigin } from "@/lib/auth/csrf";
import { getSession } from "@/lib/auth/session";

const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

function result(body: unknown, status: number) {
  return NextResponse.json(body, { status, headers: { "Cache-Control": "no-store" } });
}

// Forward the original JSON bytes: parsing and re-serializing here could round
// an invalid high-precision number before the API validates it.
async function readBody(request: NextRequest): Promise<Uint8Array | null> {
  if (!request.body) return null;
  const reader = request.body.getReader();
  const chunks: Uint8Array[] = [];
  let size = 0;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      size += value.length;
      if (size > 20000) { await reader.cancel(); return null; }
      chunks.push(value);
    }
  } finally { reader.releaseLock(); }
  if (size === 0) return null;
  const body = new Uint8Array(size);
  let offset = 0;
  for (const chunk of chunks) { body.set(chunk, offset); offset += chunk.length; }
  return body;
}

export async function evaluationProxy(request: NextRequest, audience: "owner" | "athlete", evaluationId?: string) {
  const validMethod = audience === "athlete"
    ? request.method === "GET"
    : (request.method === "POST" && !evaluationId) || (["GET", "PUT"].includes(request.method) && !!evaluationId);
  if (!validMethod || (evaluationId && !uuid.test(evaluationId))) return result({ error: "invalid_request" }, 400);
  if (request.method !== "GET" && !validateOrigin(request)) return result({ error: "forbidden" }, 403);
  const session = await getSession();
  if (session.status !== "authenticated" || session.user.role !== audience) return result({ error: "access_denied" }, 403);
  const token = await getAccessToken();
  if (!token) return result({ error: "authentication_required" }, 401);
  let body: Uint8Array | null = null;
  if (request.method !== "GET") {
    try { body = await readBody(request); } catch { return result({ error: "invalid_request" }, 400); }
    if (!body) return result({ error: "invalid_request" }, 400);
  }
  const apiPath = audience === "owner"
    ? `/v1/organizations/${encodeURIComponent(session.user.organizationId)}/evaluations${evaluationId ? `/${encodeURIComponent(evaluationId)}` : ""}`
    : `/v1/me/athlete/evaluations${evaluationId ? `/${encodeURIComponent(evaluationId)}` : ""}`;
  const query = new URLSearchParams();
  if (audience === "athlete" && !evaluationId) {
    const keys = [...request.nextUrl.searchParams.keys()];
    if (keys.some((key) => key !== "offset") || keys.length > 1) return result({ error: "invalid_request" }, 400);
    const offset = request.nextUrl.searchParams.get("offset");
    if (offset !== null) {
      if (!/^(0|[1-9][0-9]{0,6})$/.test(offset) || Number(offset) > 1000000) return result({ error: "invalid_request" }, 400);
      query.set("offset", offset);
    }
  }
  try {
    const base = process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080";
    const response = await fetch(`${base}${apiPath}${query.size ? `?${query}` : ""}`, {
      method: request.method,
      headers: { Authorization: `Bearer ${token}`, "X-Organization-ID": session.user.organizationId, ...(body ? { "Content-Type": "application/json" } : {}) },
      ...(body ? { body: body.buffer as ArrayBuffer } : {}),
      cache: "no-store",
    });
    const payload: unknown = await response.json();
    return result(payload, response.status);
  } catch { return result({ error: "service_unavailable" }, 503); }
}
