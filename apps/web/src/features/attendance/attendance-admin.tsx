"use client";

import { useId, useState } from "react";
import { attendanceDate, attendanceStatusLabel, parseAttendanceOpen, parseAttendanceRoster, type AttendanceOccurrence, type AttendanceOpen, type AttendanceStatus } from "./attendance-model";

export function AttendanceAdmin({ occurrence }: { occurrence: AttendanceOccurrence }) {
  return <AttendanceForOccurrence key={`${occurrence.training_group_id}:${occurrence.session_id}:${occurrence.session_date}`} occurrence={occurrence} />;
}

function AttendanceForOccurrence({ occurrence }: { occurrence: AttendanceOccurrence }) {
  const headingID = useId();
  const [opened, setOpened] = useState<AttendanceOpen | null>(null);
  const [busy, setBusy] = useState(false);
  const [needsRefresh, setNeedsRefresh] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  async function open() {
    if (busy || occurrence.status === "cancelled") return;
    setBusy(true); setError(""); setNotice("");
    try {
      const response = await fetch("/api/admin/attendance/open", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ occurrence: occurrence.session_id, training_group_id: occurrence.training_group_id, session_date: occurrence.session_date }) });
      if (!response.ok) {
        setError(response.status === 409 ? "Não é possível abrir a chamada: o treino pode ser futuro, estar cancelado ou não ter horário original comprovado. Atualize a agenda e confira a ocorrência." : response.status === 403 ? "Acesso negado. Confira sua autorização e autenticação em duas etapas." : "Não foi possível abrir a chamada. Tente novamente.");
        return;
      }
      setOpened(parseAttendanceOpen(await response.json())); setNeedsRefresh(false);
    } catch { setError("Falha de conexão. A abertura não foi confirmada; você pode tentar novamente."); }
    finally { setBusy(false); }
  }

  async function refresh(): Promise<boolean> {
    if (!opened) return false;
    try {
      const response = await fetch(`/api/admin/attendance?occurrence_id=${encodeURIComponent(opened.occurrence_id)}`, { cache: "no-store" });
      if (!response.ok) throw new Error("request failed");
      const roster = parseAttendanceRoster(await response.json());
      setOpened((previous) => previous ? { ...previous, roster } : previous);
      setNeedsRefresh(false);
      return true;
    } catch {
      setNeedsRefresh(true);
      setError("Não foi possível atualizar a chamada. Atualize antes de tentar outra alteração.");
      return false;
    }
  }

  async function save(athleteID: string, status: AttendanceStatus, version: number | null) {
    if (!opened || busy || needsRefresh) return;
    setBusy(true); setError(""); setNotice("");
    try {
      const response = await fetch("/api/admin/attendance", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ occurrence: occurrence.session_id, training_group_id: occurrence.training_group_id, session_date: occurrence.session_date, athlete_profile_id: athleteID, status, expected_version: version ?? 0 }) });
      if (!response.ok) {
        setNeedsRefresh(true);
        setError(response.status === 409 ? "A chamada pode ter sido alterada ou o vínculo não está elegível. Atualize antes de tentar novamente." : "Não foi possível salvar. Atualize a chamada antes de tentar novamente.");
        return;
      }
      if (await refresh()) setNotice("Frequência salva.");
    } catch { setNeedsRefresh(true); setError("Falha de conexão. O resultado não foi confirmado; atualize a chamada antes de tentar novamente."); }
    finally { setBusy(false); }
  }

  return <section className="product-card" aria-labelledby={headingID}>
    <h2 id={headingID}>Chamada · {occurrence.training_group_name}</h2>
    <p>{occurrence.session_date.split("-").reverse().join("/")} · {occurrence.starts_at}</p>
    {occurrence.status === "cancelled" ? <p>Treino cancelado. Não há chamada.</p> : !opened && <><p>A abertura preserva o horário original e impede alterações desta ocorrência até que a política de histórico seja definida.</p><button className="product-button product-button-primary" type="button" onClick={open} disabled={busy}>{busy ? "Abrindo…" : "Abrir chamada"}</button></>}
    {error && <p className="product-error" role="alert">{error}</p>}
    {notice && <p className="product-success" role="status">{notice}</p>}
    {opened && <div>
      <p>Início original: {attendanceDate(opened.original_start)}. A lista inclui apenas vínculos comprovados nesse horário.</p>
      <button className="product-button product-button-secondary" type="button" disabled={busy} onClick={async () => { setBusy(true); setError(""); setNotice(""); await refresh(); setBusy(false); }}>Atualizar chamada</button>
      {opened.roster.length === 0 ? <p>Nenhum vínculo comprovado para esta ocorrência.</p> : <ul className="product-list">{opened.roster.map((entry) => <li className="product-card" key={entry.athlete_profile_id}>
        <h3>{entry.name}</h3><p>Situação: {attendanceStatusLabel(entry.status)}</p>
        <div role="group" aria-label={`Registrar frequência de ${entry.name}`}>
          {(["present", "absent", "excused"] as const).map((value) => <button className="product-button product-button-secondary" type="button" key={value} disabled={busy || needsRefresh || entry.status === value} onClick={() => void save(entry.athlete_profile_id, value, entry.version)}>{attendanceStatusLabel(value)}</button>)}
        </div>
      </li>)}</ul>}
    </div>}
  </section>;
}
