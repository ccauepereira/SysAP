import { redirect } from "next/navigation";
import { BirthdayList, type BirthdayItem } from "@/features/admin/birthdays";
import { getAccessToken } from "@/lib/auth/cookies";
import { requireSession } from "@/lib/auth/session";

export default async function BirthdaysPage() {
  const user = await requireSession();
  if (user.role !== "owner") redirect(user.role === "athlete" ? "/atleta" : "/atletas");
  const token = await getAccessToken();
  let items: BirthdayItem[] | null = null;
  if (token) {
    try {
      const apiUrl = process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080";
      const response = await fetch(`${apiUrl}/v1/organizations/${encodeURIComponent(user.organizationId)}/birthdays`, {
        headers: { Authorization: `Bearer ${token}`, "X-Organization-ID": user.organizationId }, cache: "no-store",
      });
      if (response.ok) {
        const body: unknown = await response.json();
        if (typeof body === "object" && body !== null && "items" in body && Array.isArray(body.items) && body.items.every((item: unknown) => typeof item === "object" && item !== null && "athlete_id" in item && typeof item.athlete_id === "string" && "name" in item && typeof item.name === "string" && "date" in item && typeof item.date === "string" && /^\d{4}-\d{2}-\d{2}$/.test(item.date))) items = body.items as BirthdayItem[];
      }
    } catch { /* Render an availability error without exposing response details. */ }
  }
  return <BirthdayList items={items} />;
}
