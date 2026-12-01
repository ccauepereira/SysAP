import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Finance } from "./finance";
import { isFinanceCharge, parseCents } from "./finance-model";

const athlete = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const charge = { id: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", athlete_id: athlete, competence: "2026-11", due_date: "2026-11-10", amount_cents: 12345, status: "overdue", paid_on: null, paid_by_membership_id: null };
const operator = "cccccccc-cccc-4ccc-8ccc-cccccccccccc";
afterEach(() => { vi.unstubAllGlobals(); });

describe("finance money", () => {
  it("converts only decimal text to positive safe integer cents", () => {
    expect(parseCents("123,45")).toBe(12345);
    expect(parseCents("0,01")).toBe(1);
    expect(parseCents("90071992547409,91")).toBe(Number.MAX_SAFE_INTEGER);
    for (const input of ["0", "1.234,56", "1,234", "-1", "1e2", "90071992547409,92", ""]) expect(parseCents(input)).toBeNull();
  });
  it("requires the API operator for paid charges", () => {
    expect(isFinanceCharge({ ...charge, status: "paid", paid_on: "2026-11-15", paid_by_membership_id: operator })).toBe(true);
    expect(isFinanceCharge({ ...charge, status: "paid", paid_on: "2026-11-15" })).toBe(false);
  });
});

describe("finance component", () => {
  it("sends integer cents and does not claim success on failure", async () => {
    const fetcher = vi.fn().mockResolvedValueOnce({ ok: true, status: 200, json: async () => ({ items: [] }) }).mockResolvedValueOnce({ ok: false, status: 403, json: async () => ({ error: "access_denied" }) });
    vi.stubGlobal("fetch", fetcher);
    render(<Finance athleteId={athlete} name="Atleta fictício" />);
    await screen.findByText("Nenhuma cobrança encontrada.");
    fireEvent.change(screen.getByLabelText("Valor em reais"), { target: { value: "123,45" } });
    fireEvent.change(screen.getByLabelText("Dia do vencimento"), { target: { value: "28" } });
    fireEvent.click(screen.getByRole("button", { name: "Salvar mensalidade" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Acesso negado");
    expect(screen.queryByRole("status")).toBeNull();
    expect(JSON.parse(fetcher.mock.calls[1]![1].body)).toEqual({ amount_cents: 12345, due_day: 28 });
  });

  it("requires explicit confirmation and uses the exact charge amount", async () => {
    const fetcher = vi.fn().mockResolvedValueOnce({ ok: true, status: 200, json: async () => ({ items: [charge] }) }).mockResolvedValueOnce({ ok: true, status: 204 }).mockResolvedValueOnce({ ok: true, status: 200, json: async () => ({ items: [{ ...charge, status: "paid", paid_on: "2026-11-15", paid_by_membership_id: operator }] }) });
    vi.stubGlobal("fetch", fetcher);
    render(<Finance athleteId={athlete} name="Atleta fictício" />);
    fireEvent.click(await screen.findByRole("button", { name: "Registrar pagamento de 2026-11" }));
    fireEvent.change(screen.getByLabelText("Data do pagamento"), { target: { value: "2026-11-15" } });
    fireEvent.change(screen.getByLabelText("Meio de pagamento"), { target: { value: "dinheiro" } });
    fireEvent.click(screen.getByRole("button", { name: "Confirmar pagamento" }));
    expect(fetcher).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByLabelText("Confirmo o recebimento integral."));
    fireEvent.click(screen.getByRole("button", { name: "Confirmar pagamento" }));
    await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(3));
    expect(JSON.parse(fetcher.mock.calls[1]![1].body)).toMatchObject({ amount_cents: 12345, paid_on: "2026-11-15", confirmed: true });
    expect(await screen.findByText(`Pagamento em 2026-11-15. Identificador do operador: ${operator}.`)).toBeTruthy();
  });

  it("shows a pending policy returned by the API for a future competence", async () => {
    const fetcher = vi.fn().mockResolvedValueOnce({ ok: true, status: 200, json: async () => ({ items: [] }) }).mockResolvedValueOnce({ ok: false, status: 422, json: async () => ({ error: "future_charge_policy_pending" }) });
    vi.stubGlobal("fetch", fetcher);
    render(<Finance athleteId={athlete} name="Atleta fictício" />);
    await screen.findByText("Nenhuma cobrança encontrada.");
    fireEvent.change(screen.getByLabelText("Competência"), { target: { value: "2099-01" } });
    fireEvent.click(screen.getByRole("button", { name: "Gerar cobrança" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("competências futuras ainda está pendente");
    expect(screen.queryByRole("status")).toBeNull();
  });
});
