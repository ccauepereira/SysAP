import { NextRequest } from "next/server";
import { attendanceProxy } from "@/app/api/attendance-proxy";

export function POST(request: NextRequest) { return attendanceProxy(request, "open"); }
