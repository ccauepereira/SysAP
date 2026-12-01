import type { Metadata } from "next";
import { redirect } from "next/navigation";
import { AuthIntro } from "@/features/auth/intro";
import { AuthShell } from "@/features/auth/auth-shell";
import { LoginForm } from "@/features/auth/login-form";
import { getSession } from "@/lib/auth/session";

export const metadata: Metadata = { title: "Entrar como responsável" };
export const dynamic = "force-dynamic";

export default async function GuardianLoginPage() {
  const session = await getSession();
  if (session.status === "authenticated") redirect(session.user.role === "guardian" ? "/responsavel" : session.user.role === "athlete" ? "/atleta" : "/");
  return <><AuthIntro /><AuthShell title="Acesso do responsável" description="Entre com seu identificador próprio e sua senha. A matrícula do atleta não é usada como login."><LoginForm accountType="guardian" /></AuthShell></>;
}
