import Link from "next/link";
import { notFound, redirect } from "next/navigation";
import { AppShell } from "@/components/app-shell/app-shell";
import { Card } from "@/features/product/product-ui";
import { AthleteEditor, type AthleteEditorValue } from "@/features/admin/athlete-editor";
import { AthleteRemovalAction } from "@/features/admin/athlete-removal-action";
import { Finance } from "@/features/admin/finance";
import type { TrainingGroupFormValue } from "@/features/admin/create-training-group-form";
import { getAccessToken } from "@/lib/auth/cookies";
import { requireSession } from "@/lib/auth/session";

function parseAthlete(value: unknown): AthleteEditorValue | null {
  if (typeof value !== "object" || value === null) return null;
  if (!("athlete_id" in value) || typeof value.athlete_id !== "string" || !("name" in value) || typeof value.name !== "string" || !("enrollment_number" in value) || typeof value.enrollment_number !== "string" || !("birth_date" in value) || typeof value.birth_date !== "string" || !("locality" in value) || typeof value.locality !== "string" || !("football_position" in value) || typeof value.football_position !== "string" || !("training_groups" in value) || !Array.isArray(value.training_groups)) return null;
  const trainingGroups = value.training_groups.filter((group): group is { id: string; name: string } => typeof group === "object" && group !== null && "id" in group && typeof group.id === "string" && "name" in group && typeof group.name === "string");
  if (trainingGroups.length !== value.training_groups.length) return null;
  const rawGuardians = "guardians" in value && Array.isArray(value.guardians) ? value.guardians : [];
  const guardians = rawGuardians.filter((guardian): guardian is AthleteEditorValue["guardians"][number] =>
    typeof guardian === "object" && guardian !== null && "link_id" in guardian && typeof guardian.link_id === "string" &&
    "profile_id" in guardian && typeof guardian.profile_id === "string" && "name" in guardian && typeof guardian.name === "string" &&
    "access_identifier" in guardian && typeof guardian.access_identifier === "string" && /^\d{10}$/.test(guardian.access_identifier) &&
    "relationship_label" in guardian && typeof guardian.relationship_label === "string" && "account_status" in guardian && typeof guardian.account_status === "string" &&
    "link_status" in guardian && typeof guardian.link_status === "string" && "is_legal_guardian" in guardian && typeof guardian.is_legal_guardian === "boolean" &&
    "has_financial_access" in guardian && typeof guardian.has_financial_access === "boolean" && "authorized_at" in guardian && typeof guardian.authorized_at === "string" &&
    (! ("closed_at" in guardian) || typeof guardian.closed_at === "string"),
  );
  if (guardians.length !== rawGuardians.length) return null;
  return { athlete_id: value.athlete_id, name: value.name, enrollment_number: value.enrollment_number, birth_date: value.birth_date, locality: value.locality, football_position: value.football_position, training_groups: trainingGroups, guardians };
}

function parseGroups(value: unknown): TrainingGroupFormValue[] | null {
  if (typeof value !== "object" || value === null || !("items" in value) || !Array.isArray(value.items)) return null;
  const groups = value.items.filter((group): group is TrainingGroupFormValue => typeof group === "object" && group !== null && "id" in group && typeof group.id === "string" && "name" in group && typeof group.name === "string" && "location" in group && typeof group.location === "string" && "schedule" in group && Array.isArray(group.schedule) && group.schedule.every((slot: unknown) => typeof slot === "object" && slot !== null && "weekday" in slot && typeof slot.weekday === "number" && "starts_at" in slot && typeof slot.starts_at === "string" && "ends_at" in slot && typeof slot.ends_at === "string"));
  return groups.length === value.items.length ? groups : null;
}

export default async function EditAthletePage({ params }: { params: Promise<{ athleteId: string }> }) {
  const user = await requireSession(); if (user.role !== "owner") redirect("/atletas");
  const { athleteId } = await params; const token = await getAccessToken(); if (!token) redirect("/entrar/administrador");
  const apiUrl = process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080";
  const headers = { Authorization: `Bearer ${token}`, "X-Organization-ID": user.organizationId };
  let athlete: AthleteEditorValue | null = null; let groups: TrainingGroupFormValue[] | null = null;
  try {
    const [athleteResponse, groupsResponse] = await Promise.all([
      fetch(`${apiUrl}/v1/organizations/${encodeURIComponent(user.organizationId)}/athletes/${encodeURIComponent(athleteId)}`, { headers, cache: "no-store" }),
      fetch(`${apiUrl}/v1/organizations/${encodeURIComponent(user.organizationId)}/training-groups`, { headers, cache: "no-store" }),
    ]);
    if (athleteResponse.status === 404) notFound();
    if (athleteResponse.ok && groupsResponse.ok) {
      const athleteData: unknown = await athleteResponse.json(); const groupsData: unknown = await groupsResponse.json();
      if (typeof athleteData === "object" && athleteData !== null && typeof groupsData === "object" && groupsData !== null && "items" in groupsData && Array.isArray(groupsData.items)) {
        athlete = parseAthlete(athleteData);
        groups = parseGroups(groupsData);
      }
    }
  } catch { /* report a neutral availability error below */ }
  return <AppShell current="Atletas"><div className="product-page"><header className="product-header"><h1>Editar atleta</h1><p>Atualize somente os dados cadastrais permitidos e o vínculo atual.</p></header><Link className="product-button product-button-secondary" href="/atletas">Voltar para Atletas</Link><Card>{athlete && groups !== null ? <><AthleteEditor athlete={athlete} groups={groups} /><hr /><h2>Remover atleta</h2><p>A exclusão definitiva só está disponível sem identidade, vínculos ou histórico. Caso contrário, o acesso será encerrado e o cadastro arquivado para preservar os registros.</p><AthleteRemovalAction athleteId={athlete.athlete_id} name={athlete.name} enrollment={athlete.enrollment_number} /></> : <p role="alert">Não foi possível carregar o cadastro e as turmas. Confirme sua identidade em duas etapas e tente novamente.</p>}</Card>{athlete ? <Finance athleteId={athlete.athlete_id} name={athlete.name} /> : null}</div></AppShell>;
}
