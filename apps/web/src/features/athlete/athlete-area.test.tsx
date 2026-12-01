import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { AthleteArea, isAthleteSection, selectNextAthleteSession } from "./athlete-area";

const athlete = { name: "Pessoa Exemplo", enrollment: "2026000001", birthdayToday: false, groups: ["Turma Exemplo"], trainingGroups: [], sessions: [], sessionsStatus: "ready" as const, notices: [], noticesStatus: "ready" as const, generalNotices: [], generalNoticesStatus: "ready" as const, charges: [], chargesStatus: "ready" as const };

describe("área do atleta", () => {
  it("mostra parabéns apenas quando a API indica o aniversário", () => {
    const { rerender } = render(<AthleteArea section="inicio" athlete={athlete} />);
    expect(screen.queryByText("Feliz aniversário!")).not.toBeInTheDocument();
    rerender(<AthleteArea section="inicio" athlete={{ ...athlete, birthdayToday: true }} />);
    expect(screen.getByText("Feliz aniversário!")).toBeInTheDocument();
  });
  it("mostra os dados fornecidos e os destinos da rotina", () => {
    render(<AthleteArea section="inicio" athlete={athlete} />);
    expect(screen.getByRole("heading", { name: "Olá, Pessoa." })).toBeInTheDocument();
    expect(screen.getByText("Turma Exemplo")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Ver agenda" })).toHaveAttribute("href", "/atleta/agenda");
    expect(screen.getByText("Nenhum treino previsto")).toBeInTheDocument();
  });

  it("mostra a rotina persistida da turma", () => {
    render(<AthleteArea section="turma" athlete={{ ...athlete, trainingGroups: [{ id: "group-1", name: "Turma Exemplo", location: "Campo 2", schedule: [{ weekday: 2, startsAt: "18:00", endsAt: "19:30" }] }] }} />);
    expect(screen.getByText("Campo 2")).toBeInTheDocument();
    expect(screen.getByText("Terça-feira")).toBeInTheDocument();
    expect(screen.getByText("18:00–19:30")).toBeInTheDocument();
  });

  it("mostra avisos de alteração dentro do sistema sem alegar entrega externa", () => {
    render(<AthleteArea section="avisos" athlete={{ ...athlete, notices: [{ id: "notice-1", groupName: "Turma Exemplo", date: "2026-11-05", startsAt: "19:00", endsAt: "20:30", location: "Campo 2", status: "changed", reason: "Horário ajustado" }] }} />);
    expect(screen.getByText("Treino alterado")).toBeInTheDocument();
    expect(screen.getByText("Aviso dentro do SysAP. Nenhuma mensagem externa foi enviada.")).toBeInTheDocument();
  });

  it("mostra comunicados autorizados mesmo se os avisos de treino estiverem indisponíveis", () => {
    render(<AthleteArea section="avisos" athlete={{ ...athlete, noticesStatus: "error", generalNotices: [{ id: "general-1", title: "Comunicado", body: "Texto do aviso." }] }} />);
    expect(screen.getByText("Comunicado")).toBeInTheDocument();
    expect(screen.getByText("Avisos de treino temporariamente indisponíveis")).toBeInTheDocument();
  });

  it("exibe valor exato e situação da cobrança sem oferecer pagamento no aplicativo", () => {
    render(<AthleteArea section="mensalidades" athlete={{ ...athlete, charges: [{ id: "charge-1", competence: "2026-10", dueDate: "2026-10-10", amountCents: 12345, status: "paid", paidOn: "2026-10-09" }] }} />);
    expect(screen.getByText("R$ 123,45")).toBeInTheDocument();
    expect(screen.getByText("Paga")).toBeInTheDocument();
    expect(screen.getByText(/não há pagamento pelo aplicativo/i)).toBeInTheDocument();
  });

  it("mostra matrícula e ausência de turma sem criar dados", () => {
    render(<AthleteArea section="perfil" athlete={{ ...athlete, groups: [] }} />);
    expect(screen.getByText("2026000001")).toBeInTheDocument();
    expect(screen.getByText("Nenhuma turma ativa vinculada.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Sair" })).toBeInTheDocument();
  });

  it("informa falha sem apresentar dados da conta", () => {
    render(<AthleteArea section="inicio" athlete={null} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Tente atualizar");
    expect(screen.queryByText(athlete.enrollment)).not.toBeInTheDocument();
  });

  it("aceita apenas seções conhecidas", () => {
    expect(isAthleteSection("mensalidades")).toBe(true);
    expect(isAthleteSection("administracao")).toBe(false);
  });

  it("seleciona o próximo horário local não cancelado, sem destacar treino já iniciado", () => {
    const sessions = [
      { id: "past", groupName: "Turma", date: "2026-11-02", startsAt: "17:30", endsAt: "18:30", location: "Campo", status: "confirmed" as const, reason: "", extraordinary: false },
      { id: "cancelled", groupName: "Turma", date: "2026-11-02", startsAt: "18:15", endsAt: "19:00", location: "Campo", status: "cancelled" as const, reason: "Manutenção", extraordinary: false },
      { id: "next", groupName: "Turma", date: "2026-11-02", startsAt: "18:30", endsAt: "19:30", location: "Campo", status: "confirmed" as const, reason: "", extraordinary: false },
    ];
    expect(selectNextAthleteSession(sessions, new Date("2026-11-02T21:00:00Z"))?.id).toBe("next");
    expect(selectNextAthleteSession(sessions.slice(0, 2), new Date("2026-11-02T21:00:00Z"))).toBeUndefined();
  });
});
