import { redirect } from "next/navigation";
import { GuardianPortal } from "@/features/guardian/guardian-portal";
import { requireSession } from "@/lib/auth/session";

export default async function GuardianPage() {
  const user = await requireSession();
  if (user.role !== "guardian") redirect(user.role === "athlete" ? "/atleta" : "/");
  return <GuardianPortal guardianName={user.name} />;
}
