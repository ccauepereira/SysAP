import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AttendanceAdmin } from "./attendance-admin";
import { AttendanceAthlete } from "./attendance-athlete";

const occurrence = { session_id: "routine:11111111-1111-4111-8111-111111111111:2026-11-02", training_group_id: "11111111-1111-4111-8111-111111111111", training_group_name: "Turma fictícia", session_date: "2026-11-02", starts_at: "09:00", status: "confirmed" as const };
const athlete = "22222222-2222-4222-8222-222222222222";
const opened = { occurrence_id: "33333333-3333-4333-8333-333333333333", original_start: "2026-11-02T12:00:00Z", roster: [{ athlete_profile_id: athlete, name: "Atleta fictício", status: null, version: null }] };
afterEach(() => { vi.unstubAllGlobals(); });

describe("chamada administrativa", () => {
  it("abre sem registrar frequência e envia versão zero para a primeira decisão", async () => {
    const fetcher = vi.fn().mockResolvedValueOnce({ ok: true, json: async () => opened }).mockResolvedValueOnce({ ok: true }).mockResolvedValueOnce({ ok: true, json: async () => [{ ...opened.roster[0], status: "present", version: 1 }] });
    vi.stubGlobal("fetch", fetcher);
    render(<AttendanceAdmin occurrence={occurrence} />);
    expect(fetcher).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Abrir chamada" }));
    expect(await screen.findByText("Situação: Não registrada")).toBeTruthy();
    expect(JSON.parse(fetcher.mock.calls[0]![1].body)).toEqual({ occurrence: occurrence.session_id, training_group_id: occurrence.training_group_id, session_date: occurrence.session_date });
    fireEvent.click(screen.getByRole("button", { name: "Presente" }));
    expect(await screen.findByText("Situação: Presente")).toBeTruthy();
    expect(JSON.parse(fetcher.mock.calls[1]![1].body)).toMatchObject({ athlete_profile_id: athlete, status: "present", expected_version: 0 });
  });

  it("exige atualização após conflito e usa a versão atualizada", async () => {
    const recorded = { ...opened.roster[0], status: "absent", version: 3 };
    const fetcher = vi.fn().mockResolvedValueOnce({ ok: true, json: async () => opened }).mockResolvedValueOnce({ ok: false, status: 409 }).mockResolvedValueOnce({ ok: true, json: async () => [recorded] }).mockResolvedValueOnce({ ok: true }).mockResolvedValueOnce({ ok: true, json: async () => [{ ...recorded, status: "excused", version: 4 }] });
    vi.stubGlobal("fetch", fetcher);
    render(<AttendanceAdmin occurrence={occurrence} />);
    fireEvent.click(screen.getByRole("button", { name: "Abrir chamada" }));
    fireEvent.click(await screen.findByRole("button", { name: "Presente" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Atualize");
    expect(screen.getByRole("button", { name: "Justificada" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Atualizar chamada" }));
    await screen.findByText("Situação: Falta");
    fireEvent.click(screen.getByRole("button", { name: "Justificada" }));
    await screen.findByText("Situação: Justificada");
    expect(JSON.parse(fetcher.mock.calls[3]![1].body)).toMatchObject({ status: "excused", expected_version: 3 });
  });

  it("não oferece abertura em treino cancelado", () => {
    render(<AttendanceAdmin occurrence={{ ...occurrence, status: "cancelled" }} />);
    expect(screen.getByText("Treino cancelado. Não há chamada.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Abrir chamada" })).toBeNull();
  });
});

describe("frequência do atleta", () => {
  it("apresenta somente registros recebidos e não infere faltas", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, json: async () => [] }));
    render(<AttendanceAthlete />);
    expect(await screen.findByText("Nenhuma frequência registrada até o momento.")).toBeTruthy();
    expect(screen.getByText(/Treinos sem registro não são considerados faltas/)).toBeTruthy();
  });
  it("permite tentar novamente após falha", async () => {
    const fetcher = vi.fn().mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce({ ok: true, json: async () => [] });
    vi.stubGlobal("fetch", fetcher);
    render(<AttendanceAthlete />);
    fireEvent.click(await screen.findByRole("button", { name: "Tentar novamente" }));
    await waitFor(() => expect(screen.getByText("Nenhuma frequência registrada até o momento.")).toBeTruthy());
  });
});
