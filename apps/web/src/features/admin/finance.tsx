"use client";

import { useCallback, useEffect, useState, type FormEvent } from "react";
import { formatCents, isFinanceCharge, parseCents, type FinanceCharge } from "./finance-model";

function errorMessage(code: string): string {
  switch (code) {
    case "due_date_policy_pending": return "A política para vencimento após o dia 28 ainda está pendente.";
    case "future_charge_policy_pending": return "A política para cobranças de competências futuras ainda está pendente.";
    case "retroactive_charge_policy_pending": return "Cobranças retroativas dependem de uma política de vigência aprovada.";
    case "payment_date_in_future": return "A data do pagamento não pode estar no futuro em Fortaleza.";
    case "charge_exists": return "Já existe uma cobrança para essa competência.";
    case "payment_conflict": return "O pagamento já foi registrado ou o valor não corresponde à cobrança integral.";
    case "access_denied": return "Acesso negado. Confirme a sessão de proprietário e o MFA.";
    default: return "Não foi possível confirmar a operação. Consulte o histórico antes de tentar novamente.";
  }
}

export function Finance(props: { athleteId: string; name: string }) {
  return <FinanceForAthlete key={props.athleteId} {...props} />;
}

function FinanceForAthlete({ athleteId, name }: { athleteId: string; name: string }) {
  const [items, setItems] = useState<FinanceCharge[] | null>(null);
  const [error, setError] = useState("");
  const [success, setSuccess] = useState("");
  const [busy, setBusy] = useState(false);
  const [selected, setSelected] = useState<FinanceCharge | null>(null);
  const base = `/api/admin/finance/${encodeURIComponent(athleteId)}`;

  const load = useCallback(async (signal?: AbortSignal) => {
    const response = await fetch(`${base}/charges`, { cache: "no-store", ...(signal ? { signal } : {}) });
    if (!response.ok || response.status !== 200) throw new Error("load failed");
    const data: unknown = await response.json();
    if (typeof data !== "object" || data === null || !("items" in data) || !Array.isArray(data.items) || !data.items.every((item: unknown) => isFinanceCharge(item) && item.athlete_id === athleteId)) throw new Error("invalid response");
    return data.items as FinanceCharge[];
  }, [athleteId, base]);

  useEffect(() => {
    const controller = new AbortController();
    load(controller.signal).then(setItems).catch(() => { if (!controller.signal.aborted) setError("Não foi possível carregar o histórico financeiro."); });
    return () => controller.abort();
  }, [load]);

  async function mutate(url: string, method: string, body: object, expectedStatus: number, message: string) {
    setError(""); setSuccess(""); setBusy(true);
    try {
      const response = await fetch(url, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
      if (!response.ok) {
        const data: unknown = await response.json().catch(() => null);
        const code = typeof data === "object" && data !== null && "error" in data && typeof data.error === "string" ? data.error : "";
        setError(errorMessage(code)); return;
      }
      if (response.status !== expectedStatus) throw new Error("unexpected status");
      if (expectedStatus === 201) {
        const result: unknown = await response.json();
        if (!isFinanceCharge(result) || result.athlete_id !== athleteId) throw new Error("invalid response");
      }
      setSelected(null);
      setSuccess(message);
      try { setItems(await load()); } catch { setItems(null); setError("Operação confirmada, mas não foi possível atualizar o histórico. Recarregue antes de continuar."); }
    } catch { setError("Não foi possível confirmar a operação. Consulte o histórico antes de tentar novamente."); }
    finally { setBusy(false); }
  }

  function configure(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const amount = parseCents(String(form.get("amount") ?? ""));
    const dayText = String(form.get("day") ?? "");
    const day = Number(dayText);
    if (amount === null || !/^\d{1,2}$/.test(dayText) || !Number.isInteger(day) || day < 1 || day > 28) { setSuccess(""); setError("Informe um valor válido em reais e vencimento entre os dias 1 e 28."); return; }
    void mutate(`${base}/settings`, "PUT", { amount_cents: amount, due_day: day }, 204, "Mensalidade configurada.");
  }

  function generate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const competence = String(new FormData(event.currentTarget).get("competence") ?? "");
    if (!/^\d{4}-(0[1-9]|1[0-2])$/.test(competence)) { setSuccess(""); setError("Informe uma competência válida."); return; }
    void mutate(`${base}/charges`, "POST", { competence }, 201, "Cobrança gerada.");
  }

  function pay(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!selected || selected.status === "paid") return;
    const form = new FormData(event.currentTarget);
    const paidOn = String(form.get("paid_on") ?? "");
    const method = String(form.get("method") ?? "").trim();
    const note = String(form.get("note") ?? "");
    if (form.get("confirmed") !== "on" || !/^\d{4}-\d{2}-\d{2}$/.test(paidOn) || !method) { setSuccess(""); setError("Informe a data e o meio de pagamento e confirme o recebimento integral."); return; }
    void mutate(`/api/admin/finance/payments/${encodeURIComponent(selected.id)}`, "POST", { amount_cents: selected.amount_cents, paid_on: paidOn, method, note, confirmed: true }, 204, "Pagamento integral registrado.");
  }

  return <section aria-label={`Financeiro de ${name}`} className="product-list">
    <h2>Financeiro de {name}</h2>
    <p>Vencimentos dos dias 29 a 31, pagamentos parciais, isenções, correções e cobranças futuras ou retroativas dependem de definição de produto.</p>
    <form onSubmit={configure} className="product-list">
      <h3>Configurar mensalidade</h3>
      <label className="product-dialog-field">Valor em reais<input name="amount" inputMode="decimal" placeholder="Ex.: 150,00" required /></label>
      <label className="product-dialog-field">Dia do vencimento<input name="day" inputMode="numeric" pattern="[0-9]{1,2}" required /></label>
      <button className="product-button product-button-primary" disabled={busy}>Salvar mensalidade</button>
    </form>
    <form onSubmit={generate} className="product-list">
      <h3>Gerar cobrança</h3>
      <label className="product-dialog-field">Competência<input type="month" name="competence" required /></label>
      <button className="product-button product-button-primary" disabled={busy}>Gerar cobrança</button>
    </form>
    {error && <p role="alert" className="product-error">{error}</p>}
    {success && <p role="status" className="product-success">{success}</p>}
    <h3>Histórico de cobranças</h3>
    {items === null ? <p>Histórico indisponível ou carregando.</p> : items.length === 0 ? <p>Nenhuma cobrança encontrada.</p> : <ul>
      {items.map((item) => <li key={item.id}>
        <p>Competência {item.competence} · {formatCents(item.amount_cents)} · Vencimento {item.due_date} · {item.status === "paid" ? "Paga" : item.status === "overdue" ? "Atrasada" : "Pendente"}</p>
        {item.paid_on ? <p>Pagamento em {item.paid_on}. Identificador do operador: {item.paid_by_membership_id}.</p> : <button type="button" className="product-button" disabled={busy} onClick={() => { setSelected(item); setError(""); setSuccess(""); }}>Registrar pagamento de {item.competence}</button>}
      </li>)}
    </ul>}
    {selected && <form onSubmit={pay} className="product-list">
      <h3>Registrar pagamento integral</h3>
      <p>Competência {selected.competence}: {formatCents(selected.amount_cents)}.</p>
      <label className="product-dialog-field">Data do pagamento<input name="paid_on" type="date" required /></label>
      <label className="product-dialog-field">Meio de pagamento<input name="method" maxLength={80} required /></label>
      <label className="product-dialog-field">Observação<input name="note" maxLength={500} /></label>
      <label><input name="confirmed" type="checkbox" required /> Confirmo o recebimento integral.</label>
      <button className="product-button product-button-primary" disabled={busy}>Confirmar pagamento</button>
      <button type="button" className="product-button" disabled={busy} onClick={() => setSelected(null)}>Cancelar</button>
    </form>}
  </section>;
}
