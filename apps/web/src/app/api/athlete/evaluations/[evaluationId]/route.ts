import { NextRequest } from "next/server";
import { evaluationProxy } from "../../../evaluation-proxy";

type Context = { params: Promise<{ evaluationId: string }> };
export async function GET(request: NextRequest, context: Context) {
  return evaluationProxy(request, "athlete", (await context.params).evaluationId);
}
