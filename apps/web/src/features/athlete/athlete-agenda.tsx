"use client";

import { useEffect, useState } from "react";
import { TrainingCalendarGrid, monthWindow, type CalendarEntry } from "@/features/product/calendar-grid";
import type { AthleteSession } from "./athlete-data";

function currentMonth() {
  const part = new Intl.DateTimeFormat("en-CA", { timeZone: "America/Fortaleza", year: "numeric", month: "2-digit" }).formatToParts(new Date());
  const values = Object.fromEntries(part.filter((item) => item.type !== "literal").map(({ type, value }) => [type, value]));
  return new Date(`${values.year}-${values.month}-01T12:00:00Z`);
}
function displayDate(value: string) {
  const [year, month, day] = value.split("-").map(Number);
  return new Intl.DateTimeFormat("pt-BR", { dateStyle: "full", timeZone: "UTC" }).format(new Date(Date.UTC(year ?? 2000, (month ?? 1) - 1, day ?? 1, 12)));
}
function parseSessions(value: unknown): AthleteSession[] | null {
  if (typeof value !== "object" || value === null || !("items" in value) || !Array.isArray(value.items)) return null;
  const result: AthleteSession[] = [];
  for (const item of value.items) {
    if (typeof item !== "object" || item === null || !("session_id" in item) || typeof item.session_id !== "string" || !("training_group_name" in item) || typeof item.training_group_name !== "string" || !("session_date" in item) || typeof item.session_date !== "string" || !("starts_at" in item) || typeof item.starts_at !== "string" || !("ends_at" in item) || typeof item.ends_at !== "string" || !("location" in item) || typeof item.location !== "string" || !("status" in item) || (item.status !== "confirmed" && item.status !== "changed" && item.status !== "cancelled") || !("is_extraordinary" in item) || typeof item.is_extraordinary !== "boolean") return null;
    result.push({ id: item.session_id, groupName: item.training_group_name, date: item.session_date, startsAt: item.starts_at, endsAt: item.ends_at, location: item.location, status: item.status, reason: "reason" in item && typeof item.reason === "string" ? item.reason : "", extraordinary: item.is_extraordinary });
  }
  return result;
}

export function AthleteAgenda({ initialSessions, initialStatus }: { initialSessions: AthleteSession[]; initialStatus: "ready" | "error" }) {
  const [month, setMonth] = useState(currentMonth);
  const [selectedDate, setSelectedDate] = useState(() => new Intl.DateTimeFormat("en-CA", { timeZone: "America/Fortaleza", year: "numeric", month: "2-digit", day: "2-digit" }).format(new Date()));
  const [sessions, setSessions] = useState(initialSessions);
  const [status, setStatus] = useState(initialStatus);
  const [loading, setLoading] = useState(true);
  const range = monthWindow(month);

  useEffect(() => {
    let active = true;
    fetch(`/api/athlete/training-sessions?from=${range.from}&to=${range.to}`, { cache: "no-store" }).then(async (response) => {
      if (!response.ok) throw new Error("request failed");
      const payload: unknown = await response.json();
      const parsed = parseSessions(payload);
      if (!parsed) throw new Error("invalid response");
      if (active) {
        setSessions(parsed);
        setStatus("ready");
      }
    }).catch(() => { if (active) setStatus("error"); }).finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, [range.from, range.to]);

  const entries: CalendarEntry[] = sessions.map((session) => ({ id: session.id, date: session.date, status: session.status, label: session.groupName }));
  const dayItems = sessions.filter((session) => session.date === selectedDate);
  return <div className="athlete-agenda">
    <TrainingCalendarGrid month={month} selectedDate={selectedDate} entries={entries} onMonthChange={(value) => { setLoading(true); setMonth(value); setSelectedDate(`${value.getUTCFullYear()}-${String(value.getUTCMonth() + 1).padStart(2, "0")}-01`); }} onDateSelect={setSelectedDate} />
    <h2>Treinos de {displayDate(selectedDate)}</h2>
    {loading ? <section className="athlete-notice" aria-live="polite"><p>Carregando agenda…</p></section> : status === "error" ? <section className="athlete-notice" role="alert"><h3>Agenda temporariamente indisponível</h3><p>Não foi possível consultar os treinos. Atualize a página para tentar novamente.</p></section> : dayItems.length === 0 ? <section className="athlete-notice"><h3>Nenhum treino neste dia</h3><p>Não há ocorrência prevista para a turma na data selecionada.</p></section> : <div className="athlete-session-list">{dayItems.map((session) => <article className="athlete-card athlete-session-card" key={session.id}><div className="athlete-session-head"><strong>{session.startsAt}–{session.endsAt}</strong><span className={`athlete-session-status athlete-session-${session.status}`}>{session.status === "cancelled" ? "Cancelado" : session.status === "changed" ? "Alterado" : "Confirmado"}</span></div><h3>{session.groupName}</h3><p>{session.location || "Local não informado"}</p>{session.extraordinary && <p>Treino extraordinário</p>}{session.reason && <p className="athlete-session-reason">{session.reason}</p>}</article>)}</div>}
  </div>;
}
