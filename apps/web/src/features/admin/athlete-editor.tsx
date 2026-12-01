"use client";

import { useState, type FormEvent } from "react";
import { useRouter } from "next/navigation";
import type { TrainingGroupFormValue } from "./create-training-group-form";
import { GuardianManualRecoveryCode } from "./guardian-manual-recovery-code";

export type AthleteEditorValue = {
  athlete_id: string;
  name: string;
  enrollment_number: string;
  birth_date: string;
  locality: string;
  football_position: string;
  training_groups: { id: string; name: string }[];
  guardians: { link_id: string; profile_id: string; access_identifier: string; name: string; relationship_label: string; account_status: string; link_status: string; is_legal_guardian: boolean; has_financial_access: boolean; authorized_at: string; closed_at?: string }[];
};

export function AthleteEditor({ athlete, groups }: { athlete: AthleteEditorValue; groups: readonly TrainingGroupFormValue[] }) {
  const router = useRouter(); const [error, setError] = useState(""); const [success, setSuccess] = useState(""); const [loading, setLoading] = useState(false);
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault(); setError(""); setSuccess(""); setLoading(true);
    const data = new FormData(event.currentTarget);
    try {
      const currentGroupID = data.get("current_training_group_id");
      const destinationGroupID = data.get("training_group_id");
      const response = await fetch(`/api/admin/athletes/${encodeURIComponent(athlete.athlete_id)}`, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name: data.get("name"), birth_date: data.get("birth_date"), locality: data.get("locality"), football_position: data.get("football_position"), current_training_group_id: currentGroupID || "", training_group_id: destinationGroupID || "" }) });
      if (!response.ok) { setError(response.status === 403 ? "Ação não autorizada. Confirme o acesso administrativo e o MFA." : response.status === 404 ? "Atleta ou turma não encontrado na organização." : "Não foi possível salvar as alterações. Nenhum dado foi confirmado."); return; }
      const result: unknown = await response.json();
      if (typeof result !== "object" || result === null || !("enrollment_number" in result) || result.enrollment_number !== athlete.enrollment_number || !("athlete_id" in result) || result.athlete_id !== athlete.athlete_id) throw new Error("Resposta inválida");
      setSuccess("Cadastro atualizado. A matrícula foi preservada."); router.refresh();
    } catch { setError("Não foi possível confirmar a atualização. Recarregue antes de tentar novamente."); }
    finally { setLoading(false); }
  }
  return <form className="product-list" onSubmit={submit}>
    <label className="product-dialog-field">Nome completo<input name="name" defaultValue={athlete.name} maxLength={160} required /></label>
    <label className="product-dialog-field">Matrícula<input value={athlete.enrollment_number} readOnly aria-describedby="enrollment-help" /></label><p id="enrollment-help">A matrícula é permanente e não pode ser alterada nesta tela.</p>
    <label className="product-dialog-field">Data de nascimento<input type="date" name="birth_date" defaultValue={athlete.birth_date} /></label>
    <label className="product-dialog-field">Localidade<input name="locality" defaultValue={athlete.locality} maxLength={200} /></label>
    <label className="product-dialog-field">Posição<input name="football_position" defaultValue={athlete.football_position} /></label>
    <label className="product-dialog-field">Turma de origem<select name="current_training_group_id" defaultValue=""><option value="">Não transferir turma</option>{athlete.training_groups.map((group) => <option key={group.id} value={group.id}>{group.name}</option>)}</select></label>
    <label className="product-dialog-field">Turma de destino<select name="training_group_id" defaultValue=""><option value="">Selecione para transferir</option>{groups.map((group) => <option key={group.id} value={group.id}>{group.name}</option>)}</select></label>
    <p>Para transferir, escolha a turma de origem e a de destino. O vínculo anterior é encerrado e preservado no histórico; outros vínculos do atleta permanecem.</p>
    <fieldset><legend>Responsáveis vinculados</legend>{athlete.guardians.length ? <ul>{athlete.guardians.map((guardian) => <li key={guardian.link_id}>
      <strong>{guardian.name}</strong> · {guardian.relationship_label} · vínculo {guardian.link_status === "active" ? "ativo" : "encerrado"} · conta {guardian.account_status === "active" ? "ativa" : guardian.account_status === "pending_activation" ? "aguardando ativação" : guardian.account_status === "suspended" ? "suspensa" : "encerrada"}
      {guardian.is_legal_guardian ? " · responsável legal" : ""}{guardian.has_financial_access ? " · consulta financeira autorizada (quando disponível)" : ""}
      {guardian.closed_at ? <span> · encerrado em {new Date(guardian.closed_at).toLocaleDateString("pt-BR", { timeZone: "America/Fortaleza" })}</span> : null}
    </li>)}</ul> : <p>Nenhum responsável vinculado.</p>}
      {athlete.guardians.filter((guardian) => guardian.link_status === "active" && guardian.account_status === "active").map((guardian) => <div key={`${guardian.link_id}-recovery`}>
        <h3>Recuperação presencial · {guardian.name}</h3>
        <GuardianManualRecoveryCode guardianId={guardian.profile_id} accessIdentifier={guardian.access_identifier} />
      </div>)}
      <p>Vínculos são registrados com histórico. Alteração ou encerramento de responsáveis ainda requer fluxo administrativo próprio; não altere a data de nascimento de um menor se isso deixar o atleta sem responsável ativo.</p></fieldset>
    {error && <p role="alert" className="product-error">{error}</p>}{success && <p role="status" className="product-success">{success}</p>}
    <button className="product-button product-button-primary" disabled={loading} type="submit">{loading ? "Salvando…" : "Salvar cadastro"}</button>
  </form>;
}
