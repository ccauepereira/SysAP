import { financeProxy } from "../../proxy";

export async function POST(request: Request, context: { params: Promise<{ chargeId: string }> }) {
  return financeProxy(request, "payment", (await context.params).chargeId);
}
