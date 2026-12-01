import { NextRequest, NextResponse } from "next/server";
import { callActivation, safeActivationError } from "@/lib/api/activation";
import { validateOrigin } from "@/lib/auth/csrf";
import { clearGuardianActivationProofCookie, GUARDIAN_ACTIVATION_PROOF_COOKIE, setActivationProofCookie } from "@/lib/auth/cookies";

export async function POST(request: NextRequest) {
  if (!validateOrigin(request)) return NextResponse.json({ error: "forbidden" }, { status: 403 });
  try {
    await clearGuardianActivationProofCookie();
    const body: unknown = await request.json();
    if (typeof body !== "object" || body === null || !("access_identifier" in body) || typeof body.access_identifier !== "string" || !/^\d{10}$/.test(body.access_identifier) || !("code" in body) || typeof body.code !== "string" || !/^\d{6}$/.test(body.code)) return NextResponse.json({ error: "activation_failed" }, { status: 401 });
    const response = await callActivation("/v1/guardian-activation/verify", { access_identifier: body.access_identifier, code: body.code });
    if (!response.ok) return safeActivationError(response.status);
    const result: unknown = await response.json();
    if (typeof result !== "object" || result === null || !("activation_proof" in result) || typeof result.activation_proof !== "string" || !/^[0-9a-f]{48}$/.test(result.activation_proof)) return NextResponse.json({ error: "activation_failed" }, { status: 502 });
    await setActivationProofCookie(GUARDIAN_ACTIVATION_PROOF_COOKIE, result.activation_proof, "/api/guardian-activation");
    return NextResponse.json({ status: "verified" }, { headers: { "Cache-Control": "no-store" } });
  } catch { return NextResponse.json({ error: "service_unavailable" }, { status: 503 }); }
}
