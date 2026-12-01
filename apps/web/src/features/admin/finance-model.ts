export type FinanceCharge = {
  id: string;
  athlete_id: string;
  competence: string;
  due_date: string;
  amount_cents: number;
  status: "pending" | "paid" | "overdue";
  paid_on: string | null;
  paid_by_membership_id: string | null;
};

export function parseCents(input: string): number | null {
  const match = /^(\d+)(?:[,.](\d{1,2}))?$/.exec(input.trim());
  if (!match) return null;
  const whole = Number(match[1]);
  const cents = whole * 100 + Number((match[2] ?? "").padEnd(2, "0"));
  return Number.isSafeInteger(whole) && Number.isSafeInteger(cents) && cents > 0 ? cents : null;
}

export function formatCents(cents: number): string {
  return `R$ ${Math.floor(cents / 100).toLocaleString("pt-BR")},${String(cents % 100).padStart(2, "0")}`;
}

export function isFinanceCharge(value: unknown): value is FinanceCharge {
  if (typeof value !== "object" || value === null) return false;
  const c = value as Record<string, unknown>;
  return typeof c.id === "string" && uuidPattern.test(c.id) && typeof c.athlete_id === "string" && uuidPattern.test(c.athlete_id)
    && typeof c.competence === "string" && /^\d{4}-(0[1-9]|1[0-2])$/.test(c.competence)
    && typeof c.due_date === "string" && /^\d{4}-\d{2}-\d{2}$/.test(c.due_date)
    && typeof c.amount_cents === "number" && Number.isSafeInteger(c.amount_cents) && c.amount_cents > 0
    && (c.status === "pending" || c.status === "paid" || c.status === "overdue")
    && (c.paid_on === null || (typeof c.paid_on === "string" && /^\d{4}-\d{2}-\d{2}$/.test(c.paid_on)))
    && (c.paid_by_membership_id === null || (typeof c.paid_by_membership_id === "string" && uuidPattern.test(c.paid_by_membership_id)))
    && ((c.paid_on === null) === (c.paid_by_membership_id === null))
    && ((c.status === "paid") === (c.paid_on !== null));
}

export const uuidPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
