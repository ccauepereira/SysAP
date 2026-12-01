export type Evaluation = {
  id: string;
  athlete_id: string;
  occurrence_id: string;
  version: number;
  grades: (number | null)[];
  average: number | null;
  classification: "red" | "yellow" | "dark_green" | "light_green" | "special" | null;
  feedback: string;
  changed_at: string;
};

export type EvaluationSummary = Pick<Evaluation, "id" | "average" | "classification"> & {
  session_date: string;
  training_group_name: string;
};

export function isEvaluationSummary(value: unknown): value is EvaluationSummary {
  if (typeof value !== "object" || value === null) return false;
  const v = value as Record<string, unknown>;
  const grade = v.average === null || (typeof v.average === "number" && Number.isFinite(v.average) && v.average >= 0 && v.average <= 10 && Math.abs(v.average * 10 - Math.round(v.average * 10)) < 1e-8);
  return typeof v.id === "string" && typeof v.session_date === "string" && /^\d{4}-\d{2}-\d{2}$/.test(v.session_date) &&
    typeof v.training_group_name === "string" && grade && ["red", "yellow", "dark_green", "light_green", "special", null].includes(v.classification as string | null);
}

export function isEvaluation(value: unknown): value is Evaluation {
  if (typeof value !== "object" || value === null) return false;
  const v = value as Record<string, unknown>;
  const grade = (n: unknown) => n === null || (typeof n === "number" && Number.isFinite(n) && n >= 0 && n <= 10 && Math.abs(n * 10 - Math.round(n * 10)) < 1e-8);
  return typeof v.id === "string" && typeof v.athlete_id === "string" && typeof v.occurrence_id === "string" &&
    Number.isSafeInteger(v.version) && (v.version as number) > 0 && Array.isArray(v.grades) && v.grades.length === evaluationAttributes.length && v.grades.every(grade) &&
    grade(v.average) && ["red", "yellow", "dark_green", "light_green", "special", null].includes(v.classification as string | null) &&
    typeof v.feedback === "string" && typeof v.changed_at === "string";
}

// Empty input is an absent grade; zero is explicitly present.
export function parseEvaluationGrade(value: string): number | null | undefined {
  if (value.trim() === "") return null;
  const normalized = value.trim().replace(",", ".");
  if (!/^(?:[0-9](?:\.[0-9])?|10(?:\.0)?)$/.test(normalized)) return undefined;
  return Number(normalized);
}

export const evaluationClassLabel: Record<NonNullable<Evaluation["classification"]>, string> = {
  red: "Vermelho", yellow: "Amarelo", dark_green: "Verde escuro", light_green: "Verde claro", special: "Especial",
};
// The positions are the API and persisted-array contract; never reorder them.
export const evaluationAttributes = [
  "Passe", "Controle de bola", "Finalização", "Drible", "Posicionamento",
  "Tomada de decisão", "Velocidade e agilidade", "Resistência",
  "Foco e reação aos erros", "Trabalho em equipe",
] as const;

export const evaluationClassRange: Record<NonNullable<Evaluation["classification"]>, string> = {
  red: "0 a 4,5", yellow: "4,6 a 6,9", dark_green: "7,0 a 8,4", light_green: "8,5 a 9,9", special: "10,0",
};
