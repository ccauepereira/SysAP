"use client";

import { useState } from "react";

export function GuardianActivationCode({ invitationId }: { invitationId: string }) {
  const [result, setResult] = useState<{ access_identifier: string; code: string; expires_at: string } | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  async function issue() {
    setLoading(true);
    setError("");
    setResult(null);
    try {
      const response = await fetch(`/api/admin/guardian-invitations/${invitationId}/manual-activation`, { method: "POST", cache: "no-store" });
      const body: unknown = await response.json();
      if (!response.ok || typeof body !== "object" || body === null || !("code" in body) || typeof body.code !== "string" || !/^\d{6}$/.test(body.code) || !("access_identifier" in body) || typeof body.access_identifier !== "string" || !/^\d{10}$/.test(body.access_identifier) || !("expires_at" in body) || typeof body.expires_at !== "string") {
        setError(response.status === 403 ? "A emissão exige permissão administrativa e MFA confirmado." : "Não foi possível confirmar a emissão. Atualize o cadastro antes de tentar novamente.");
        return;
      }
      setResult({ access_identifier: body.access_identifier, code: body.code, expires_at: body.expires_at });
    } catch {
      setError("Não foi possível confirmar a emissão. Verifique o estado antes de solicitar outro código.");
    } finally {
      setLoading(false);
    }
  }

  return <section aria-label="Ativação do responsável">
    {!result ? <button type="button" disabled={loading} onClick={issue}>{loading ? "Emitindo…" : "Gerar código presencial do responsável"}</button> : <div role="status">
      <p><strong>Identificador do responsável:</strong> {result.access_identifier}</p>
      <p><strong>Código temporário:</strong> <output>{result.code}</output></p>
      <p>Válido até {new Date(result.expires_at).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" })}. Entregue estes dados em particular; o código não será mostrado novamente.</p>
      <p>Ativação: <a href="/responsavel/ativar">/responsavel/ativar</a></p>
    </div>}
    {error ? <p role="alert">{error}</p> : null}
  </section>;
}
