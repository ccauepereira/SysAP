"use client";

import { useState, type FormEvent } from "react";
import styles from "./invitation-contact-correction.module.css";

export function InvitationContactCorrection({ invitationId }: { invitationId: string }) {
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [isError, setIsError] = useState(false);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    setBusy(true);
    setMessage("");
    setIsError(false);
    try {
      const response = await fetch(`/api/admin/athlete-invitations/${invitationId}/contact`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ email: data.get("email"), phone_e164: data.get("phone_e164") }),
      });
      if (!response.ok) {
        setIsError(true);
        setMessage(response.status === 409
          ? "Este convite não aceita mais correção de contato. Confira se ainda está pendente e dentro da validade."
          : response.status === 403
            ? "Confirme sua permissão de owner e a verificação em duas etapas."
            : "Não foi possível corrigir o contato. Confira os dados e tente novamente.");
        return;
      }
      form.reset();
      setMessage("Contato atualizado. Os códigos e provas anteriores foram invalidados; gere um novo código para o atleta.");
    } catch {
      setIsError(true);
      setMessage("Não foi possível confirmar a alteração. Atualize a página antes de tentar novamente.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className={styles.root}>
      <button className="product-button product-button-secondary" type="button" aria-expanded={open} onClick={() => setOpen((value) => !value)}>
        Corrigir contato
      </button>
      {open ? (
        <form className={styles.form} onSubmit={submit}>
          <p>Somente para convite pendente. Use contatos autorizados pelo responsável. A alteração invalida códigos e provas anteriores; a matrícula não muda.</p>
          <label>E-mail atualizado<input autoComplete="email" name="email" required type="email" /></label>
          <label>Celular atualizado<input autoComplete="tel" inputMode="tel" name="phone_e164" placeholder="(85) 99999-0000" required type="tel" /></label>
          {message ? <p role={isError ? "alert" : "status"}>{message}</p> : null}
          <button className="product-button product-button-primary" disabled={busy} type="submit">{busy ? "Salvando…" : "Atualizar contato"}</button>
        </form>
      ) : message ? <p className={isError ? styles.error : styles.success} role={isError ? "alert" : "status"}>{message}</p> : null}
    </section>
  );
}
