import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { evaluationAttributes, isEvaluation, parseEvaluationGrade } from "./evaluation-model";
import { EvaluationPanel } from "./evaluation-panel";

const id = "11111111-1111-4111-8111-111111111111";
const value = { id, athlete_id: id, occurrence_id: "routine:11111111-1111-4111-8111-111111111111:2026-11-01", version: 1, grades: [0, null, 4.5, null, null, null, null, null, null, null], average: 2.3, classification: "red", feedback: "Continue treinando", changed_at: "2026-11-02T15:00:00Z" };
const summary = { id, session_date: "2026-11-01", training_group_name: "Turma fictícia", average: 2.3, classification: "red" };
afterEach(() => { vi.unstubAllGlobals(); });

describe("evaluation grades", () => {
  it("preserves absence and zero and rejects unsupported precision", () => {
    expect(parseEvaluationGrade("")).toBeNull();
    expect(parseEvaluationGrade("0")).toBe(0);
    expect(parseEvaluationGrade("4,5")).toBe(4.5);
    for (const input of ["4.50", "10,1", "-1", "1e0"]) expect(parseEvaluationGrade(input)).toBeUndefined();
  });

  it("requires exactly ten attributes in responses", () => {
    expect(isEvaluation(value)).toBe(true);
    expect(isEvaluation({ ...value, grades: value.grades.slice(0, 9) })).toBe(false);
    expect(isEvaluation({ ...value, grades: [...value.grades, null] })).toBe(false);
  });
});

