import { beforeEach, describe, expect, it, vi } from "vitest";
import { getAthlete } from "./athlete-data";
import { requireSession } from "@/lib/auth/session";
import { getAccessToken } from "@/lib/auth/cookies";

vi.mock("@/lib/auth/session", () => ({ requireSession: vi.fn() }));
vi.mock("@/lib/auth/cookies", () => ({ getAccessToken: vi.fn() }));
vi.mock("next/navigation", () => ({ redirect: vi.fn(() => { throw new Error("REDIRECT"); }) }));

beforeEach(() => {
  vi.restoreAllMocks();
  vi.mocked(requireSession).mockResolvedValue({ id: "profile", name: "Pessoa Exemplo", role: "athlete", organizationId: "org" });
  vi.mocked(getAccessToken).mockResolvedValue("synthetic-token");
});

describe("consulta dos dados do atleta", () => {
  it("recusa outro papel antes de consultar os dados", async () => {
    vi.mocked(requireSession).mockResolvedValue({ id: "profile", name: "Pessoa Exemplo", role: "owner", organizationId: "org" });
    const request = vi.spyOn(globalThis, "fetch");
    await expect(getAthlete()).rejects.toThrow("REDIRECT");
    expect(request).not.toHaveBeenCalled();
  });

  it("rejeita uma matrícula fora do contrato", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(new Response(JSON.stringify({ name: "Pessoa Exemplo", enrollment_number: "AP-2026-0147", groups: [] }), { status: 200 }));
    await expect(getAthlete()).resolves.toBeNull();
  });

  it("preserva o perfil quando agenda e avisos falham por rede ou JSON inválido", async () => {
    const profile = { name: "Pessoa Exemplo", enrollment_number: "2026000001", birthday_today: true, groups: [], training_groups: [] };
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(new Response(JSON.stringify(profile), { status: 200 }))
      .mockRejectedValueOnce(new Error("network failure"))
      .mockResolvedValueOnce(new Response("not json", { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ items: [] }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ items: [] }), { status: 200 }));
    await expect(getAthlete()).resolves.toMatchObject({ name: "Pessoa Exemplo", birthdayToday: true, sessions: [], sessionsStatus: "error", notices: [], noticesStatus: "error" });
  });

  it("mantém avisos disponíveis se apenas a agenda tiver JSON inválido", async () => {
    const profile = { name: "Pessoa Exemplo", enrollment_number: "2026000001", birthday_today: false, groups: [], training_groups: [] };
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(new Response(JSON.stringify(profile), { status: 200 }))
      .mockResolvedValueOnce(new Response("not json", { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ items: [] }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ items: [] }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ items: [] }), { status: 200 }));
    await expect(getAthlete()).resolves.toMatchObject({ name: "Pessoa Exemplo", sessionsStatus: "error", noticesStatus: "ready" });
  });

  it("carrega apenas comunicados publicados e mantém o perfil quando a resposta é inválida", async () => {
    const profile = { name: "Pessoa Exemplo", enrollment_number: "2026000001", birthday_today: false, groups: [], training_groups: [] };
    const request = vi.spyOn(globalThis, "fetch");
    const respond = (noticeStatus: string) => {
      request.mockResolvedValueOnce(new Response(JSON.stringify(profile), { status: 200 }))
        .mockResolvedValueOnce(new Response(JSON.stringify({ items: [] }), { status: 200 }))
        .mockResolvedValueOnce(new Response(JSON.stringify({ items: [] }), { status: 200 }))
        .mockResolvedValueOnce(new Response(JSON.stringify({ items: [{ id: "notice", title: "Aviso", body: "Texto", status: noticeStatus }] }), { status: 200 }))
        .mockResolvedValueOnce(new Response(JSON.stringify({ items: [] }), { status: 200 }));
    };
    respond("published");
    await expect(getAthlete()).resolves.toMatchObject({ generalNoticesStatus: "ready", generalNotices: [{ id: "notice", title: "Aviso", body: "Texto" }] });
    respond("draft");
    await expect(getAthlete()).resolves.toMatchObject({ name: "Pessoa Exemplo", generalNoticesStatus: "error", generalNotices: [] });
  });
});
