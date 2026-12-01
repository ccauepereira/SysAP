import "server-only";
import { redirect } from "next/navigation";
import { getAccessToken } from "@/lib/auth/cookies";
import { requireSession } from "@/lib/auth/session";

export type AthleteSchedule = { weekday: number; startsAt: string; endsAt: string };
export type AthleteGroup = { id: string; name: string; location: string; schedule: AthleteSchedule[] };
export type AthleteSession = { id: string; groupName: string; date: string; startsAt: string; endsAt: string; location: string; status: "confirmed" | "changed" | "cancelled"; reason: string; extraordinary: boolean };
export type AthleteTrainingNotice = { id: string; groupName: string; date: string; startsAt: string; endsAt: string; location: string; status: "changed" | "cancelled" | "confirmed"; reason: string };
export type AthleteGeneralNotice = { id: string; title: string; body: string };
export type AthleteCharge = { id: string; competence: string; dueDate: string; amountCents: number; status: "pending" | "paid" | "overdue"; paidOn: string | null };
export type Athlete = { name: string; enrollment: string; birthdayToday: boolean; groups: string[]; trainingGroups: AthleteGroup[]; sessions: AthleteSession[]; sessionsStatus: "ready" | "error"; notices: AthleteTrainingNotice[]; noticesStatus: "ready" | "error"; generalNotices: AthleteGeneralNotice[]; generalNoticesStatus: "ready" | "error"; charges: AthleteCharge[]; chargesStatus: "ready" | "error" };

function localDateInFortaleza(): string {
  const parts = new Intl.DateTimeFormat("en-CA", { timeZone: "America/Fortaleza", year: "numeric", month: "2-digit", day: "2-digit" }).formatToParts(new Date());
  const values = Object.fromEntries(parts.filter((part) => part.type !== "literal").map(({ type, value }) => [type, value]));
  return `${values.year}-${values.month}-${values.day}`;
}
function sessionWindow() { const from = localDateInFortaleza(); const end = new Date(`${from}T12:00:00Z`); end.setUTCDate(end.getUTCDate() + 60); return { from, to: end.toISOString().slice(0, 10) }; }
function parseGroups(value: unknown): AthleteGroup[] | null {
  if (!Array.isArray(value)) return null;
  const result: AthleteGroup[] = [];
  for (const item of value) {
    if (typeof item !== "object" || item === null || !("id" in item) || typeof item.id !== "string" || !("name" in item) || typeof item.name !== "string" || !("location" in item) || typeof item.location !== "string" || !("schedule" in item) || !Array.isArray(item.schedule)) return null;
    const schedule: AthleteSchedule[] = [];
    for (const rule of item.schedule) {
      if (typeof rule !== "object" || rule === null || !("weekday" in rule) || typeof rule.weekday !== "number" || !("starts_at" in rule) || typeof rule.starts_at !== "string" || !("ends_at" in rule) || typeof rule.ends_at !== "string") return null;
      schedule.push({ weekday: rule.weekday, startsAt: rule.starts_at, endsAt: rule.ends_at });
    }
    result.push({ id: item.id, name: item.name, location: item.location, schedule });
  }
  return result;
}
function parseSessions(value: unknown): AthleteSession[] | null {
  if (typeof value !== "object" || value === null || !("items" in value) || !Array.isArray(value.items)) return null;
  const result: AthleteSession[] = [];
  for (const item of value.items) {
    if (typeof item !== "object" || item === null || !("session_id" in item) || typeof item.session_id !== "string" || !("training_group_name" in item) || typeof item.training_group_name !== "string" || !("session_date" in item) || typeof item.session_date !== "string" || !("starts_at" in item) || typeof item.starts_at !== "string" || !("ends_at" in item) || typeof item.ends_at !== "string" || !("location" in item) || typeof item.location !== "string" || !("status" in item) || (item.status !== "confirmed" && item.status !== "changed" && item.status !== "cancelled") || !("is_extraordinary" in item) || typeof item.is_extraordinary !== "boolean") return null;
    result.push({ id: item.session_id, groupName: item.training_group_name, date: item.session_date, startsAt: item.starts_at, endsAt: item.ends_at, location: item.location, status: item.status, reason: "reason" in item && typeof item.reason === "string" ? item.reason : "", extraordinary: item.is_extraordinary });
  }
  return result;
}
function parseNotices(value: unknown): AthleteTrainingNotice[] | null {
  if (typeof value !== "object" || value === null || !("items" in value) || !Array.isArray(value.items)) return null;
  const result: AthleteTrainingNotice[] = [];
  for (const item of value.items) {
    if (typeof item !== "object" || item === null || !("id" in item) || typeof item.id !== "string" || !("training_group_name" in item) || typeof item.training_group_name !== "string" || !("session_date" in item) || typeof item.session_date !== "string" || !("starts_at" in item) || typeof item.starts_at !== "string" || !("ends_at" in item) || typeof item.ends_at !== "string" || !("location" in item) || typeof item.location !== "string" || !("status" in item) || (item.status !== "confirmed" && item.status !== "changed" && item.status !== "cancelled") || !("reason" in item) || typeof item.reason !== "string") return null;
    result.push({ id: item.id, groupName: item.training_group_name, date: item.session_date, startsAt: item.starts_at, endsAt: item.ends_at, location: item.location, status: item.status, reason: item.reason });
  }
  return result;
}

