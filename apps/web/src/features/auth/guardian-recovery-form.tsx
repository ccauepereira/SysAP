"use client";

import { useState, type FormEvent } from "react";
import { useRouter } from "next/navigation";
import { ArrowRight } from "lucide-react";
import { authStyles as styles } from "./auth-shell";
import { OTPField } from "./otp-field";

export function GuardianRecoveryForm() {
  const router = useRouter();
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const accessIdentifier = String(new FormData(event.currentTarget).get("access_identifier") ?? "");
    if (!/^\d{10}$/.test(accessIdentifier) || code.length !== 6) {
      setError("Informe o identificador de 10 dígitos e o código temporário recebido da administração.");
      return;
    }
    setLoading(true);
    setError("");
    try {
      const response = await fetch("/api/auth/password-recovery/manual/verify", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enrollment_number: accessIdentifier, code }),
      });
      if (!response.ok) {
        setError(response.status === 503
          ? "O serviço está temporariamente indisponível. Tente novamente mais tarde."
          : "Não foi possível confirmar os dados. Peça à administração que confirme o código ou emita outro.");
        return;
      }
      router.push("/responsavel/recuperar-acesso/nova-senha");
    } catch {
      setError("Não foi possível confirmar agora. Verifique sua conexão antes de tentar novamente.");
    } finally {
      setLoading(false);
    }
  }

  return <form className={styles.form} noValidate onSubmit={submit}>
    <div className={styles.field}>
      <label className={styles.label} htmlFor="guardian-recovery-identifier">Identificador do responsável</label>
      <div className={styles.control}>
        <input
          autoComplete="username"
          id="guardian-recovery-identifier"
          inputMode="numeric"
          maxLength={10}
          name="access_identifier"
          onInput={(event) => { event.currentTarget.value = event.currentTarget.value.replace(/\D/g, "").slice(0, 10); }}
          required
        />
      </div>
    </div>
    <OTPField disabled={loading} onComplete={setCode} />
    <p className={styles.timer}>O código é presencial, de uso único e expira em 15 minutos. A administração não verá nem definirá sua nova senha.</p>
    {error ? <p className={styles.formError} role="alert">{error}</p> : null}
    <button className={styles.primary} disabled={loading || code.length !== 6} type="submit">
      {loading ? "Verificando…" : <>Continuar <ArrowRight size={18} /></>}
    </button>
  </form>;
}
