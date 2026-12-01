"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";

type Athlete = { athlete_id: string; name: string; enrollment_number: string };

export function TrainingGroupMembers({ groupId, groupName, archived = false, canDelete = false }: { groupId: string; groupName: string; archived?: boolean; canDelete?: boolean }) {
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [athletes, setAthletes] = useState<Athlete[]>([]);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");

  async function toggleRoster() {
    const nextOpen = !open;
    setOpen(nextOpen);
    setError("");
    if (!nextOpen) return;
    setLoading(true);
    try {
      const response = await fetch(`/api/admin/training-groups/${encodeURIComponent(groupId)}/athletes`, { cache: "no-store" });
      const payload: unknown = await response.json();
      if (!response.ok || typeof payload !== "object" || payload === null || !("items" in payload) || !Array.isArray(payload.items)) throw new Error("request failed");
      const parsed = payload.items.filter((item): item is Athlete => typeof item === "object" && item !== null && "athlete_id" in item && typeof item.athlete_id === "string" && "name" in item && typeof item.name === "string" && "enrollment_number" in item && typeof item.enrollment_number === "string");
      if (parsed.length !== payload.items.length) throw new Error("invalid response");
      setAthletes(parsed);
    } catch {
      setError("Não foi possível consultar os atletas desta turma. Tente novamente.");
    } finally {
      setLoading(false);
    }
  }

  async function removeGroup() {
    if (archived) return;
    const confirmation = `Excluir a turma “${groupName}”? Se estiver vazia e sem histórico, a API excluirá a turma e sua rotina semanal. Se houver atletas, treinos ou histórico, a API arquivará a turma e preservará esses registros; treinos passados não serão apagados.`;
    if (!window.confirm(confirmation)) return;
    setSaving(true);
    setError("");
    setMessage("");
    try {
      const response = await fetch(`/api/admin/training-groups/${encodeURIComponent(groupId)}`, { method: "DELETE" });
      const payload: unknown = await response.json();
      if (!response.ok || typeof payload !== "object" || payload === null || !("action" in payload) || (payload.action !== "archived" && payload.action !== "deleted")) throw new Error("request failed");
      setMessage(payload.action === "archived" ? "Turma arquivada. Ela não gerará treinos futuros nem aparecerá nas listas ativas; registros existentes foram preservados." : "Turma vazia excluída.");
      router.refresh();
    } catch {
      setError("Não foi possível retirar a turma. Atualize a lista antes de tentar novamente.");
    } finally {
      setSaving(false);
    }
  }

  return <div className="training-group-members">
    <div className="product-actions">
      <button className="product-button product-button-secondary" type="button" onClick={() => void toggleRoster()} aria-expanded={open}>{open ? "Fechar atletas" : "Ver atletas"}</button>
      {!archived && canDelete && <button className="product-button product-button-secondary" type="button" onClick={() => void removeGroup()} disabled={saving}>{saving ? "Processando…" : "Excluir turma"}</button>}
    </div>
    {error && <p role="alert" className="product-error">{error}</p>}
    {message && <p role="status" className="product-success">{message}</p>}
    {open && <section aria-label={`Atletas da turma ${groupName}`} className="product-card">
      <h3>Atletas vinculados</h3>
      {loading ? <p aria-live="polite">Carregando atletas…</p> : error ? null : athletes.length === 0 ? <p>Nenhum atleta ativo vinculado a esta turma.</p> : <ul>{athletes.map((athlete) => <li key={athlete.athlete_id}>{athlete.name} <span className="product-mono">· {athlete.enrollment_number}</span></li>)}</ul>}
    </section>}
    {archived && <p>Turma arquivada: preservada para histórico e fora da geração de treinos futuros.</p>}
  </div>;
}
