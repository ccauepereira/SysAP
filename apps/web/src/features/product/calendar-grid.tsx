"use client";

import { CalendarDays, ChevronLeft, ChevronRight } from "lucide-react";

export type CalendarEntry = { id: string; date: string; status: "confirmed" | "changed" | "cancelled"; label: string };

function keyOf(date: Date) {
  return `${date.getUTCFullYear()}-${String(date.getUTCMonth() + 1).padStart(2, "0")}-${String(date.getUTCDate()).padStart(2, "0")}`;
}

export function monthWindow(month: Date) {
  const first = new Date(Date.UTC(month.getUTCFullYear(), month.getUTCMonth(), 1, 12));
  const start = new Date(first);
  start.setUTCDate(1 - first.getUTCDay());
  const end = new Date(start);
  end.setUTCDate(start.getUTCDate() + 41);
  return { from: keyOf(start), to: keyOf(end) };
}

export function TrainingCalendarGrid({ month, selectedDate, entries, onMonthChange, onDateSelect }: {
  month: Date;
  selectedDate: string;
  entries: readonly CalendarEntry[];
  onMonthChange: (month: Date) => void;
  onDateSelect: (date: string) => void;
}) {
  const window = monthWindow(month);
  const start = new Date(`${window.from}T12:00:00Z`);
  const days = Array.from({ length: 42 }, (_, index) => {
    const day = new Date(start);
    day.setUTCDate(start.getUTCDate() + index);
    return day;
  });
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "America/Fortaleza", year: "numeric", month: "2-digit", day: "2-digit" }).format(new Date());
  const grouped = new Map<string, CalendarEntry[]>();
  for (const entry of entries) grouped.set(entry.date, [...(grouped.get(entry.date) ?? []), entry]);
  const monthName = new Intl.DateTimeFormat("pt-BR", { month: "long", year: "numeric", timeZone: "UTC" }).format(new Date(Date.UTC(month.getUTCFullYear(), month.getUTCMonth(), 1, 12)));
  const changeMonth = (amount: number) => onMonthChange(new Date(Date.UTC(month.getUTCFullYear(), month.getUTCMonth() + amount, 1, 12)));

  return <section className="training-calendar" aria-label="Calendário mensal de treinos">
    <div className="training-calendar-toolbar">
      <h2><CalendarDays aria-hidden="true" size={20} /> {monthName}</h2>
      <div className="training-calendar-controls">
        <button className="product-button product-button-secondary" type="button" onClick={() => onMonthChange(new Date(`${today.slice(0, 7)}-01T12:00:00Z`))}>Hoje</button>
        <button className="product-button product-button-secondary" type="button" aria-label="Mês anterior" onClick={() => changeMonth(-1)}><ChevronLeft aria-hidden="true" /></button>
        <button className="product-button product-button-secondary" type="button" aria-label="Próximo mês" onClick={() => changeMonth(1)}><ChevronRight aria-hidden="true" /></button>
      </div>
    </div>
    <div className="training-calendar-grid" role="grid" aria-label={monthName}>
      {(["Dom", "Seg", "Ter", "Qua", "Qui", "Sex", "Sáb"] as const).map((day) => <span key={day} className="training-calendar-weekday" role="columnheader">{day}</span>)}
      {days.map((day) => {
        const date = keyOf(day);
        const dayEntries = grouped.get(date) ?? [];
        const selected = date === selectedDate;
        const inMonth = day.getUTCMonth() === month.getUTCMonth();
        const labels = dayEntries.map((entry) => `${entry.label}: ${entry.status === "cancelled" ? "cancelado" : entry.status === "changed" ? "alterado" : "confirmado"}`).join("; ");
        const accessibleDate = new Intl.DateTimeFormat("pt-BR", { dateStyle: "full", timeZone: "UTC" }).format(day);
        return <button key={date} type="button" role="gridcell" aria-selected={selected} aria-label={`${accessibleDate}${labels ? `, ${labels}` : ", sem treinos"}`} onClick={() => onDateSelect(date)} className={`training-calendar-day${selected ? " is-selected" : ""}${!inMonth ? " is-outside" : ""}${date === today ? " is-today" : ""}`}>
          <span>{day.getUTCDate()}</span>
          {dayEntries.length > 0 && <span className="training-calendar-events" aria-hidden="true">{dayEntries.slice(0, 3).map((entry) => <i key={entry.id} className={`event-${entry.status}`} />)}{dayEntries.length > 3 && <small>+{dayEntries.length - 3}</small>}</span>}
        </button>;
      })}
    </div>
    <p className="training-calendar-legend">Marcadores: <span>Confirmado</span> · <span>Alterado</span> · <span>Cancelado</span>. Selecione um dia para ver os detalhes.</p>
  </section>;
}