function parseGeneralNotices(value: unknown): AthleteGeneralNotice[] | null {
  if (typeof value !== "object" || value === null || !("items" in value) || !Array.isArray(value.items)) return null;
  const result: AthleteGeneralNotice[] = [];
  for (const item of value.items) {
    if (typeof item !== "object" || item === null || !("id" in item) || typeof item.id !== "string" || !("title" in item) || typeof item.title !== "string" || !("body" in item) || typeof item.body !== "string" || !("status" in item) || item.status !== "published") return null;
    result.push({ id: item.id, title: item.title, body: item.body });
  }
  return result;
}

function parseCharges(value: unknown): AthleteCharge[] | null {
  if (typeof value !== "object" || value === null || !("items" in value) || !Array.isArray(value.items)) return null;
  const result: AthleteCharge[] = [];
  for (const item of value.items) {
    if (typeof item !== "object" || item === null || !("id" in item) || typeof item.id !== "string" || !("competence" in item) || typeof item.competence !== "string" || !/^\d{4}-\d{2}$/.test(item.competence) || !("due_date" in item) || typeof item.due_date !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(item.due_date) || !("amount_cents" in item) || typeof item.amount_cents !== "number" || !Number.isSafeInteger(item.amount_cents) || item.amount_cents <= 0 || !("status" in item) || (item.status !== "pending" && item.status !== "paid" && item.status !== "overdue") || !("paid_on" in item) || (item.paid_on !== null && (typeof item.paid_on !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(item.paid_on))) || (item.status === "paid") !== (item.paid_on !== null)) return null;
    result.push({ id: item.id, competence: item.competence, dueDate: item.due_date, amountCents: item.amount_cents, status: item.status, paidOn: item.paid_on });
  }
  return result;
}

export async function getAthlete(): Promise<Athlete | null> {
  const user = await requireSession(); if (user.role !== "athlete") redirect("/");
  try {
    const token = await getAccessToken(); if (!token) return null;
    const apiUrl = process.env.SYSAP_API_BASE_URL || "http://127.0.0.1:8080";
    const headers = { Authorization: `Bearer ${token}`, "X-Organization-ID": user.organizationId };
    const [profileResult, sessionsResult, noticesResult, generalNoticesResult, chargesResult] = await Promise.allSettled([
      fetch(`${apiUrl}/v1/me/athlete`, { headers, cache: "no-store" }),
      (async () => { const window = sessionWindow(); return fetch(`${apiUrl}/v1/me/athlete/training-sessions?from=${window.from}&to=${window.to}`, { headers, cache: "no-store" }); })(),
      fetch(`${apiUrl}/v1/me/athlete/training-notices`, { headers, cache: "no-store" }),
      fetch(`${apiUrl}/v1/me/athlete/general-notices`, { headers, cache: "no-store" }),
      fetch(`${apiUrl}/v1/me/athlete/finance/charges`, { headers, cache: "no-store" }),
    ]);
    if (profileResult.status !== "fulfilled" || !profileResult.value.ok) return null;
    const profileResponse = profileResult.value;
    const body: unknown = await profileResponse.json();
    if (typeof body !== "object" || body === null || !("name" in body) || typeof body.name !== "string" || !("enrollment_number" in body) || typeof body.enrollment_number !== "string" || !/^\d{10}$/.test(body.enrollment_number) || !("groups" in body) || !Array.isArray(body.groups) || !body.groups.every((group: unknown) => typeof group === "string")) return null;
    if (!("birthday_today" in body) || typeof body.birthday_today !== "boolean") return null;
    const groups = parseGroups("training_groups" in body ? body.training_groups : []); if (!groups) return null;
    const parseSecondary = async <T>(result: PromiseSettledResult<Response>, parse: (value: unknown) => T | null): Promise<T | null> => {
      if (result.status !== "fulfilled" || !result.value.ok) return null;
      try { return parse(await result.value.json()); } catch { return null; }
    };
    const [sessions, notices, generalNotices, charges] = await Promise.all([
      parseSecondary(sessionsResult, parseSessions),
      parseSecondary(noticesResult, parseNotices),
      parseSecondary(generalNoticesResult, parseGeneralNotices),
      parseSecondary(chargesResult, parseCharges),
    ]);
    return { name: body.name, enrollment: body.enrollment_number, birthdayToday: body.birthday_today, groups: body.groups, trainingGroups: groups, sessions: sessions ?? [], sessionsStatus: sessions ? "ready" : "error", notices: notices ?? [], noticesStatus: notices ? "ready" : "error", generalNotices: generalNotices ?? [], generalNoticesStatus: generalNotices ? "ready" : "error", charges: charges ?? [], chargesStatus: charges ? "ready" : "error" };
  } catch { return null; }
}
