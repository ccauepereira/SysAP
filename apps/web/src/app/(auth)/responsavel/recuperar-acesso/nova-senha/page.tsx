import type { Metadata } from "next";
import Link from "next/link";
import { AuthShell } from "@/features/auth/auth-shell";
import { RecoveryPasswordForm } from "@/features/auth/recovery-forms";

export const metadata: Metadata = { title: "Nova senha do responsável" };

export default function GuardianRecoveryPasswordPage() {
  return <AuthShell title="Crie sua nova senha" description="A administração não verá nem definirá a senha escolhida por você.">
    <RecoveryPasswordForm successHref="/responsavel/recuperar-acesso/concluida" />
    <p><Link href="/entrar/responsavel">Voltar ao login do responsável</Link></p>
  </AuthShell>;
}
