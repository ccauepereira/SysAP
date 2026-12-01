import { financeProxy } from "../../proxy";

export async function PUT(request: Request, context: { params: Promise<{ athleteId: string }> }) {
  return financeProxy(request, "settings", (await context.params).athleteId);
}
