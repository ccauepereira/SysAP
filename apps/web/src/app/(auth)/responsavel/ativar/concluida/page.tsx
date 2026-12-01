import type { Metadata } from "next";
import Link from "next/link";
import { AuthShell, authStyles as styles } from "@/features/auth/auth-shell";

export const metadata: Metadata = { title: "Ativação do responsável concluída" };

export default function GuardianActivationCompletePage() {
  return <AuthShell title="Acesso ativado" description="Sua conta própria de responsável foi ativada."><div className={styles.state}><Link className={styles.primary} href="/entrar/responsavel">Entrar como responsável</Link></div></AuthShell>;
}
