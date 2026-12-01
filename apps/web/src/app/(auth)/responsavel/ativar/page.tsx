import type { Metadata } from "next";
import Link from "next/link";
import { AuthShell } from "@/features/auth/auth-shell";
import { GuardianActivationForm } from "@/features/auth/guardian-activation-form";

export const metadata: Metadata = { title: "Ativar conta de responsável" };

export default function GuardianActivationPage() {
  return <AuthShell title="Ativar acesso do responsável" description="Use os dados entregues em particular pela administração. Você definirá a senha da sua própria conta."><GuardianActivationForm /><p><Link href="/entrar/responsavel">Voltar ao login</Link></p></AuthShell>;
}
