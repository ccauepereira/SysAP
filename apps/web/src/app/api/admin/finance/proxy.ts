import { NextResponse } from "next/server";
import { getAccessToken } from "@/lib/auth/cookies";
import { validateOrigin } from "@/lib/auth/csrf";
import { getSession } from "@/lib/auth/session";
import { isFinanceCharge, uuidPattern } from "@/features/admin/finance-model";

type Action = "settings" | "charges" | "payment";

function fail(error: string, status: number) {
  return NextResponse.json({ error }, { status, headers: { "Cache-Control": "no-store" } });
}

export async function financeProxy(request: Request, action: Action, id: string) {
  if (request.method !== "GET" && !validateOrigin(request)) return fail("forbidden", 403);
  const session = await getSession();
  if (session.status === "error") return fail("service_unavailable", 503);
  if (session.status !== "authenticated") return fail("authentication_required", 401);
  if (session.user.role !== "owner") return fail("access_denied", 403);
  const token = await getAccessToken();
  if (!token) return fail("authentication_required", 401);
  if (!uuidPattern.test(id) || !uuidPattern.test(session.user.organizationId)) return fail("invalid_request", 400);

  let body: unknown;
  if (request.method !== "GET") {
    try { body = await request.json(); } catch { return fail("invalid_request", 400); }
    if (typeof body !== "object" || body === null || Array.isArray(body)) return fail("invalid_request", 400);
    const data = body as Record<string, unknown>;
    const keys = Object.keys(data).sort().join(",");
    if (action === "settings" && (keys !== "amount_cents,due_day" || typeof data.amount_cents !== "number" || !Number.isSafeInteger(data.amount_cents) || data.amount_cents <= 0 || typeof data.due_day !== "number" || !Number.isInteger(data.due_day) || data.due_day < 1 || data.due_day > 28)) return fail("invalid_request", 400);
    if (action === "charges" && (keys !== "competence" || typeof data.competence !== "string" || !/^\d{4}-(0[1-9]|1[0-2])$/.test(data.competence))) return fail("invalid_request", 400);
    if (action === "payment" && (keys !== "amount_cents,confirmed,method,note,paid_on" || typeof data.amount_cents !== "number" || !Number.isSafeInteger(data.amount_cents) || data.amount_cents <= 0 || data.confirmed !== true || typeof data.paid_on !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(data.paid_on) || typeof data.method !== "string" || !data.method.trim() || [...data.method].length > 80 || typeof data.note !== "string" || [...data.note].length > 500)) return fail("invalid_request", 400);
  }
  const org = encodeURIComponent(session.user.organizationId);
  const path = action === "payment" ? `/v1/organizations/${org}/finance/charges/${encodeURIComponent(id)}/payment` : `/v1/organizations/${org}/athletes/${encodeURIComponent(id)}/finance/${action}`;
  try {
    const response = await fetch(`${process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080"}${path}`, {
      method: request.method,
      headers: { Authorization: `Bearer ${token}`, "X-Organization-ID": session.user.organizationId, ...(body === undefined ? {} : { "Content-Type": "application/json" }) },
      ...(body === undefined ? {} : { body: JSON.stringify(body) }), cache: "no-store",
    });
    if (!response.ok) {
      const payload: unknown = await response.json().catch(() => null);
      const detail = typeof payload === "object" && payload !== null && "error" in payload ? payload.error : null;
      const code = typeof detail === "object" && detail !== null && "code" in detail && typeof detail.code === "string" ? detail.code : "finance_failed";
      return fail(code, response.status);
    }
    if (action === "settings" || action === "payment") {
      if (response.status !== 204) return fail("invalid_response", 502);
      return new NextResponse(null, { status: 204, headers: { "Cache-Control": "no-store" } });
    }
    if ((request.method === "GET" && response.status !== 200) || (request.method === "POST" && response.status !== 201)) return fail("invalid_response", 502);
    const result: unknown = await response.json();
    if (request.method === "POST") {
      if (!isFinanceCharge(result) || result.athlete_id !== id || result.competence !== (body as { competence: string }).competence || result.status === "paid") return fail("invalid_response", 502);
    } else {
      if (typeof result !== "object" || result === null || !("items" in result) || !Array.isArray(result.items) || !result.items.every((item: unknown) => isFinanceCharge(item) && item.athlete_id === id)) return fail("invalid_response", 502);
    }
    return NextResponse.json(result, { status: response.status, headers: { "Cache-Control": "no-store" } });
  } catch { return fail("service_unavailable", 503); }
}
