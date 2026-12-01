"use client";
import { useCallback, useEffect, useState } from "react";

type Notice = { id: string; training_group_id: string | null; title: string; body: string; status: "draft" | "published" | "archived" };
type Group = { id: string; name: string };
const empty = { title: "", body: "", training_group_id: "", status: "draft" as Notice["status"] };
function isNotice(value: unknown): value is Notice {
  if (typeof value !== "object" || value === null) return false;
  const n = value as Record<string, unknown>;
  return typeof n.id === "string" && (typeof n.training_group_id === "string" || n.training_group_id === null) && typeof n.title === "string" && typeof n.body === "string" && (n.status === "draft" || n.status === "published" || n.status === "archived");
}
export function GeneralNotices({ groups }: { groups: Group[] }) {
  const [items, setItems] = useState<Notice[]>([]);
  const [form, setForm] = useState(empty);
  const [editing, setEditing] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const load = useCallback(async () => {
    try {
      const response = await fetch("/api/admin/general-notices", { cache: "no-store" });
      const payload: unknown = await response.json();
      if (!response.ok || typeof payload !== "object" || payload === null || !("items" in payload) || !Array.isArray(payload.items) || !payload.items.every(isNotice)) throw new Error("invalid response");
      setItems(payload.items);
    } catch { setError("Não foi possível carregar os avisos. Tente novamente."); }
    finally { setLoading(false); }
  }, []);
  useEffect(() => { void Promise.resolve().then(load); }, [load]);
  async function save(status: Notice["status"]) {
    setSaving(true); setError(""); setMessage("");
    try {
      const response = await fetch(editing ? `/api/admin/general-notices/${encodeURIComponent(editing)}` : "/api/admin/general-notices", { method: editing ? "PUT" : "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ ...form, training_group_id: form.training_group_id || null, status }) });
      const result: unknown = await response.json();
      if (!response.ok || !isNotice(result) || result.status !== status || (editing !== null && result.id !== editing)) throw new Error("invalid response");
      setItems((previous) => [result, ...previous.filter((n) => n.id !== result.id)]); setEditing(null); setForm(empty);
      setMessage(status === "published" ? "Aviso publicado." : status === "archived" ? "Aviso arquivado." : "Rascunho salvo.");
    } catch { setError("Não foi possível salvar o aviso. Confira os dados e tente novamente."); }
    finally { setSaving(false); }
  }
  function edit(n: Notice) { setEditing(n.id); setForm({ title: n.title, body: n.body, training_group_id: n.training_group_id || "", status: n.status }); setError(""); setMessage(""); }
  return <section aria-label="Avisos gerais">
    <h2>Avisos gerais</h2><p>Visíveis apenas no painel. Para comunicar alterações de treino, use o fluxo de treinos.</p>
    <form onSubmit={(event) => { event.preventDefault(); void save(form.status); }}>
      <label>Título<input required maxLength={120} value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} /></label>
      <label>Mensagem<textarea required maxLength={4000} value={form.body} onChange={(e) => setForm({ ...form, body: e.target.value })} /></label>
      <label>Público<select value={form.training_group_id} onChange={(e) => setForm({ ...form, training_group_id: e.target.value })}><option value="">Toda a organização</option>{groups.map((group) => <option key={group.id} value={group.id}>{group.name}</option>)}</select></label>
      <button type="submit" disabled={saving}>{saving ? "Salvando…" : editing ? "Salvar alterações" : "Criar rascunho"}</button>
      {editing && form.status === "draft" && <button type="button" disabled={saving || !form.title.trim() || !form.body.trim()} onClick={() => void save("published")}>Publicar</button>}
      {editing && <button type="button" disabled={saving} onClick={() => { setEditing(null); setForm(empty); }}>Cancelar edição</button>}
      {editing && <button type="button" disabled={saving} onClick={() => void save("archived")}>Arquivar</button>}
    </form>
    {error && <p role="alert">{error}</p>}{message && <p role="status">{message}</p>}
    {loading ? <p>Carregando avisos…</p> : error && items.length === 0 ? <button type="button" onClick={() => { setLoading(true); setError(""); void load(); }}>Tentar novamente</button> : items.length === 0 ? <p>Nenhum aviso cadastrado.</p> : <ul>{items.map((n) => <li key={n.id}><strong>{n.title}</strong> — {n.status === "draft" ? "Rascunho" : n.status === "published" ? "Publicado" : "Arquivado"} {n.status !== "archived" && <button type="button" onClick={() => edit(n)}>Editar</button>}</li>)}</ul>}
  </section>;
}
