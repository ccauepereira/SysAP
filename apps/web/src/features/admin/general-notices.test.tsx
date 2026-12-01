import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { GeneralNotices } from "./general-notices";

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
describe("general notices", () => {
  it("shows an empty state and confirms a saved draft only after a valid response", async () => {
    const fetcher = vi.fn().mockResolvedValueOnce({ ok: true, json: async () => ({ items: [] }) }).mockResolvedValueOnce({ ok: true, json: async () => ({ id: "notice-1", title: "Recesso", body: "Até segunda", training_group_id: null, status: "draft" }) });
    vi.stubGlobal("fetch", fetcher);
    render(<GeneralNotices groups={[]} />);
    expect(await screen.findByText("Nenhum aviso cadastrado.")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Título"), { target: { value: "Recesso" } });
    fireEvent.change(screen.getByLabelText("Mensagem"), { target: { value: "Até segunda" } });
    fireEvent.click(screen.getByRole("button", { name: "Criar rascunho" }));
    expect(await screen.findByRole("status")).toHaveTextContent("Rascunho salvo.");
    expect(screen.getByText("Recesso")).toBeTruthy();
  });
  it("shows an error and never claims success for a failed write", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValueOnce({ ok: true, json: async () => ({ items: [] }) }).mockResolvedValueOnce({ ok: false, json: async () => ({ error: "failed" }) }));
    render(<GeneralNotices groups={[]} />);
    await screen.findByText("Nenhum aviso cadastrado.");
    fireEvent.change(screen.getByLabelText("Título"), { target: { value: "Aviso" } });
    fireEvent.change(screen.getByLabelText("Mensagem"), { target: { value: "Texto" } });
    fireEvent.click(screen.getByRole("button", { name: "Criar rascunho" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Não foi possível salvar");
    expect(screen.queryByRole("status")).toBeNull();
  });
  it("shows a retry when loading fails", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new Error("offline")));
    render(<GeneralNotices groups={[]} />);
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("Não foi possível carregar"));
    expect(screen.getByRole("button", { name: "Tentar novamente" })).toBeTruthy();
  });
});
