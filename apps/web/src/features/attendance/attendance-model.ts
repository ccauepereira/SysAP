export type AttendanceStatus = "present" | "absent" | "excused";
export type AttendanceRosterEntry = { athlete_profile_id: string; name: string; status: AttendanceStatus | null; version: number | null };
export type AttendanceOpen = { occurrence_id: string; original_start: string; roster: AttendanceRosterEntry[] };
export type AttendanceDecision = { occurrence_id: string; training_group_id: string; session_date: string; athlete_profile_id: string; status: AttendanceStatus; version: number; original_start: string };
export type AttendanceOccurrence = { session_id: string; training_group_id: string; training_group_name: string; session_date: string; starts_at: string; status: "confirmed" | "changed" | "cancelled" };

export function attendanceStatusLabel(status: AttendanceStatus | null): string {
  switch (status) { case "present": return "Presente"; case "absent": return "Falta"; case "excused": return "Justificada"; default: return "Não registrada"; }
}
const object = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null && !Array.isArray(value);
const status = (value: unknown): value is AttendanceStatus => value === "present" || value === "absent" || value === "excused";
export function parseAttendanceRoster(value: unknown): AttendanceRosterEntry[] {
  if (!Array.isArray(value)) throw new Error("invalid roster");
  return value.map((item: unknown) => {
    if (!object(item) || typeof item.athlete_profile_id !== "string" || typeof item.name !== "string" || !(item.status === null || status(item.status)) || !(item.version === null || (Number.isSafeInteger(item.version) && (item.version as number) > 0)) || (item.status === null) !== (item.version === null)) throw new Error("invalid roster entry");
    return item as AttendanceRosterEntry;
  });
}
export function parseAttendanceOpen(value: unknown): AttendanceOpen {
  if (!object(value) || typeof value.occurrence_id !== "string" || typeof value.original_start !== "string") throw new Error("invalid occurrence");
  return { occurrence_id: value.occurrence_id, original_start: value.original_start, roster: parseAttendanceRoster(value.roster) };
}
export function parseAttendanceDecisions(value: unknown): AttendanceDecision[] {
  if (!Array.isArray(value)) throw new Error("invalid attendance history");
  return value.map((item: unknown) => {
    if (!object(item) || typeof item.occurrence_id !== "string" || typeof item.training_group_id !== "string" || typeof item.session_date !== "string" || typeof item.athlete_profile_id !== "string" || !status(item.status) || typeof item.original_start !== "string" || !Number.isSafeInteger(item.version) || (item.version as number) < 1) throw new Error("invalid attendance decision");
    return item as AttendanceDecision;
  });
}
export function attendanceDate(value: string): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "Data indisponível";
  return new Intl.DateTimeFormat("pt-BR", { timeZone: "America/Fortaleza", dateStyle: "short", timeStyle: "short" }).format(date);
}
