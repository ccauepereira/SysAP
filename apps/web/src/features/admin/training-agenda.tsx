"use client";

import { useCallback, useEffect, useState, type FormEvent } from "react";
import { useRouter } from "next/navigation";
import { TrainingCalendarGrid, monthWindow, type CalendarEntry } from "@/features/product/calendar-grid";
import { AttendanceAdmin } from "@/features/attendance/attendance-admin";

type Group = { id: string; name: string; location: string; status: "active" | "archived"; schedule: { weekday: number; starts_at: string; ends_at: string }[] };
type Session = { session_id: string; training_group_id: string; training_group_name: string; session_date: string; starts_at: string; ends_at: string; location: string; status: "confirmed" | "changed" | "cancelled"; reason?: string; is_extraordinary: boolean; is_recurring: boolean };

function dateInFortaleza() {
  const parts = new Intl.DateTimeFormat("en-CA", { timeZone: "America/Fortaleza", year: "numeric", month: "2-digit", day: "2-digit" }).formatToParts(new Date());
  const values = Object.fromEntries(parts.filter((part) => part.type !== "literal").map(({ type, value }) => [type, value]));
  return `${values.year}-${values.month}-${values.day}`;
}
function monthInFortaleza() { return new Date(`${dateInFortaleza().slice(0, 7)}-01T12:00:00Z`); }
function dateLabel(value: string) {
  const [year, month, day] = value.split("-").map(Number);
  return new Intl.DateTimeFormat("pt-BR", { dateStyle: "full", timeZone: "UTC" }).format(new Date(Date.UTC(year ?? 2000, (month ?? 1) - 1, day ?? 1, 12)));
}
function parseGroups(value: unknown): Group[] {
  if (typeof value !== "object" || value === null || !("items" in value) || !Array.isArray(value.items)) throw new Error("invalid response");
  return value.items.filter((item): item is Group => typeof item === "object" && item !== null && "id" in item && typeof item.id === "string" && "name" in item && typeof item.name === "string" && "location" in item && typeof item.location === "string" && "status" in item && (item.status === "active" || item.status === "archived") && "schedule" in item && Array.isArray(item.schedule));
}
function parseSessions(value: unknown): Session[] {
  if (typeof value !== "object" || value === null || !("items" in value) || !Array.isArray(value.items)) throw new Error("invalid response");
  const items = value.items.filter((item): item is Session => typeof item === "object" && item !== null && "session_id" in item && typeof item.session_id === "string" && "training_group_id" in item && typeof item.training_group_id === "string" && "training_group_name" in item && typeof item.training_group_name === "string" && "session_date" in item && typeof item.session_date === "string" && "starts_at" in item && typeof item.starts_at === "string" && "ends_at" in item && typeof item.ends_at === "string" && "location" in item && typeof item.location === "string" && "status" in item && (item.status === "confirmed" || item.status === "changed" || item.status === "cancelled") && "is_extraordinary" in item && typeof item.is_extraordinary === "boolean" && "is_recurring" in item && typeof item.is_recurring === "boolean");
  if (items.length !== value.items.length) throw new Error("invalid response");
  return items;
}

