import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { monthWindow, TrainingCalendarGrid } from "./calendar-grid";

describe("calendário de treinos", () => {
  it("gera janela mensal de seis semanas dentro do limite da API", () => {
    const range = monthWindow(new Date("2026-11-01T12:00:00Z"));
    expect(range.from).toBe("2026-11-01");
    expect(range.to).toBe("2026-12-12");
  });

  it("permite selecionar datas e navegar meses pelo teclado e controles", () => {
    const onDateSelect = vi.fn();
    const onMonthChange = vi.fn();
    render(<TrainingCalendarGrid month={new Date("2026-11-01T12:00:00Z")} selectedDate="2026-11-05" entries={[{ id: "session-1", date: "2026-11-05", status: "cancelled", label: "Sub-17" }]} onDateSelect={onDateSelect} onMonthChange={onMonthChange} />);
    fireEvent.click(screen.getByRole("gridcell", { name: /quinta-feira, 5 de novembro de 2026, Sub-17: cancelado/i }));
    expect(onDateSelect).toHaveBeenCalledWith("2026-11-05");
    fireEvent.click(screen.getByRole("button", { name: "Próximo mês" }));
    expect(onMonthChange).toHaveBeenCalledWith(new Date("2026-12-01T12:00:00Z"));
  });
});
