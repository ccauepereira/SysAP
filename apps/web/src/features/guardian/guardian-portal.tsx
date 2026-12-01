"use client";

import { useEffect, useState } from "react";
import { CalendarDays, MapPin, UsersRound } from "lucide-react";
import { LogoutButton } from "@/features/auth/logout-button";
import styles from "./guardian-portal.module.css";

type Group = { id: string; name: string; location: string; schedule: Array<{ weekday: number; starts_at: string; ends_at: string }> };
type LinkedAthlete = { athlete_id: string; name: string; enrollment_number: string; relationship: string; has_financial_access: boolean; training_groups: Group[] };
const weekdays = ["Domingo", "Segunda-feira", "Terça-feira", "Quarta-feira", "Quinta-feira", "Sexta-feira", "Sábado"];

export function GuardianPortal({ guardianName }: { guardianName: string }) {
  const [athletes, setAthletes] = useState<LinkedAthlete[]>([]);
  const [selected, setSelected] = useState("");
  const [state, setState] = useState<"loading" | "ready" | "empty" | "error">("loading");
  useEffect(() => {
    let active = true;
    fetch("/api/guardian/athletes", { cache: "no-store" }).then(async (response) => {
      if (!response.ok) throw new Error("unavailable");
      const data: unknown = await response.json();
      if (typeof data !== "object" || data === null || !("items" in data) || !Array.isArray(data.items)) throw new Error("invalid response");
      const parsed = data.items as LinkedAthlete[];
      if (active) { setAthletes(parsed); setSelected(parsed[0]?.athlete_id ?? ""); setState(parsed.length ? "ready" : "empty"); }
    }).catch(() => { if (active) setState("error"); });
    return () => { active = false; };
  }, []);

  const athlete = athletes.find((item) => item.athlete_id === selected);
  return <main className={styles.portal}>
    <header className={styles.header}><div><p className={styles.eyebrow}>ÁREA DA FAMÍLIA</p><h1>Olá, {guardianName.split(" ")[0]}.</h1><p>Consulte a rotina dos atletas vinculados à sua conta.</p></div><LogoutButton /></header>
    {state === "loading" ? <section className={styles.panel} aria-live="polite">Carregando atletas vinculados…</section> : null}
    {state === "error" ? <section className={styles.panel} role="alert"><h2>Não foi possível carregar os dados</h2><p>Tente atualizar a página. A conta não teve seus vínculos alterados.</p></section> : null}
    {state === "empty" ? <section className={styles.panel}><UsersRound aria-hidden="true" /><h2>Nenhum atleta vinculado</h2><p>Peça à administração da organização que confira sua autorização.</p></section> : null}
    {state === "ready" && athletes.length > 1 ? <div className={styles.selector}><label htmlFor="linked-athlete">Escolha o atleta</label><select id="linked-athlete" value={selected} onChange={(event) => setSelected(event.currentTarget.value)}>{athletes.map((item) => <option key={item.athlete_id} value={item.athlete_id}>{item.name}</option>)}</select></div> : null}
    {athlete ? <>
      <section className={styles.profile}><div><span>Atleta vinculado</span><h2>{athlete.name}</h2><p>Relação informada: {athlete.relationship}</p></div><div className={styles.enrollment}><span>Matrícula individual</span><strong>{athlete.enrollment_number}</strong></div></section>
      <section className={styles.section}><h2><CalendarDays aria-hidden="true" /> Minha turma e rotina</h2>
        {athlete.training_groups.length ? athlete.training_groups.map((group) => <article className={styles.group} key={group.id}><h3>{group.name}</h3><p><MapPin aria-hidden="true" /> {group.location || "Local ainda não informado"}</p>{group.schedule.length ? <ul>{group.schedule.map((item) => <li key={`${item.weekday}-${item.starts_at}`}>{weekdays[item.weekday] ?? "Dia não informado"} · {item.starts_at}–{item.ends_at}</li>)}</ul> : <p>Rotina semanal não cadastrada.</p>}</article>) : <p className={styles.panel}>Ainda não há turma ativa vinculada.</p>}
      </section>
      <section className={styles.unavailable}><h2>Agenda, frequência e avisos</h2><p>A consulta direta dessas informações para responsáveis ainda não está habilitada na API. Entre em contato com a administração; esta tela não usa dados demonstrativos.</p></section>
      {athlete.has_financial_access ? <section className={styles.unavailable}><h2>Informações financeiras autorizadas</h2><p>O vínculo permite consulta financeira, mas a API ainda não oferece leitura financeira para responsáveis. Nenhuma cobrança é exibida até existir essa autorização no backend.</p></section> : null}
    </> : null}
  </main>;
}
