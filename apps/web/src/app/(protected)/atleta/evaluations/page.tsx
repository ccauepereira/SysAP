import Link from "next/link";
import { redirect } from "next/navigation";
import { EvaluationPanel } from "@/features/evaluation/evaluation-panel";
import { requireSession } from "@/lib/auth/session";

export default async function EvaluationsAthletePage() {
  const user = await requireSession();
  if (user.role !== "athlete") redirect("/atletas");
  return <><Link className="product-button product-button-secondary" href="/atleta">Voltar à área do atleta</Link><EvaluationPanel audience="athlete" /></>;
}
