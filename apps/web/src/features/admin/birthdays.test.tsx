import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { BirthdayList } from "./birthdays";

describe("aniversariantes", () => {
  it("distingue indisponibilidade, lista vazia e resultados", () => {
    const { rerender } = render(<BirthdayList items={null} />);
    expect(screen.getByRole("alert")).toBeInTheDocument();
    rerender(<BirthdayList items={[]} />);
    expect(screen.getByText("Nenhum aniversariante nos próximos 30 dias.")).toBeInTheDocument();
    rerender(<BirthdayList items={[{ athlete_id: "fixture", name: "Pessoa Exemplo", date: "2026-12-01" }]} />);
    expect(screen.getByText("Pessoa Exemplo")).toBeInTheDocument();
    expect(screen.getByText(/01\/12\/2026/)).toBeInTheDocument();
  });
});
