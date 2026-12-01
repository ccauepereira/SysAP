"use client";

import { useRef, useState } from "react";
import { authStyles as styles } from "@/features/auth/auth-shell";

export function GuardianManualRecoveryCode({ guardianId, accessIdentifier }: { guardianId: string; accessIdentifier: string }) {
  const [confirmed, setConfirmed] = useState(false);
  const [result, setResult] = useState<{ code: string; expiresAt: string } | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const inFlight = useRef(false);

  async function issue() {
    if (!confirmed || inFlight.current) return;
    inFlight.current = true;
    setLoading(true);
    setError("");
    setResult(null);
    try {
      const response = await fetch(`/api/admin/guardians/${guardianId}/manual-recovery`, { method: "POST", cache: "no-store" });
      const body: unknown = await response.json();
      if (!response.ok || typeof body !== "object" || body === null || !("code" in body) || typeof body.code !== "string" || !/^\d{6}$/.test(body.code) || !("expires_at" in body) || typeof body.expires_at !== "string" || Number.isNaN(Date.parse(body.expires_at)) || !("enrollment_number" in body) || body.enrollment_number !== accessIdentifier) {
        setError(response.status === 403 ? "A emissão exige owner com MFA confirmado." : "Não foi possível confirmar a emissão. Confira o acesso e tente novamente.");
        return;
      }
      setResult({ code: body.code, expiresAt: body.expires_at });
    } catch {
      setError("A resposta não foi confirmada. Verifique o estado antes de solicitar outro código; uma nova emissão invalida a anterior.");
    } finally {
      inFlight.current = false;
      setLoading(false);
    }
  }

  return <section aria-label={`Recuperação presencial do responsável ${accessIdentifier}`}>
    <label>
      <input checked={confirmed} onChange={(event) => setConfirmed(event.currentTarget.checked)} type="checkbox" />
      Confirmei a identidade do responsável presencialmente.
    </label>
    <button className={styles.secondary} disabled={!confirmed || loading} onClick={issue} type="button">
      {loading ? "Emitindo…" : result ? "Emitir outro código" : "Emitir código de recuperação"}
    </button>
    {result ? <div role="status">
      <p><strong>Identificador:</strong> {accessIdentifier}</p>
      <p><strong>Código temporário:</strong> <output>{result.code}</output></p>
      <p>Válido até {new Date(result.expiresAt).toLocaleString("pt-BR", { timeZone: "America/Fortaleza", dateStyle: "short", timeStyle: "short" })}. Entregue em particular. A administração não vê nem define a senha.</p>
      <p>Uma nova emissão invalida este código.</p>
    </div> : null}
    {error ? <p role="alert">{error}</p> : null}
  </section>;
}
