"use client";

import { useRef, useState, type FormEvent } from "react";
import { useRouter } from "next/navigation";
import { authStyles as styles } from "@/features/auth/auth-shell";

export type TrainingGroupFormValue = {
  readonly id: string;
  readonly name: string;
  readonly location: string;
  readonly schedule: readonly { readonly weekday: number; readonly starts_at: string; readonly ends_at: string }[];
};

const weekdays = ["Domingo", "Segunda-feira", "Terça-feira", "Quarta-feira", "Quinta-feira", "Sexta-feira", "Sábado"];
type Slot = { enabled: boolean; startsAt: string; endsAt: string };
const emptySlots = (): Slot[] => weekdays.map(() => ({ enabled: false, startsAt: "18:00", endsAt: "19:00" }));

export function CreateTrainingGroupForm({ initialGroup, onSaved }: { initialGroup?: TrainingGroupFormValue; onSaved?: () => void }) {
  const router = useRouter();
  const [error, setError] = useState("");
  const [success, setSuccess] = useState("");
  const [loading, setLoading] = useState(false);
  const [slots, setSlots] = useState<Slot[]>(() => {
    const next = emptySlots();
    initialGroup?.schedule.forEach(({ weekday, starts_at, ends_at }) => { next[weekday] = { enabled: true, startsAt: starts_at.slice(0, 5), endsAt: ends_at.slice(0, 5) }; });
    return next;
  });
  const inFlight = useRef(false);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (inFlight.current) return;
    const form = event.currentTarget;
    const data = new FormData(form);
    const name = String(data.get("name") ?? "").trim();
    const location = String(data.get("location") ?? "").trim();
    const schedule = slots.flatMap((slot, weekday) => slot.enabled ? [{ weekday, starts_at: slot.startsAt, ends_at: slot.endsAt }] : []);
    setError(""); setSuccess("");
    if (!name || [...name].length > 120) { setError("Informe um nome com até 120 caracteres."); return; }
    if (schedule.length === 0 || schedule.some((item) => !item.starts_at || !item.ends_at || item.ends_at <= item.starts_at)) { setError("Selecione ao menos um dia e informe horários válidos, com término depois do início."); return; }
    inFlight.current = true; setLoading(true);
    try {
      const response = await fetch(initialGroup ? `/api/admin/training-groups/${encodeURIComponent(initialGroup.id)}` : "/api/admin/training-groups", {
        method: initialGroup ? "PATCH" : "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name, location, schedule }),
      });
      if (!response.ok) {
        setError(response.status === 409 ? "Já existe uma turma com esse nome." : response.status === 403 ? "Ação não autorizada. Confirme sua permissão e a verificação de identidade." : response.status === 422 ? "Confira os dias, horários e nome informados." : "Não foi possível confirmar a operação. Atualize a lista antes de tentar novamente.");
        return;
      }
      const result: unknown = await response.json();
      if (typeof result !== "object" || result === null || !("id" in result) || typeof result.id !== "string" || !("name" in result) || result.name !== name) throw new Error("invalid response");
      setSuccess(initialGroup ? "Rotina da turma atualizada." : "Turma criada com rotina semanal.");
      onSaved?.(); router.refresh();
    } catch { setError("Não foi possível confirmar a operação. Atualize a página antes de tentar novamente."); }
    finally { inFlight.current = false; setLoading(false); }
  }

  return <form className={styles.form} onSubmit={submit}>
    <div className={styles.field}><label className={styles.label} htmlFor="training-group-name">Nome da turma</label><input id="training-group-name" name="name" maxLength={120} defaultValue={initialGroup?.name} placeholder="Ex.: Sub-15 Manhã" required /></div>
    <div className={styles.field}><label className={styles.label} htmlFor="training-group-location">Local (opcional)</label><input id="training-group-location" name="location" maxLength={200} defaultValue={initialGroup?.location} placeholder="Ex.: Campo principal" /></div>
    <fieldset className="routine-fieldset"><legend>Rotina semanal</legend><p>Marque os dias e informe o horário de cada treino.</p>
      {weekdays.map((day, weekday) => { const slot = slots[weekday] ?? { enabled: false, startsAt: "18:00", endsAt: "19:00" }; return <div className="routine-row" key={day}>
        <label><input type="checkbox" checked={slot.enabled} onChange={(event) => setSlots((current) => current.map((item, index) => index === weekday ? { ...item, enabled: event.target.checked } : item))} />{day}</label>
        <label>Início<input aria-label={`${day}: início`} type="time" value={slot.startsAt} disabled={!slot.enabled} onChange={(event) => setSlots((current) => current.map((item, index) => index === weekday ? { ...item, startsAt: event.target.value } : item))} /></label>
        <label>Término<input aria-label={`${day}: término`} type="time" value={slot.endsAt} disabled={!slot.enabled} onChange={(event) => setSlots((current) => current.map((item, index) => index === weekday ? { ...item, endsAt: event.target.value } : item))} /></label>
      </div>; })}
    </fieldset>
    {error && <p className={styles.formError} role="alert">{error}</p>}{success && <p className={styles.success} role="status">{success}</p>}
    <button className={styles.secondary} disabled={loading} type="submit">{loading ? "Salvando…" : initialGroup ? "Salvar rotina" : "Criar turma"}</button>
  </form>;
}
