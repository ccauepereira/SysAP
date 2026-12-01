"use client";

import { useEffect, useState, type FormEvent } from "react";
import { evaluationAttributes, evaluationClassLabel, evaluationClassRange, isEvaluation, isEvaluationSummary, parseEvaluationGrade, type Evaluation, type EvaluationSummary } from "./evaluation-model";
import styles from "./evaluation-panel.module.css";

type Group = { id: string; name: string; status: string };
type Athlete = { athlete_id: string; name: string; enrollment_number: string };
type Session = { session_id: string; session_date: string; starts_at: string; status: string; is_extraordinary: boolean };

function items(value: unknown): unknown[] {
  if (typeof value !== "object" || value === null || !("items" in value) || !Array.isArray(value.items)) throw new Error("invalid response");
  return value.items;
}
function isGroup(value: unknown): value is Group {
  return typeof value === "object" && value !== null && "id" in value && typeof value.id === "string" && "name" in value && typeof value.name === "string" && "status" in value && typeof value.status === "string";
}
function isAthlete(value: unknown): value is Athlete {
  return typeof value === "object" && value !== null && "athlete_id" in value && typeof value.athlete_id === "string" && "name" in value && typeof value.name === "string" && "enrollment_number" in value && typeof value.enrollment_number === "string";
}
function isSession(value: unknown): value is Session {
  return typeof value === "object" && value !== null && "session_id" in value && typeof value.session_id === "string" && "session_date" in value && typeof value.session_date === "string" && "starts_at" in value && typeof value.starts_at === "string" && "status" in value && typeof value.status === "string" && "is_extraordinary" in value && typeof value.is_extraordinary === "boolean";
}
async function readItems<T>(url: string, check: (value: unknown) => value is T): Promise<T[]> {
  const response = await fetch(url, { cache: "no-store" });
  if (!response.ok) throw new Error("request failed");
  const data = items(await response.json());
  if (!data.every(check)) throw new Error("invalid response");
  return data;
}

function EvaluationResult({ value }: { value: Evaluation }) {
  return <section className="product-card" aria-label="Resultado da avaliação">
    <h2>Resultado</h2>
    <p>Média: {value.average === null ? "Sem avaliação" : value.average.toFixed(1).replace(".", ",")}</p>
    <p>Classificação: <EvaluationBand classification={value.classification} /></p>
    <ol>{evaluationAttributes.map((name, index) => <li key={name}>{name}: {value.grades[index] === null ? "Não avaliado" : value.grades[index]!.toFixed(1).replace(".", ",")}</li>)}</ol>
    <p>Feedback: {value.feedback || "Não informado"}</p>
    <p>Código da avaliação: <span className="product-mono">{value.id}</span></p>
  </section>;
}

function EvaluationBand({ classification }: { classification: Evaluation["classification"] }) {
  if (classification === null) return <>Sem avaliação</>;
  return <span className={`${styles.band} ${styles[classification]}`}>{evaluationClassLabel[classification]} · {evaluationClassRange[classification]}</span>;
}