describe("evaluation panel", () => {
  it("registers an individual evaluation with zero and an absent grade", async () => {
    const fetcher = vi.fn()
      .mockResolvedValueOnce({ ok: true, json: async () => ({ items: [{ id, name: "Turma fictícia", status: "active" }] }) })
      .mockResolvedValueOnce({ ok: true, json: async () => ({ items: [{ session_id: value.occurrence_id, session_date: "2026-11-01", starts_at: "18:00", status: "confirmed", is_extraordinary: false }] }) })
      .mockResolvedValueOnce({ ok: true, json: async () => ({ items: [{ athlete_id: id, name: "Atleta fictício", enrollment_number: "123" }] }) })
      .mockResolvedValueOnce({ ok: true, status: 201, json: async () => value });
    vi.stubGlobal("fetch", fetcher);
    render(<EvaluationPanel audience="owner" />);
    await screen.findByRole("option", { name: "Turma fictícia" });
    fireEvent.change(screen.getByLabelText("Turma"), { target: { value: id } });
    fireEvent.change(screen.getByLabelText("Data do treino"), { target: { value: "2026-11-01" } });
    fireEvent.click(screen.getByRole("button", { name: "Buscar treino e atletas" }));
    await screen.findByRole("option", { name: "Atleta fictício · 123" });
    fireEvent.change(screen.getByLabelText("Treino"), { target: { value: value.occurrence_id } });
    fireEvent.change(screen.getByLabelText("Atleta"), { target: { value: id } });
    const expected = ["Passe", "Controle de bola", "Finalização", "Drible", "Posicionamento", "Tomada de decisão", "Velocidade e agilidade", "Resistência", "Foco e reação aos erros", "Trabalho em equipe"];
    expect([...evaluationAttributes]).toEqual(expected);
    for (const name of expected) expect(screen.getByLabelText(name)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Adicionar nota" })).toBeNull();
    fireEvent.change(screen.getByLabelText("Passe"), { target: { value: "0" } });
    fireEvent.change(screen.getByLabelText("Finalização"), { target: { value: "4,5" } });
    fireEvent.change(screen.getByLabelText("Trabalho em equipe"), { target: { value: "9,9" } });
    fireEvent.click(screen.getByRole("button", { name: "Salvar avaliação" }));
    expect(await screen.findByRole("status")).toHaveTextContent("Avaliação salva");
    expect(JSON.parse(fetcher.mock.calls[3]![1].body)).toEqual({ occurrence_id: value.occurrence_id, athlete_id: id, grades: [0, null, 4.5, null, null, null, null, null, null, 9.9], feedback: "" });
  });

  it("shows an athlete's individual result without an edit form", async () => {
    const fetcher = vi.fn().mockResolvedValueOnce({ ok: true, json: async () => ({ items: [summary], has_more: false }) }).mockResolvedValueOnce({ ok: true, json: async () => value });
    vi.stubGlobal("fetch", fetcher);
    render(<EvaluationPanel audience="athlete" />);
    fireEvent.click(await screen.findByRole("button", { name: "Ver avaliação de Turma fictícia em 01/11/2026" }));
    expect(await screen.findByText("Passe: 0,0")).toBeInTheDocument();
    expect(screen.getByText("Controle de bola: Não avaliado")).toBeInTheDocument();
    expect(screen.getAllByText("Vermelho · 0 a 4,5")).toHaveLength(2);
    expect(screen.getByText(/avaliação é subjetiva/)).toBeInTheDocument();
    expect(screen.queryByText("Corrigir avaliação")).toBeNull();
    expect(fetcher.mock.calls[0]![0]).toBe("/api/athlete/evaluations");
    expect(fetcher.mock.calls[1]![0]).toBe(`/api/athlete/evaluations/${id}`);
  });

  it("supports loading more", async () => {
    const fetcher = vi.fn().mockResolvedValueOnce({ ok: true, json: async () => ({ items: [summary], has_more: true }) })
      .mockResolvedValueOnce({ ok: true, json: async () => ({ items: [{ ...summary, id: "22222222-2222-4222-8222-222222222222", session_date: "2026-10-01" }], has_more: false }) });
    vi.stubGlobal("fetch", fetcher);
    render(<EvaluationPanel audience="athlete" />);
    fireEvent.click(await screen.findByRole("button", { name: "Carregar mais" }));
    expect(await screen.findByRole("button", { name: "Ver avaliação de Turma fictícia em 01/10/2026" })).toBeInTheDocument();
    expect(fetcher.mock.calls[1]![0]).toBe("/api/athlete/evaluations?offset=1");
    expect(screen.queryByRole("button", { name: "Carregar mais" })).toBeNull();
  });

  it("reports no evaluations without asking for a code", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, json: async () => ({ items: [], has_more: false }) }));
    render(<EvaluationPanel audience="athlete" />);
    expect(await screen.findByText("Nenhuma avaliação encontrada.")).toBeInTheDocument();
    expect(screen.queryByLabelText("Código da avaliação")).toBeNull();
  });

  it("allows retry after list loading fails", async () => {
    const fetcher = vi.fn().mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce({ ok: true, json: async () => ({ items: [summary], has_more: false }) });
    vi.stubGlobal("fetch", fetcher);
    render(<EvaluationPanel audience="athlete" />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Não foi possível carregar suas avaliações");
    fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));
    expect(await screen.findByRole("button", { name: "Ver avaliação de Turma fictícia em 01/11/2026" })).toBeInTheDocument();
  });

  it("preserves the draft and blocks a stale correction after conflict", async () => {
    const fetcher = vi.fn().mockResolvedValueOnce({ ok: true, json: async () => ({ items: [] }) })
      .mockResolvedValueOnce({ ok: true, json: async () => value })
      .mockResolvedValueOnce({ ok: false, status: 409 });
    vi.stubGlobal("fetch", fetcher);
    render(<EvaluationPanel audience="owner" />);
    await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(1));
    fireEvent.change(screen.getByLabelText("Código da avaliação"), { target: { value: id } });
    fireEvent.click(screen.getByRole("button", { name: "Consultar" }));
    await screen.findByText("Corrigir avaliação");
    fireEvent.change(screen.getByLabelText("Feedback"), { target: { value: "Rascunho" } });
    fireEvent.click(screen.getByRole("button", { name: "Salvar correção" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("alterada");
    expect(screen.getByLabelText("Feedback")).toHaveValue("Rascunho");
    expect(screen.getByRole("button", { name: "Salvar correção" })).toBeDisabled();
    expect(JSON.parse(fetcher.mock.calls[2]![1].body)).toEqual({ version: 1, grades: [0, null, 4.5, null, null, null, null, null, null, null], feedback: "Rascunho" });
  });

  it("shows no average when all attributes are absent", async () => {
    const empty = { ...value, grades: Array(10).fill(null), average: null, classification: null };
    vi.stubGlobal("fetch", vi.fn().mockResolvedValueOnce({ ok: true, json: async () => ({ items: [{ ...summary, average: null, classification: null }], has_more: false }) }).mockResolvedValueOnce({ ok: true, json: async () => empty }));
    render(<EvaluationPanel audience="athlete" />);
    fireEvent.click(await screen.findByRole("button", { name: "Ver avaliação de Turma fictícia em 01/11/2026" }));
    const result = await screen.findByRole("region", { name: "Resultado da avaliação" });
    expect(within(result).getByText("Média: Sem avaliação")).toBeInTheDocument();
    expect(within(result).getByText("Classificação: Sem avaliação")).toBeInTheDocument();
  });
});