export function TrainingAgenda({ canManage }: { canManage: boolean }) {
  const router = useRouter();
  const [groups, setGroups] = useState<Group[]>([]);
  const [items, setItems] = useState<Session[]>([]);
  const [selectedGroup, setSelectedGroup] = useState("");
  const [month, setMonth] = useState(monthInFortaleza);
  const [selectedDate, setSelectedDate] = useState(dateInFortaleza);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [notice, setNotice] = useState("");
  const range = monthWindow(month);

  const requestAgenda = useCallback(async () => {
    const query = new URLSearchParams({ from: range.from, to: range.to });
    if (selectedGroup) query.set("training_group_id", selectedGroup);
    const [groupsResponse, sessionsResponse] = await Promise.all([
      fetch("/api/admin/training-groups", { cache: "no-store" }),
      fetch(`/api/admin/training-sessions?${query}`, { cache: "no-store" }),
    ]);
    if (!groupsResponse.ok || !sessionsResponse.ok) throw new Error("request failed");
    return { groups: parseGroups(await groupsResponse.json()).filter((group) => group.status === "active"), sessions: parseSessions(await sessionsResponse.json()) };
  }, [range.from, range.to, selectedGroup]);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const result = await requestAgenda();
      setGroups(result.groups);
      setItems(result.sessions);
      setError("");
    } catch {
      setError("Não foi possível carregar a agenda. Tente novamente.");
    } finally {
      setLoading(false);
    }
  }, [requestAgenda]);

  useEffect(() => {
    let active = true;
    requestAgenda().then((result) => {
      if (active) { setGroups(result.groups); setItems(result.sessions); setError(""); }
    }).catch(() => {
      if (active) setError("Não foi possível carregar a agenda. Tente novamente.");
    }).finally(() => {
      if (active) setLoading(false);
    });
    return () => { active = false; };
  }, [requestAgenda]);

  async function submitCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!canManage || saving) return;
    const form = event.currentTarget;
    setSaving(true); setError(""); setNotice("");
    const data = new FormData(form);
    try {
      const response = await fetch("/api/admin/training-sessions", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ training_group_id: data.get("training_group_id"), session_date: data.get("session_date"), starts_at: data.get("starts_at"), ends_at: data.get("ends_at"), location: data.get("location"), status: "confirmed" }) });
      if (!response.ok) { setError(response.status === 409 ? "Já existe um treino extraordinário nesse horário." : "Não foi possível criar o treino. Confira os dados e sua autorização MFA."); return; }
      form.reset(); setNotice("Treino extraordinário criado e salvo."); await load(); router.refresh();
    } catch { setError("Falha de conexão. O resultado não foi confirmado; atualize a agenda antes de repetir."); }
    finally { setSaving(false); }
  }

  async function mutate(session: Session, form: HTMLFormElement, status: "changed" | "cancelled") {
    if (!canManage || saving) return;
    const verb = status === "cancelled" ? "cancelar" : "alterar";
    if (!window.confirm(`Confirma ${verb} somente esta ocorrência? A rotina semanal não será modificada.`)) return;
    setSaving(true); setError(""); setNotice("");
    const data = new FormData(form);
    const body = { training_group_id: session.training_group_id, session_date: session.session_date, starts_at: data.get("starts_at"), ends_at: data.get("ends_at"), location: data.get("location"), status, reason: data.get("reason") };
    const path = session.is_extraordinary ? `/api/admin/training-sessions/${encodeURIComponent(session.session_id)}` : `/api/admin/training-groups/${encodeURIComponent(session.training_group_id)}/sessions/${encodeURIComponent(session.session_date)}`;
    try {
      const response = await fetch(path, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
      if (!response.ok) { setError("Não foi possível registrar a alteração. Atualize a agenda antes de tentar novamente."); return; }
      setNotice(status === "cancelled" ? "Treino cancelado; o aviso foi registrado na área dos atletas vinculados." : "Alteração salva; o aviso foi registrado na área dos atletas vinculados.");
      await load(); router.refresh();
    } catch { setError("Falha de conexão. O resultado não foi confirmado; atualize a agenda antes de repetir."); }
    finally { setSaving(false); }
  }

  const calendarEntries: CalendarEntry[] = items.map((item) => ({ id: item.session_id, date: item.session_date, status: item.status, label: item.training_group_name }));
  const dayItems = items.filter((item) => item.session_date === selectedDate);
  return <div className="product-page">
    <header className="product-header"><h1>Treinos</h1><p>Calendário de ocorrências. Horários locais de Fortaleza; alterações preservam a rotina semanal.</p></header>
    {error && <p className="product-error" role="alert">{error}</p>}{notice && <p className="product-success" role="status">{notice}</p>}
    <section className="product-filters product-filters-two"><label>Filtrar por turma<select value={selectedGroup} onChange={(event) => { setLoading(true); setSelectedGroup(event.target.value); }}><option value="">Todas as turmas</option>{groups.map((group) => <option key={group.id} value={group.id}>{group.name}</option>)}</select></label><p className="calendar-period-note">Período exibido: {range.from} a {range.to}</p></section>
    <TrainingCalendarGrid month={month} selectedDate={selectedDate} entries={calendarEntries} onMonthChange={(value) => { setLoading(true); setMonth(value); setSelectedDate(`${value.getUTCFullYear()}-${String(value.getUTCMonth() + 1).padStart(2, "0")}-01`); }} onDateSelect={setSelectedDate} />
    {canManage && <details className="product-card"><summary>Adicionar treino extraordinário</summary><form key={selectedDate} className="product-filters product-filters-two" onSubmit={submitCreate}><label>Turma<select name="training_group_id" required>{groups.map((group) => <option key={group.id} value={group.id}>{group.name}</option>)}</select></label><label>Data<input name="session_date" type="date" defaultValue={selectedDate} required /></label><label>Início<input name="starts_at" type="time" required /></label><label>Término<input name="ends_at" type="time" required /></label><label>Local<input name="location" maxLength={200} /></label><button className="product-button product-button-primary" disabled={saving || groups.length === 0}>{saving ? "Salvando…" : "Criar treino"}</button></form></details>}
    <section aria-labelledby="selected-day-heading"><div className="product-heading-row"><h2 id="selected-day-heading">Treinos de {dateLabel(selectedDate)}</h2><span>{dayItems.length} {dayItems.length === 1 ? "ocorrência" : "ocorrências"}</span></div>
      {loading ? <div className="product-card" aria-live="polite">Carregando agenda…</div> : error ? null : dayItems.length === 0 ? <div className="product-card">Nenhum treino neste dia. As rotinas semanais e exceções são exibidas no calendário.</div> : <div className="product-list">{dayItems.map((item) => <article className="product-card" key={item.session_id}><div className="product-heading-row"><div><h3>{item.training_group_name}</h3><p>{item.starts_at}–{item.ends_at} · {item.location || "Local não informado"}</p></div><span className={`product-badge ${item.status === "cancelled" ? "product-badge-error" : item.status === "changed" ? "product-badge-warning" : "product-badge-success"}`}>{item.status === "cancelled" ? "Cancelado" : item.status === "changed" ? "Alterado" : "Confirmado"}</span></div>{item.is_extraordinary && <p>Treino extraordinário</p>}{item.reason && <p>{item.reason}</p>}{canManage && item.status !== "cancelled" && <details><summary>Alterar ou cancelar esta data</summary><form className="product-filters product-filters-two" onSubmit={(event) => { event.preventDefault(); void mutate(item, event.currentTarget, "changed"); }}><label>Início<input name="starts_at" type="time" defaultValue={item.starts_at} required /></label><label>Término<input name="ends_at" type="time" defaultValue={item.ends_at} required /></label><label>Local<input name="location" defaultValue={item.location} maxLength={200} /></label><label>Motivo da alteração/cancelamento<input name="reason" maxLength={300} required /></label><button className="product-button product-button-primary" disabled={saving}>Salvar alteração</button><button className="product-button product-button-secondary" disabled={saving} type="button" onClick={(event) => { const form = event.currentTarget.form; if (form) void mutate(item, form, "cancelled"); }}>Cancelar ocorrência</button></form></details>}</article>)}</div>}
      {canManage && !loading && !error && dayItems.map((item) => <AttendanceAdmin key={`attendance:${item.session_id}`} occurrence={item} />)}
    </section>
  </div>;
}
