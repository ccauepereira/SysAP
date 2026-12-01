import { NextRequest } from "next/server";
import { evaluationProxy } from "../../evaluation-proxy";

export async function GET(request: NextRequest) {
  return evaluationProxy(request, "athlete");
}
