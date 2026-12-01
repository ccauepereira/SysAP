import type { Metadata } from "next";
import Link from "next/link";
import { AuthShell } from "@/features/auth/auth-shell";

export const metadata: Metadata = { title: "Acesso atualizado" };

export default function GuardianRecoveryCompletePage() {
  return <AuthShell title="Senha atualizada" description="Entre novamente com seu identificador e a nova senha.">
    <Link href="/entrar/responsavel">Entrar como responsável</Link>
  </AuthShell>;
}
