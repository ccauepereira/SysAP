import type { Metadata } from "next";
import Link from "next/link";
import { AuthShell } from "@/features/auth/auth-shell";
import { GuardianRecoveryForm } from "@/features/auth/guardian-recovery-form";

export const metadata: Metadata = { title: "Recuperar acesso do responsável" };

export default function GuardianRecoveryPage() {
  return <AuthShell
    title="Recuperar acesso"
    description="A administração confirma sua identidade presencialmente e entrega um código temporário. Você escolhe a nova senha."
  >
    <GuardianRecoveryForm />
    <p><Link href="/entrar/responsavel">Voltar ao login do responsável</Link></p>
  </AuthShell>;
}
