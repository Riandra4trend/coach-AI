import { APIError } from "./api";
import type { CalendarEvent, Citation, Training } from "./types";

// Shapes mirror services/api/internal/curriculum (model.go, planner.go, schedule.go).
export type CurriculumStatus = "DRAFT" | "ACTIVE" | "COMPLETED" | "ARCHIVED";
export type CurriculumOrigin = "AI_GENERATED" | "COACH_CREATED";
export type TrainingLoad = "LOW" | "MEDIUM" | "HIGH" | "RECOVERY";
export const trainingLoads: TrainingLoad[] = ["LOW", "MEDIUM", "HIGH", "RECOVERY"];
export const curriculumStatuses: CurriculumStatus[] = ["ACTIVE", "DRAFT", "COMPLETED", "ARCHIVED"];

export type Outline = { title: string; objective: string; training_load: TrainingLoad };
export type LinkedSession = {
  id: string; block_id: string; title: string; status: Training["status"]; training_load: string;
  duration_minutes: number; outline_index: number | null; event_id: string | null; scheduled_at: string | null; linked_at: string;
  /** The training session's version, quoted when approving it. */
  version: number;
};
export type FocusKey = "technical_focus" | "tactical_focus" | "physical_focus" | "psychological_focus" | "social_focus";
export type Block = {
  id: string; sequence: number; title: string; start_date: string; end_date: string;
  session_outlines: Outline[]; assessment: string; success_indicators: string[]; sessions: LinkedSession[];
} & Record<FocusKey, string>;
export type Curriculum = {
  id: string; organization_id: string; team_id: string; title: string; description: string;
  status: CurriculumStatus; origin: CurriculumOrigin; start_date: string; end_date: string;
  development_objectives: string[]; focus: string; rationale: string; notes: string; sessions_per_week: number;
  version: number; created_by: string | null; created_at: string; updated_at: string;
  approved_by: string | null; approved_at: string | null; approved_version: number | null;
  block_count: number; session_count: number;
};
export type CurriculumDetail = Curriculum & { blocks: Block[]; citations: Citation[] };
export type GeneratedCurriculum = CurriculumDetail & { warnings: string[] };
export type SessionDraft = { training: Training; link: LinkedSession; citations: Citation[]; warnings: string[] };

/** A block as the API accepts it: an id keeps an existing block, no id creates one. */
export type BlockInput = {
  id?: string; title: string; start_date: string; end_date: string; session_outlines: Outline[];
  assessment: string; success_indicators: string[];
} & Record<FocusKey, string>;

export type SlotStatus = "READY" | "CONFLICT" | "BLOCKED" | "SCHEDULED" | "COMPLETED";
export type Conflict = { kind: "TEAM_EVENT" | "FACILITY"; event_id?: string; title: string; event_type: string; starts_at: string; ends_at: string };
export type Slot = {
  training_id: string; title: string; block_id: string; block_sequence: number; block_title: string;
  training_status: string; training_load: string; duration_minutes: number; date: string; weekday: string;
  starts_at: string; ends_at: string; facility_id: string | null; location: string; status: SlotStatus;
  event_id: string | null; conflicts: Conflict[]; warnings: string[]; message: string;
};
export type Unplaced = {
  training_id: string; title: string; block_id: string; block_sequence: number; block_title: string;
  training_status: string; reason: "NOT_APPROVED" | "NO_TRAINING_DAY" | "UNAVAILABLE" | "COMPLETED"; message: string;
};
export type SkippedDay = { date: string; weekday: string; reason: "MATCH_DAY" | "SKIP_DATE"; detail: string };
export type MatchDay = { date: string; weekday: string; detail: string };
export type SchedulePreview = {
  curriculum_id: string; version: number; curriculum_status: CurriculumStatus; timezone: string; start_time: string;
  facility_id: string | null; location: string; can_confirm: boolean; notice: string;
  slots: Slot[]; unplaced: Unplaced[]; skipped_days: SkippedDay[]; match_days: MatchDay[];
};
export type ScheduleResult = { items: CalendarEvent[]; warnings: string[] };

export const lengthOptions = [
  { value: "2_WEEKS", label: "2 weeks", weeks: 2 },
  { value: "4_WEEKS", label: "4 weeks", weeks: 4 },
  { value: "6_WEEKS", label: "6 weeks", weeks: 6 },
  { value: "8_WEEKS", label: "8 weeks", weeks: 8 },
  { value: "12_WEEKS", label: "12 weeks", weeks: 12 },
  { value: "HALF_SEASON", label: "Half season (20 weeks, 2-4 week blocks)", weeks: 20 },
  { value: "FULL_SEASON", label: "Full season (40 weeks, 2-4 week blocks)", weeks: 40 },
] as const;

export const focusAreas: { key: FocusKey; label: string }[] = [
  { key: "technical_focus", label: "Technical" },
  { key: "tactical_focus", label: "Tactical" },
  { key: "physical_focus", label: "Physical" },
  { key: "psychological_focus", label: "Psychological" },
  { key: "social_focus", label: "Social" },
];

