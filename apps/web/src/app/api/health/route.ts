import { NextResponse } from "next/server";

export const dynamic = "force-dynamic";

// Only fixed states and a public commit identifier leave the BFF. The Auth
// check is cached by Go and never sends a password or modifies an identity.
export async function GET() {
  const base = process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080";
  const commit = process.env.RENDER_GIT_COMMIT || "";
  const revision = /^[a-f0-9]{40}$/.test(commit) ? commit : null;
  async function ready(path: string, expected: string, service?: string) {
    try {
      const response = await fetch(`${base}${path}`, {
        cache: "no-store", redirect: "manual", signal: AbortSignal.timeout(5000),
      });
      if (!response.ok) { await response.body?.cancel(); return false; }
      const data: unknown = await response.json();
      if (!data || typeof data !== "object") return false;
      const result = data as Record<string, unknown>;
      return result.status === expected && (!service || result.service === service);
    } catch { return false; }
  }
  const [api, database, auth] = await Promise.all([
    ready("/healthz", "ok", "sysap-api"),
    ready("/readyz", "ready", "sysap-api"),
    ready("/internal/auth-readiness", "ready"),
  ]);
  const available = api && database && auth;
  return NextResponse.json({
    status: available ? "ready" : "unavailable", revision,
    api: api ? "ready" : "unavailable",
    database: database ? "ready" : "unavailable",
    auth: auth ? "ready" : "unavailable",
  }, { status: available ? 200 : 503, headers: { "Cache-Control": "no-store" } });
}
