import type { ReactNode } from "react";
import { redirect } from "next/navigation";
import { requireSession } from "@/lib/auth/session";

export default async function AthleteLayout({ children }: Readonly<{ children: ReactNode }>) {
  const user = await requireSession();
  if (user.role !== "athlete") redirect(user.role === "guardian" ? "/responsavel" : "/");
  return <>{children}</>;
}