// Server limits from model.go, checked early so the coach sees the problem before saving.
export const limits = { title: 200, description: 4000, objective: 300, objectives: 20, focus: 1000, notes: 2000, rationale: 4000, outlines: 30, blocks: 60, spanDays: 371 };

// Mirrors services/api/internal/auth/policy.go so controls can be hidden; the API still enforces every rule.
const rolePermissions: Record<string, string[]> = {
  OWNER: ["training:write", "training:approve", "calendar:write", "ai:use"],
  ACADEMY_ADMIN: ["training:write", "training:approve", "calendar:write", "ai:use"],
  TECHNICAL_DIRECTOR: ["training:write", "training:approve", "calendar:write", "ai:use"],
  HEAD_COACH: ["training:write", "training:approve", "calendar:write", "ai:use"],
  ASSISTANT_COACH: ["training:write", "ai:use"],
  ANALYST: ["ai:use"],
  STRENGTH_COACH: ["training:write", "ai:use"],
  TEAM_MANAGER: ["calendar:write"],
};
export type Permissions = { write: boolean; approve: boolean; schedule: boolean; ai: boolean };
export function permissionsFor(role?: string): Permissions {
  const granted = rolePermissions[role ?? ""] ?? [];
  return {
    write: granted.includes("training:write"),
    approve: granted.includes("training:approve"),
    schedule: granted.includes("calendar:write"),
    ai: granted.includes("ai:use"),
  };
}

export function hasStatus(error: unknown, status: number): boolean { return error instanceof APIError && error.status === status; }

export function statusLabel(status: string): string {
  return ({ DRAFT: "Draft", ACTIVE: "Active", COMPLETED: "Completed", ARCHIVED: "Archived", APPROVED: "Approved", SCHEDULED: "Scheduled", CANCELLED: "Cancelled", READY: "Ready", CONFLICT: "Conflict", BLOCKED: "Blocked" } as Record<string, string>)[status] ?? status;
}
/** Badge tone: green for live plans, amber for anything that still needs a decision. */
export function statusTone(status: string): string {
  if (status === "ACTIVE" || status === "APPROVED" || status === "SCHEDULED" || status === "READY") return "green";
  if (status === "DRAFT" || status === "CONFLICT" || status === "BLOCKED") return "amber";
  if (status === "CANCELLED") return "red";
  return "";
}
export function originLabel(origin: string): string { return origin === "AI_GENERATED" ? "AI draft" : "Coach"; }

/** A cancelled or archived session no longer fills its outline; the server lets a new one take its place. */
export function liveSession(session: LinkedSession): boolean { return session.status !== "CANCELLED" && session.status !== "ARCHIVED"; }

export type OutlineTarget = { block: Block; index: number; outline: Outline };
/** Outlines without a live session, in block order: what drafting every session would draft. */
export function emptyOutlines(blocks: Block[]): OutlineTarget[] {
  return blocks.flatMap((block) => {
    const taken = new Set(block.sessions.filter(liveSession).map((session) => session.outline_index));
    return block.session_outlines.flatMap((outline, index) => (taken.has(index) ? [] : [{ block, index, outline }]));
  });
}
export function sessionCount(count: number): string { return count === 1 ? "1 session" : `${count} sessions`; }
export function loadLabel(load: string): string { return load ? load.charAt(0) + load.slice(1).toLowerCase() : ""; }

// Calendar dates ------------------------------------------------------------------
// Curriculum dates are plain YYYY-MM-DD days in the organization's zone. They are handled as UTC
// midnights so formatting and arithmetic never shift them by a time-zone offset.

function utcDay(date: string): Date {
  const [year, month, day] = date.split("-").map(Number);
  return new Date(Date.UTC(year, (month || 1) - 1, day || 1));
}
const pad = (value: number) => String(value).padStart(2, "0");
function isoDay(date: Date): string { return `${date.getUTCFullYear()}-${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())}`; }

export function isDate(value: string): boolean { return /^\d{4}-\d{2}-\d{2}$/.test(value) && isoDay(utcDay(value)) === value; }
export function addDays(date: string, days: number): string {
  const next = utcDay(date);
  next.setUTCDate(next.getUTCDate() + days);
  return isoDay(next);
}
export function daysBetween(from: string, to: string): number { return Math.round((utcDay(to).getTime() - utcDay(from).getTime()) / 86400000); }
/** "Mon 5 Oct 2026" */
export function formatDay(date: string, withYear = true): string {
  return new Intl.DateTimeFormat(undefined, { weekday: "short", day: "numeric", month: "short", ...(withYear ? { year: "numeric" } : {}), timeZone: "UTC" }).format(utcDay(date));
}
export function formatRange(start: string, end: string): string {
  const sameYear = start.slice(0, 4) === end.slice(0, 4);
  return `${formatDay(start, !sameYear)} – ${formatDay(end)}`;
}
export function weeksLabel(start: string, end: string): string {
  const days = daysBetween(start, end) + 1;
  if (days % 7 === 0) return days === 7 ? "1 week" : `${days / 7} weeks`;
  return days === 1 ? "1 day" : `${days} days`;
}
/** Monday on or after the date, where coaches usually start a training week. */
export function nextMonday(date: string): string {
  const weekday = utcDay(date).getUTCDay();
  return addDays(date, (8 - weekday) % 7);
}

