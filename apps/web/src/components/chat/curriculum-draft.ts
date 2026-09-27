import type { QueryClient } from "@tanstack/react-query";
import { api, orgPath } from "../../lib/api";
import { isDate, lengthOptions, limits, nextMonday, type GeneratedCurriculum } from "../../lib/curriculum";
import type { CurriculumSuggestion } from "../../lib/types";
import { focusFits } from "../curriculum/generate-form";

// When the coach asks for a plan over several weeks, the chat answers briefly and hands the plan
// to the curriculum generator: the server sends a curriculum_suggestion, the page drafts the
// curriculum from it and links the draft back to the answer that proposed it.

export type DraftState =
  | { status: "pending" }
  | { status: "ready"; curriculumId: string; warnings: string[]; linkError: unknown }
  | { status: "failed"; error: unknown };

/** The suggestion from an SSE event or stored metadata, or undefined when it cannot be drafted as is. */
export function readSuggestion(value: unknown): CurriculumSuggestion | undefined {
  if (!value || typeof value !== "object") return undefined;
  const item = value as Record<string, unknown>;
  const option = lengthOptions.find((candidate) => candidate.value === item.length);
  const focus = typeof item.focus === "string" ? item.focus.trim() : "";
  const start = typeof item.start_date === "string" ? item.start_date : "";
  if (!option || !focusFits(focus) || !isDate(start)) return undefined;
  const perWeek = Number(item.sessions_per_week);
  return {
    length: option.value,
    weeks: option.weeks,
    label: typeof item.label === "string" && item.label.trim() ? item.label.trim() : option.label,
    focus: focus.slice(0, 500),
    start_date: start,
    // 0 lets the server use the team's training days.
    sessions_per_week: Number.isInteger(perWeek) && perWeek >= 0 && perWeek <= 7 ? perWeek : 0,
    notes: typeof item.notes === "string" ? item.notes.trim() : "",
  };
}

/**
 * The suggestion as it can be drafted today. The server never updates a stored suggestion, so a
 * start date that has passed since the answer was written moves to the coming Monday; the
 * generator would reject one more than four weeks old.
 */
export function upcomingStart(suggestion: CurriculumSuggestion, today: string): CurriculumSuggestion {
  return suggestion.start_date < today ? { ...suggestion, start_date: nextMonday(today) } : suggestion;
}

export type AnswerRef = { conversationId: string; messageId: string };

/**
 * The Curriculum page with its Generate dialog open and prefilled from the suggestion, including
 * the chat analysis as notes. With the stored answer, a draft made there is linked back to it.
 */
export function curriculumHref(suggestion: CurriculumSuggestion, answer?: AnswerRef): string {
  const query = new URLSearchParams({ generate: "1", length: suggestion.length, start_date: suggestion.start_date });
  if (suggestion.sessions_per_week > 0) query.set("sessions_per_week", String(suggestion.sessions_per_week));
  query.set("focus", suggestion.focus);
  if (suggestion.notes) query.set("notes", suggestion.notes.slice(0, limits.notes));
  if (answer) {
    query.set("conversation", answer.conversationId);
    query.set("message", answer.messageId);
  }
  return `/curriculum?${query}`;
}

/** Records on the answer the curriculum drafted from its suggestion. */
export function linkCurriculum(organizationId: string, answer: AnswerRef, curriculumId: string): Promise<unknown> {
  return api(orgPath(organizationId, `/conversations/${answer.conversationId}/messages/${answer.messageId}/curriculum`), {
    method: "POST", body: { curriculum_id: curriculumId },
  });
}

const lengthPhrases: Record<string, string> = {
  "2_WEEKS": "a 2-week", "4_WEEKS": "a 4-week", "6_WEEKS": "a 6-week", "8_WEEKS": "an 8-week", "12_WEEKS": "a 12-week",
  HALF_SEASON: "a half-season", FULL_SEASON: "a full-season",
};
/** "an 8-week", for "Drafting an 8-week curriculum". */
export function lengthPhrase(suggestion: CurriculumSuggestion): string {
  return lengthPhrases[suggestion.length] ?? `a ${suggestion.weeks}-week`;
}

export type DraftTarget = { organizationId: string; conversationId: string; messageId: string; teamId: string };

// Drafting takes minutes and keeps running when the coach opens another page of the app, so the
// running drafts live here rather than in page state: a remounted page shows their progress and
// can never start a second draft for the same answer.
const running = new Map<string, Promise<DraftState>>();

export function runningDrafts(): ReadonlyMap<string, Promise<DraftState>> { return running; }

/** Drafts the curriculum for one answer, or returns the draft already running for it. Never rejects. */
export function draftCurriculum(cache: QueryClient, target: DraftTarget, suggestion: CurriculumSuggestion): Promise<DraftState> {
  const existing = running.get(target.messageId);
  if (existing) return existing;
  const promise = generate(cache, target, suggestion).finally(() => running.delete(target.messageId));
  running.set(target.messageId, promise);
  return promise;
}

async function generate(cache: QueryClient, target: DraftTarget, suggestion: CurriculumSuggestion): Promise<DraftState> {
  let curriculum: GeneratedCurriculum;
  try {
    curriculum = await api<GeneratedCurriculum>(orgPath(target.organizationId, "/curricula/generate"), {
      method: "POST",
      body: {
        team_id: target.teamId, start_date: suggestion.start_date, length: suggestion.length,
        sessions_per_week: suggestion.sessions_per_week, focus: suggestion.focus, title: "",
        notes: suggestion.notes.slice(0, limits.notes),
      },
    });
  } catch (error) {
    return { status: "failed", error };
  }
  // The draft exists from here on. A failed link only loses the shortcut on this answer after a
  // reload, so it is reported next to the link instead of as a failure.
  let linkError: unknown = null;
  try {
    await linkCurriculum(target.organizationId, target, curriculum.id);
  } catch (error) {
    linkError = error;
  }
  // Refreshes the conversation (which now carries curriculum_id) and the curriculum lists.
  void cache.invalidateQueries();
  return { status: "ready", curriculumId: curriculum.id, warnings: curriculum.warnings ?? [], linkError };
}
