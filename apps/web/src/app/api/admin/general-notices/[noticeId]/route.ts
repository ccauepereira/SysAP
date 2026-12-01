import { NextRequest } from "next/server";
import { generalNoticesRequest } from "../../general-notices";

export async function PUT(request: NextRequest, context: { params: Promise<{ noticeId: string }> }) {
  const { noticeId } = await context.params;
  return generalNoticesRequest(request, noticeId);
}
