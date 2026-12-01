import { NextRequest } from "next/server";
import { generalNoticesRequest } from "../general-notices";

export async function GET(request: NextRequest) {
  return generalNoticesRequest(request);
}

export async function POST(request: NextRequest) {
  return generalNoticesRequest(request);
}
