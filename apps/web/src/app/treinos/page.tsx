import { redirect } from "next/navigation";
import { AppShell } from "@/components/app-shell/app-shell";
import { TrainingAgenda } from "@/features/admin/training-agenda";
import { requireSession } from "@/lib/auth/session";

export default async function Page() {
  const user = await requireSession();
  if (user.role === "athlete") redirect("/atleta/agenda");
  if (user.role === "trainer") return <AppShell current="Treinos"><div className="product-page"><header className="product-header"><h1>Treinos</h1><p>A agenda do treinador ainda não está disponível.</p></header><section className="product-card"><p>O acesso às agendas por turma depende do vínculo entre treinadores e turmas, ainda não disponível. Nenhuma rotina da organização foi exibida.</p></section></div></AppShell>;
  if (user.role !== "owner") redirect("/");
  return <AppShell current="Treinos"><TrainingAgenda canManage={user.role === "owner"} /></AppShell>;
}
