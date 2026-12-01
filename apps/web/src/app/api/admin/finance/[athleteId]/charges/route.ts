import { financeProxy } from "../../proxy";

type Context = { params: Promise<{ athleteId: string }> };
export async function GET(request: Request, context: Context) { return financeProxy(request, "charges", (await context.params).athleteId); }
export async function POST(request: Request, context: Context) { return financeProxy(request, "charges", (await context.params).athleteId); }