const weekdayNames = ["SUNDAY", "MONDAY", "TUESDAY", "WEDNESDAY", "THURSDAY", "FRIDAY", "SATURDAY"];
/** Matches defaultSessionsPerWeek on the server: distinct recognised training days, or 2. */
export function trainingDayCount(days: string[]): number {
  const known = new Set(days.map((day) => day.trim().toUpperCase()).filter((day) => weekdayNames.includes(day)));
  return known.size || 2;
}

/** Weekly blocks covering start..end; the last block ends with the curriculum. */
export function weeklyBlocks(start: string, end: string): BlockInput[] {
  const blocks: BlockInput[] = [];
  for (let day = start, week = 1; daysBetween(day, end) >= 0 && blocks.length < limits.blocks; day = addDays(day, 7), week++) {
    const last = addDays(day, 6);
    blocks.push(emptyBlock(`Week ${week}`, day, daysBetween(last, end) < 0 ? end : last));
  }
  return blocks;
}
export function emptyBlock(title: string, start: string, end: string): BlockInput {
  return {
    title, start_date: start, end_date: end, technical_focus: "", tactical_focus: "", physical_focus: "",
    psychological_focus: "", social_focus: "", session_outlines: [], assessment: "", success_indicators: [],
  };
}

// Instants in the organization's zone ------------------------------------------------

function zoneParts(instant: Date, timezone: string) {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone: timezone, hourCycle: "h23", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit",
  }).formatToParts(instant);
  const get = (type: string) => Number(parts.find((part) => part.type === type)?.value ?? 0);
  return { year: get("year"), month: get("month"), day: get("day"), hour: get("hour"), minute: get("minute"), second: get("second") };
}
function offsetMinutes(instant: Date, timezone: string): number {
  const p = zoneParts(instant, timezone);
  return Math.round((Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second) - Math.floor(instant.getTime() / 1000) * 1000) / 60000);
}
function offsetText(offset: number): string {
  const absolute = Math.abs(offset);
  return `${offset < 0 ? "-" : "+"}${pad(Math.floor(absolute / 60))}:${pad(absolute % 60)}`;
}

/** Today's date as the academy's clock shows it. */
export function todayIn(timezone: string, now: number): string {
  const p = zoneParts(new Date(now), timezone);
  return `${p.year}-${pad(p.month)}-${pad(p.day)}`;
}
/** An instant → "HH:mm" on the academy's clock. */
export function clockIn(value: string, timezone: string): string {
  const p = zoneParts(new Date(value), timezone);
  return `${pad(p.hour)}:${pad(p.minute)}`;
}
/** An instant → its YYYY-MM-DD date in the academy's zone. */
export function dateIn(value: string, timezone: string): string {
  const p = zoneParts(new Date(value), timezone);
  return `${p.year}-${pad(p.month)}-${pad(p.day)}`;
}
/** "Tue 6 Oct 2026, 17:30" in the academy's zone. */
export function formatInstant(value: string, timezone: string): string {
  return `${formatDay(dateIn(value, timezone))}, ${clockIn(value, timezone)}`;
}
/** A date and wall-clock time in the academy's zone → RFC 3339 with that zone's offset. */
export function zonedRFC3339(date: string, time: string, timezone: string): string {
  const [year, month, day] = date.split("-").map(Number);
  const [hour, minute] = time.split(":").map(Number);
  const wall = Date.UTC(year, month - 1, day, hour, minute);
  // Two passes settle the offset around daylight-saving changes.
  let offset = offsetMinutes(new Date(wall), timezone);
  offset = offsetMinutes(new Date(wall - offset * 60000), timezone);
  return `${date}T${pad(hour)}:${pad(minute)}:00${offsetText(offset)}`;
}
/** Milliseconds since the epoch → RFC 3339 with the academy's offset at that instant. */
export function instantRFC3339(ms: number, timezone: string): string {
  const instant = new Date(Math.floor(ms / 1000) * 1000);
  const p = zoneParts(instant, timezone);
  return `${p.year}-${pad(p.month)}-${pad(p.day)}T${pad(p.hour)}:${pad(p.minute)}:${pad(p.second)}${offsetText(offsetMinutes(instant, timezone))}`;
}

/** Splits a textarea into list items, one per line. */
export function listLines(value: string): string[] { return value.split("\n").map((line) => line.trim()).filter(Boolean); }

/** A question for the AI coach page, which only prefills it; the coach decides whether to send. */
export function blockPrompt(curriculum: Pick<Curriculum, "title">, block: Block, teamName: string): string {
  const focuses = focusAreas.map((area) => block[area.key] ? `${area.label.toLowerCase()}: ${block[area.key]}` : "").filter(Boolean).join("; ");
  return `${teamName || "My team"} is in block ${block.sequence} "${block.title}" (${formatRange(block.start_date, block.end_date)}) of the curriculum "${curriculum.title}".${focuses ? ` Focus: ${focuses}.` : ""} What should I prioritise in this block's sessions, and how do I check progress?`.slice(0, 1800);
}
