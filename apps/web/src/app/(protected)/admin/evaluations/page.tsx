import Link from "next/link";
import { redirect } from "next/navigation";
import { EvaluationPanel } from "@/features/evaluation/evaluation-panel";
import { requireSession } from "@/lib/auth/session";

export default async function EvaluationsAdminPage() {
  const user = await requireSession();
  if (user.role !== "owner") redirect(user.role === "athlete" ? "/atleta" : "/atletas");
  return <><Link className="product-button product-button-secondary" href="/atletas">Voltar para Atletas</Link><EvaluationPanel audience="owner" /></>;
}
