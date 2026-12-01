"use client";

import { useState, type FormEvent } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { ArrowRight, LoaderCircle } from "lucide-react";
import { PasswordField } from "./password-field";
import { authStyles as styles } from "./auth-shell";

export function GuardianActivationForm() {
  const router = useRouter();
  const [verified, setVerified] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    setLoading(true);
    setError("");
    try {
      if (!verified) {
        const accessIdentifier = String(data.get("access_identifier") ?? "");
        const code = String(data.get("code") ?? "");
        if (!/^\d{10}$/.test(accessIdentifier) || !/^\d{6}$/.test(code)) { setError("Confira o identificador de 10 dígitos e o código de 6 dígitos."); return; }
        const response = await fetch("/api/guardian-activation/verify", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ access_identifier: accessIdentifier, code }) });
        if (!response.ok) { setError(response.status === 503 ? "Serviço temporariamente indisponível. Tente novamente." : "Identificador ou código inválido, expirado ou já utilizado."); return; }
        setVerified(true);
        return;
      }
      const password = String(data.get("password") ?? "");
      const confirmation = String(data.get("password_confirmation") ?? "");
      const digits = (password.match(/[0-9]/g) ?? []).length;
      const symbols = (password.match(/[^\p{L}\p{N}\s]/gu) ?? []).length;
      if (password.length < 15 || digits < 4 || symbols < 2 || password !== confirmation) { setError("Use uma senha com 15 caracteres, 4 números e 2 símbolos; confirme-a exatamente."); return; }
      const response = await fetch("/api/guardian-activation/complete", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ password, password_confirmation: confirmation }) });
      if (!response.ok) {
        setError(response.status === 409 ? "Este e-mail já está associado a uma conta de identidade. Peça à administração para revisar o endereço; nenhuma conta foi vinculada automaticamente." : response.status === 422 ? "A senha não atende à política de segurança." : response.status === 503 ? "Serviço temporariamente indisponível. Tente novamente." : "A confirmação expirou ou já foi utilizada. Solicite novo código à administração.");
        return;
      }
      router.replace("/responsavel/ativar/concluida");
    } catch {
      setError("Não foi possível concluir agora. Verifique sua conexão e tente novamente.");
    } finally { setLoading(false); }
  }

  return <form className={styles.form} noValidate onSubmit={submit}>
    {!verified ? <>
      <div className={styles.field}><label className={styles.label} htmlFor="guardian-access-identifier">Identificador do responsável</label><div className={styles.control}><input autoComplete="username" id="guardian-access-identifier" inputMode="numeric" maxLength={10} name="access_identifier" onInput={(event) => { event.currentTarget.value = event.currentTarget.value.replace(/\D/g, "").slice(0, 10); }} required /></div></div>
      <div className={styles.field}><label className={styles.label} htmlFor="guardian-activation-code">Código temporário</label><div className={styles.control}><input autoComplete="one-time-code" id="guardian-activation-code" inputMode="numeric" maxLength={6} name="code" onInput={(event) => { event.currentTarget.value = event.currentTarget.value.replace(/\D/g, "").slice(0, 6); }} required /></div></div>
    </> : <>
      <p role="status">Código confirmado. Agora crie a senha da sua própria conta.</p>
      <PasswordField autoComplete="new-password" id="guardian-password" label="Sua senha" name="password" placeholder="Crie uma senha forte" showStrength />
      <PasswordField autoComplete="new-password" id="guardian-password-confirm" label="Confirme a senha" name="password_confirmation" placeholder="Digite a senha novamente" />
      <p className={styles.timer}>Mínimo de 15 caracteres, 4 números e 2 símbolos. A senha não é compartilhada com o atleta nem exibida à administração.</p>
    </>}
    {error ? <p className={styles.formError} role="alert">{error}</p> : null}
    <button className={styles.primary} disabled={loading} type="submit">{loading ? <><LoaderCircle className={styles.spinner} size={18} /> Aguarde…</> : <>{verified ? "Ativar conta" : "Confirmar código"} <ArrowRight size={18} /></>}</button>
    <Link className={styles.textLink} href="/entrar/responsavel">Voltar ao login</Link>
  </form>;
}
