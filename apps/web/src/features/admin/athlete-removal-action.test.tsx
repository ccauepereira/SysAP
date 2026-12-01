import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { AthleteRemovalAction } from "./athlete-removal-action";

const refresh = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh }) }));

afterEach(() => {
  vi.restoreAllMocks();
  refresh.mockClear();
});

it("explica o bloqueio financeiro sem confirmar remoção", async () => {
  vi.spyOn(window, "confirm").mockReturnValue(true);
  vi.spyOn(global, "fetch").mockResolvedValueOnce(new Response(JSON.stringify({ error: { code: "financial_history_blocks_removal" } }), { status: 409 }));
  render(<AthleteRemovalAction athleteId="synthetic" name="Atleta fictício" enrollment="0000000001" />);
  fireEvent.click(screen.getByRole("button", { name: "Excluir / arquivar atleta" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("registros financeiros");
  expect(screen.queryByRole("status")).not.toBeInTheDocument();
  expect(refresh).not.toHaveBeenCalled();
});
