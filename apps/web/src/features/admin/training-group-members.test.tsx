import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TrainingGroupMembers } from "./training-group-members";

const refresh = vi.hoisted(() => vi.fn());
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh }) }));

afterEach(() => {
  vi.restoreAllMocks();
  refresh.mockClear();
});

describe("remoção de turma", () => {
  it("does not show the destructive action to a non-owner", () => {
    render(<TrainingGroupMembers groupId="group-1" groupName="Turma teste" canDelete={false} />);

    expect(screen.queryByRole("button", { name: "Excluir turma" })).not.toBeInTheDocument();
  });

  it("reports archiving only after the API confirms it", async () => {
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(true);
    vi.spyOn(global, "fetch").mockResolvedValueOnce(new Response(JSON.stringify({ action: "archived", reason: "history_preserved" }), { status: 200 }));
    render(<TrainingGroupMembers groupId="group-1" groupName="Turma teste" canDelete />);

    fireEvent.click(screen.getByRole("button", { name: "Excluir turma" }));

    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("e sua rotina semanal"));
    expect(await screen.findByRole("status")).toHaveTextContent("Turma arquivada");
    expect(refresh).toHaveBeenCalledOnce();
  });
});
