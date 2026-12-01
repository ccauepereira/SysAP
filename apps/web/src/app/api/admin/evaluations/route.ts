import { NextRequest } from "next/server";
import { evaluationProxy } from "../../evaluation-proxy";

export async function POST(request: NextRequest) {
  return evaluationProxy(request, "owner");
}
