import { NextRequest } from "next/server";
import { evaluationProxy } from "../../../evaluation-proxy";

type Context = { params: Promise<{ evaluationId: string }> };
export async function GET(request: NextRequest, context: Context) {
  return evaluationProxy(request, "owner", (await context.params).evaluationId);
}
export async function PUT(request: NextRequest, context: Context) {
  return evaluationProxy(request, "owner", (await context.params).evaluationId);
}
