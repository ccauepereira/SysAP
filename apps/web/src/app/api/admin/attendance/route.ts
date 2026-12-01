import { NextRequest } from "next/server";
import { attendanceProxy } from "@/app/api/attendance-proxy";

export function GET(request: NextRequest) { return attendanceProxy(request, "admin"); }
export function POST(request: NextRequest) { return attendanceProxy(request, "admin"); }
