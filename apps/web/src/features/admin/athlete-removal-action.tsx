"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";

function isRemovalResult(value: unknown): value is { action: "archived" | "deleted"; reason: string } {
  return typeof value === "object" && value !== null && "action" in value && (value.action === "archived" || value.action === "deleted") && "reason" in value && typeof value.reason === "string";
}

export function AthleteRemovalAction({ athleteId, name, enrollment }: { athleteId: string; name: string; enrollment: string }) {
  const router = useRouter();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");

  async function removeAthlete() {
    const confirmed = window.confirm(
      `Excluir o cadastro de ${name} (matrícula ${enrollment})? A exclusão definitiva só ocorre se a conta nunca foi ativada e não houver vínculos, tentativas de ativação ou histórico. Nos demais casos, o cadastro será arquivado: acesso da organização encerrado e dados, vínculos e histórico preservados.`,
    );
    if (!confirmed) return;

    setSaving(true);
    setError("");
    setMessage("");
    try {
      const response = await fetch(`/api/admin/athletes/${encodeURIComponent(athleteId)}`, { method: "DELETE" });
      const payload: unknown = await response.json();
      if (response.status === 409 && typeof payload === "object" && payload !== null && "error" in payload && typeof payload.error === "object" && payload.error !== null && "code" in payload.error && payload.error.code === "financial_history_blocks_removal") {
        setError("Este atleta possui registros financeiros. A exclusão e o arquivamento estão bloqueados até que a política de desligamento seja definida.");
        return;
      }
      if (!response.ok || !isRemovalResult(payload)) {
        throw new Error("removal not confirmed");
      }
      setMessage(payload.action === "archived"
        ? "Atleta arquivado pela API. O acesso à organização foi encerrado; identidade, matrícula, vínculos e histórico foram preservados."
        : "Cadastro pendente excluído pela API. Foram removidos apenas o convite ainda não utilizado e o perfil sem identidade, vínculos ou histórico.");
      router.refresh();
    } catch {
      setError("Não foi possível confirmar a remoção. Nenhum sucesso foi presumido; atualize a lista e tente novamente.");
    } finally {
      setSaving(false);
    }
  }

  return <div className="product-actions">
    <button className="product-button product-button-secondary" type="button" onClick={() => void removeAthlete()} disabled={saving}>
      {saving ? "Processando…" : "Excluir / arquivar atleta"}
    </button>
    {error ? <p role="alert" className="product-error">{error}</p> : null}
    {message ? <p role="status" className="product-success">{message}</p> : null}
  </div>;
}
