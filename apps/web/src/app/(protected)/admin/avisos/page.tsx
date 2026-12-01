import Link from "next/link";
import { redirect } from "next/navigation";
import { GeneralNotices } from "@/features/admin/general-notices";
import { getAccessToken } from "@/lib/auth/cookies";
import { requireSession } from "@/lib/auth/session";

type Group = { id: string; name: string };

function parseGroups(value: unknown): Group[] | null {
  if (typeof value !== "object" || value === null || !("items" in value) || !Array.isArray(value.items)) return null;
  const groups: Group[] = [];
  for (const item of value.items) {
    if (typeof item !== "object" || item === null || !("id" in item) || typeof item.id !== "string" || !("name" in item) || typeof item.name !== "string") return null;
    groups.push({ id: item.id, name: item.name });
  }
  return groups;
}

export default async function GeneralNoticesPage() {
  const user = await requireSession();
  if (user.role !== "owner") redirect(user.role === "athlete" ? "/atleta" : "/atletas");
  const token = await getAccessToken();
  let groups: Group[] | null = null;
  if (token) {
    try {
      const base = process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080";
      const response = await fetch(`${base}/v1/organizations/${encodeURIComponent(user.organizationId)}/training-groups`, {
        headers: { Authorization: `Bearer ${token}`, "X-Organization-ID": user.organizationId }, cache: "no-store",
      });
      if (response.ok) groups = parseGroups(await response.json());
    } catch { /* The form remains unavailable if its audience cannot be loaded. */ }
  }
  return <div className="product-page">
    <header className="product-header"><h1>Avisos</h1><p>Comunicados internos para a academia ou uma turma.</p></header>
    <Link className="product-button product-button-secondary" href="/atletas">Voltar para Atletas</Link>
    {groups === null ? <p role="alert">Não foi possível carregar as turmas. Atualize a página para tentar novamente.</p> : <GeneralNotices groups={groups} />}
  </div>;
}
