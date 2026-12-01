import { NextRequest, NextResponse } from "next/server";
import { callActivation } from "@/lib/api/activation";
import { validateOrigin } from "@/lib/auth/csrf";
import { clearGuardianActivationProofCookie, getActivationProofCookie, GUARDIAN_ACTIVATION_PROOF_COOKIE } from "@/lib/auth/cookies";

export async function POST(request: NextRequest) {
  if (!validateOrigin(request)) return NextResponse.json({ error: "forbidden" }, { status: 403 });
  try {
    const body: unknown = await request.json();
    if (typeof body !== "object" || body === null || !("password" in body) || typeof body.password !== "string" || !("password_confirmation" in body) || typeof body.password_confirmation !== "string" || body.password !== body.password_confirmation || body.password.length < 15) return NextResponse.json({ error: "validation_failed" }, { status: 422 });
    const proof = await getActivationProofCookie(GUARDIAN_ACTIVATION_PROOF_COOKIE);
    if (!proof) return NextResponse.json({ error: "activation_failed" }, { status: 401 });
    const response = await callActivation("/v1/guardian-activation/complete", { activation_proof: proof, password: body.password });
    if (response.status === 409) return NextResponse.json({ error: "identity_conflict" }, { status: 409 });
    if (response.status === 422) return NextResponse.json({ error: "password_policy_mismatch" }, { status: 422 });
    if (response.status === 401) return NextResponse.json({ error: "activation_failed" }, { status: 401 });
    if (!response.ok) return NextResponse.json({ error: "service_unavailable" }, { status: 503 });
    await clearGuardianActivationProofCookie();
    return new NextResponse(null, { status: 204, headers: { "Cache-Control": "no-store" } });
  } catch { return NextResponse.json({ error: "service_unavailable" }, { status: 503 }); }
}