export function EvaluationPanel({ audience }: { audience: "owner" | "athlete" }) {
  const owner = audience === "owner";
  const [groups, setGroups] = useState<Group[]>([]);
  const [group, setGroup] = useState("");
  const [date, setDate] = useState("");
  const [sessions, setSessions] = useState<Session[]>([]);
  const [athletes, setAthletes] = useState<Athlete[]>([]);
  const [occurrence, setOccurrence] = useState("");
  const [athlete, setAthlete] = useState("");
  const [evaluationId, setEvaluationId] = useState("");
  const [value, setValue] = useState<Evaluation | null>(null);
  const [grades, setGrades] = useState<string[]>(() => evaluationAttributes.map(() => ""));
  const [feedback, setFeedback] = useState("");
  const [busy, setBusy] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const [summaries, setSummaries] = useState<EvaluationSummary[]>([]);
  const [listLoading, setListLoading] = useState(!owner);
  const [listError, setListError] = useState("");
  const [hasMore, setHasMore] = useState(false);

  useEffect(() => {
    if (!owner) return;
    let active = true;
    readItems("/api/admin/training-groups", isGroup).then((data) => {
      if (active) setGroups(data.filter((g) => g.status === "active"));
    }).catch(() => { if (active) setError("Não foi possível carregar as turmas."); });
    return () => { active = false; };
  }, [owner]);

  useEffect(() => {
    if (owner) return;
    const controller = new AbortController();
    fetch("/api/athlete/evaluations", { cache: "no-store", signal: controller.signal })
      .then(async (response) => {
        if (!response.ok) throw new Error("request failed");
        const data: unknown = await response.json();
        if (typeof data !== "object" || data === null || !("items" in data) || !Array.isArray(data.items) || !data.items.every(isEvaluationSummary) || !("has_more" in data) || typeof data.has_more !== "boolean" || (data.has_more && data.items.length === 0)) throw new Error("invalid response");
        if (!controller.signal.aborted) { setSummaries(data.items); setHasMore(data.has_more); }
      })
      .catch(() => { if (!controller.signal.aborted) setListError("Não foi possível carregar suas avaliações."); })
      .finally(() => { if (!controller.signal.aborted) setListLoading(false); });
    return () => controller.abort();
  }, [owner]);

  async function loadMore() {
    setListLoading(true); setListError("");
    try {
      const response = await fetch(`/api/athlete/evaluations?offset=${summaries.length}`, { cache: "no-store" });
      const data: unknown = await response.json();
      if (!response.ok || typeof data !== "object" || data === null || !("items" in data) || !Array.isArray(data.items) || !data.items.every(isEvaluationSummary) || !("has_more" in data) || typeof data.has_more !== "boolean" || (data.has_more && data.items.length === 0)) throw new Error("invalid response");
      const more: EvaluationSummary[] = data.items;
      setSummaries((previous) => [...previous, ...more]); setHasMore(data.has_more);
    } catch { setListError("Não foi possível carregar mais avaliações. Tente novamente."); }
    finally { setListLoading(false); }
  }

  async function loadOptions(event: FormEvent) {
    event.preventDefault();
    setBusy(true); setError(""); setMessage(""); setSessions([]); setAthletes([]); setOccurrence(""); setAthlete("");
    try {
      const query = new URLSearchParams({ from: date, to: date, training_group_id: group });
      const [foundSessions, foundAthletes] = await Promise.all([
        readItems(`/api/admin/training-sessions?${query}`, isSession),
        readItems(`/api/admin/training-groups/${encodeURIComponent(group)}/athletes`, isAthlete),
      ]);
      setSessions(foundSessions.filter((s) => s.status === "confirmed"));
      setAthletes(foundAthletes);
    } catch { setError("Não foi possível carregar os treinos e atletas. Tente novamente."); }
    finally { setBusy(false); }
  }

  async function loadEvaluation(selectedId: string) {
    setBusy(true); setError(""); setMessage("");
    try {
      const response = await fetch(`/api/${owner ? "admin" : "athlete"}/evaluations/${encodeURIComponent(selectedId)}`, { cache: "no-store" });
      const payload: unknown = await response.json();
      if (!response.ok || !isEvaluation(payload) || payload.id !== selectedId) throw new Error("not found");
      setValue(payload); setGrades(payload.grades.map((n) => n === null ? "" : n.toFixed(1).replace(".", ",")));
      setFeedback(payload.feedback); setConflict(false);
    } catch { setValue(null); setError("Não foi possível consultar a avaliação. Verifique o código e seu acesso."); }
    finally { setBusy(false); }
  }

  async function save(event: FormEvent) {
    event.preventDefault();
    if (busy || conflict) return;
    const parsed = grades.map(parseEvaluationGrade);
    if (parsed.some((grade) => grade === undefined)) { setError("Use notas de 0 a 10 com até uma casa decimal, ou deixe em branco."); return; }
    setBusy(true); setError(""); setMessage("");
    const editing = value !== null;
    const path = editing ? `/api/admin/evaluations/${encodeURIComponent(value.id)}` : "/api/admin/evaluations";
    const body = editing ? { version: value.version, grades: parsed, feedback } : { occurrence_id: occurrence, athlete_id: athlete, grades: parsed, feedback };
    try {
      const response = await fetch(path, { method: editing ? "PUT" : "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
      if (response.status === 409) {
        if (editing) setConflict(true);
        setError(editing ? "A avaliação foi alterada. Suas alterações estão no formulário; copie o que precisar antes de consultar novamente, pois a consulta substituirá os campos." : "Já existe uma avaliação para este atleta e treino.");
        return;
      }
      if (response.status === 422) { setError("Não foi possível confirmar o treino ou o vínculo do atleta na data."); return; }
      if (response.status === 403 || response.status === 401) { setError("Acesso negado. Confirme sua sessão e o MFA administrativo."); return; }
      const payload: unknown = await response.json();
      if (!response.ok || !isEvaluation(payload) || (editing && payload.id !== value.id)) throw new Error("unconfirmed");
      setValue(payload); setEvaluationId(payload.id); setGrades(payload.grades.map((n) => n === null ? "" : n.toFixed(1).replace(".", ","))); setFeedback(payload.feedback); setConflict(false);
      setMessage("Avaliação salva. Guarde o código para consultá-la novamente.");
    } catch { setError("Não foi possível confirmar o salvamento. Consulte a avaliação antes de tentar novamente."); }
    finally { setBusy(false); }
  }

  function newEvaluation() { setValue(null); setGrades(evaluationAttributes.map(() => "")); setFeedback(""); setConflict(false); setError(""); setMessage(""); }

  return <div className="product-page">
    <header className="product-header"><h1>Avaliações</h1><p>Notas e feedback individuais.</p></header>
    <p>Esta avaliação é subjetiva e reflete a percepção de quem avaliou. Não é um diagnóstico médico nem uma previsão de lesão.</p>
    {owner && <p>A consulta é feita pelo código da avaliação.</p>}
    {error && <p className="product-error" role="alert">{error}</p>}
    {message && <p className="product-success" role="status">{message}</p>}
    {owner && <form className="product-card" onSubmit={(event) => { event.preventDefault(); void loadEvaluation(evaluationId.trim()); }}>
      <label>Código da avaliação<input value={evaluationId} disabled={busy} onChange={(event) => setEvaluationId(event.target.value)} required /></label>{" "}
      <button className="product-button product-button-secondary" disabled={busy}>Consultar</button>
    </form>}
    {!owner && <section className="product-card" aria-labelledby="evaluation-list-heading">
      <h2 id="evaluation-list-heading">Minhas avaliações</h2>
      {listError && <p role="alert">{listError}</p>}
      {listLoading && <p role="status">Carregando avaliações…</p>}
      {!listLoading && !listError && summaries.length === 0 && <p>Nenhuma avaliação encontrada.</p>}
      {summaries.length > 0 && <ul>{summaries.map((item) => <li key={item.id}>
        {item.session_date.split("-").reverse().join("/")} · {item.training_group_name} · Média: {item.average === null ? "Sem avaliação" : item.average.toFixed(1).replace(".", ",")}{" "}
        <EvaluationBand classification={item.classification} />{" "}
        <button type="button" className="product-button product-button-secondary" disabled={busy} onClick={() => void loadEvaluation(item.id)} aria-label={`Ver avaliação de ${item.training_group_name} em ${item.session_date.split("-").reverse().join("/")}`}>Ver avaliação</button>
      </li>)}</ul>}
      {hasMore && <button type="button" className="product-button product-button-secondary" disabled={listLoading} onClick={() => void loadMore()}>Carregar mais</button>}
      {listError && summaries.length === 0 && <button type="button" className="product-button product-button-secondary" disabled={listLoading} onClick={() => void loadMore()}>Tentar novamente</button>}
    </section>}
    {value && <EvaluationResult value={value} />}
    {owner && <>
      {value && <button type="button" className="product-button product-button-secondary" onClick={newEvaluation} disabled={busy}>Nova avaliação</button>}
      {!value && <form className="product-card" onSubmit={loadOptions}>
        <h2>Selecionar treino e atleta</h2>
        <p>A lista mostra atletas atualmente ativos na turma. O vínculo na data será verificado ao salvar.</p>
        <label>Turma<select required value={group} disabled={busy} onChange={(event) => { setGroup(event.target.value); setSessions([]); setAthletes([]); setOccurrence(""); setAthlete(""); }}><option value="">Selecione</option>{groups.map((g) => <option key={g.id} value={g.id}>{g.name}</option>)}</select></label>{" "}
        <label>Data do treino<input required type="date" value={date} disabled={busy} onChange={(event) => { setDate(event.target.value); setSessions([]); setAthletes([]); setOccurrence(""); setAthlete(""); }} /></label>{" "}
        <button className="product-button product-button-secondary" disabled={busy || !group || !date}>Buscar treino e atletas</button>
      </form>}
      <form className="product-card" onSubmit={save}>
        <h2>{value ? "Corrigir avaliação" : "Registrar avaliação"}</h2>
        {!value && <><label>Treino<select required value={occurrence} disabled={busy} onChange={(event) => setOccurrence(event.target.value)}><option value="">Selecione</option>{sessions.map((s) => <option key={s.session_id} value={s.session_id}>{s.session_date} às {s.starts_at} · {s.is_extraordinary ? "Extraordinário" : "Recorrente"}</option>)}</select></label>{" "}<label>Atleta<select required value={athlete} disabled={busy} onChange={(event) => setAthlete(event.target.value)}><option value="">Selecione</option>{athletes.map((a) => <option key={a.athlete_id} value={a.athlete_id}>{a.name} · {a.enrollment_number}</option>)}</select></label></>}
        <p>Deixe uma nota em branco quando não tiver sido avaliada. Zero é uma nota válida.</p>
        {evaluationAttributes.map((name, index) => <label key={name}>{name}<input inputMode="decimal" value={grades[index] ?? ""} disabled={busy} onChange={(event) => setGrades((previous) => previous.map((v, i) => i === index ? event.target.value : v))} /></label>)}
        <label>Feedback<textarea value={feedback} maxLength={4000} disabled={busy} onChange={(event) => setFeedback(event.target.value)} /></label>
        <button className="product-button product-button-primary" disabled={busy || conflict || (!value && (!occurrence || !athlete))}>{busy ? "Salvando…" : value ? "Salvar correção" : "Salvar avaliação"}</button>
      </form>
    </>}
  </div>;
}
