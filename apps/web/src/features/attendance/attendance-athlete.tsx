"use client";

import { useEffect, useId, useState } from "react";
import { attendanceDate, attendanceStatusLabel, parseAttendanceDecisions, type AttendanceDecision } from "./attendance-model";

export function AttendanceAthlete() {
  const headingID = useId();
  const [items, setItems] = useState<AttendanceDecision[]>([]);
  const [state, setState] = useState<"loading" | "ready" | "error">("loading");
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    fetch("/api/athlete/attendance", { cache: "no-store", signal: controller.signal }).then(async (response) => {
      if (!response.ok) throw new Error("request failed");
      const records = parseAttendanceDecisions(await response.json());
      if (!controller.signal.aborted) { setItems(records); setState("ready"); }
    }).catch(() => { if (!controller.signal.aborted) setState("error"); });
    return () => controller.abort();
  }, [attempt]);
  return <section className="athlete-card" aria-labelledby={headingID}>
    <h2 id={headingID}>Minha frequência</h2>
    {state === "loading" && <p role="status">Carregando frequência…</p>}
    {state === "error" && <div role="alert"><p>Não foi possível carregar sua frequência.</p><button type="button" onClick={() => { setState("loading"); setAttempt((value) => value + 1); }}>Tentar novamente</button></div>}
    {state === "ready" && (items.length === 0 ? <p>Nenhuma frequência registrada até o momento.</p> : <ul>{items.map((item) => <li key={`${item.occurrence_id}:${item.athlete_profile_id}`}><time dateTime={item.original_start}>{attendanceDate(item.original_start)}</time> · {attendanceStatusLabel(item.status)}</li>)}</ul>)}
    <p>A lista mostra somente registros informados pela academia. Treinos sem registro não são considerados faltas.</p>
  </section>;
}
