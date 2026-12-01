import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { InvitationContactCorrection } from "./invitation-contact-correction";

describe("pending invitation contact correction", () => {
  afterEach(() => vi.restoreAllMocks());

  it("confirms correction and warns that earlier activation artifacts are invalid", async () => {
    const fetchSpy = vi.spyOn(global, "fetch").mockResolvedValueOnce(new Response(null, { status: 204 }));
    render(<InvitationContactCorrection invitationId="9e8be76a-43ba-4d75-a69a-2c095c56c9d8" />);
    fireEvent.click(screen.getByRole("button", { name: "Corrigir contato" }));
    fireEvent.change(screen.getByLabelText("E-mail atualizado"), { target: { value: "new@example.test" } });
    fireEvent.change(screen.getByLabelText("Celular atualizado"), { target: { value: "+15555550124" } });
    fireEvent.submit(screen.getByRole("button", { name: "Atualizar contato" }).closest("form")!);

    expect(await screen.findByRole("status")).toHaveTextContent("códigos e provas anteriores foram invalidados");
    expect(fetchSpy).toHaveBeenCalledWith(
      "/api/admin/athlete-invitations/9e8be76a-43ba-4d75-a69a-2c095c56c9d8/contact",
      expect.objectContaining({ method: "PATCH" }),
    );
  });

  it("does not report success when the update result is unknown", async () => {
    vi.spyOn(global, "fetch").mockRejectedValueOnce(new Error("network unavailable"));
    render(<InvitationContactCorrection invitationId="9e8be76a-43ba-4d75-a69a-2c095c56c9d8" />);
    fireEvent.click(screen.getByRole("button", { name: "Corrigir contato" }));
    fireEvent.change(screen.getByLabelText("E-mail atualizado"), { target: { value: "new@example.test" } });
    fireEvent.change(screen.getByLabelText("Celular atualizado"), { target: { value: "+15555550124" } });
    fireEvent.submit(screen.getByRole("button", { name: "Atualizar contato" }).closest("form")!);

    expect(await screen.findByRole("alert")).toHaveTextContent("Atualize a página antes de tentar novamente");
  });
});
