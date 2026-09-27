import type { CalendarEvent } from "../../lib/types";
import {
  clockIn, daysBetween, formatDay, formatRange, isDate, zonedRFC3339,
  type Block, type SchedulePreview, type Slot,
} from "../../lib/curriculum";

// The schedule page's model. The preview proposes a day for each approved session; the coach
// moves sessions on the planner board, and these helpers turn the board into the slots the
// confirm endpoint takes, flagging what the page can already tell will fail.

export type RowChoice = { include: boolean; date: string; time: string };

/**
 * A session the coach can place: approved and not yet on the calendar. `slot` is the preview's
 * proposal; a session the preview could not fit into its block has none, and starts off the board.
 */
export type PlanItem = {
  trainingId: string; title: string; block: Block; duration: number; load: string; slot?: Slot;
};

/** A preview slot the coach can still send: an approved session that is not on the calendar. */
export function selectable(slot: Slot): boolean {
  return (slot.status === "READY" || slot.status === "CONFLICT") && slot.training_status === "APPROVED";
}

export function planItems(preview: SchedulePreview, blocks: Block[]): PlanItem[] {
  const byId = new Map(blocks.map((block) => [block.id, block]));
  const items: PlanItem[] = [];
  for (const slot of preview.slots) {
    const block = byId.get(slot.block_id);
    if (!block || !selectable(slot)) continue;
    items.push({ trainingId: slot.training_id, title: slot.title, block, duration: slot.duration_minutes, load: slot.training_load, slot });
  }
  // Approved sessions without a free training day can still go on any other day of their block.
  for (const item of preview.unplaced) {
    const block = byId.get(item.block_id);
    const session = block?.sessions.find((linked) => linked.id === item.training_id);
    if (!block || !session || item.reason !== "NO_TRAINING_DAY" || item.training_status !== "APPROVED") continue;
    items.push({ trainingId: item.training_id, title: item.title, block, duration: session.duration_minutes, load: session.training_load });
  }
  return items.sort((a, b) => a.block.sequence - b.block.sequence || (a.slot?.starts_at ?? "~").localeCompare(b.slot?.starts_at ?? "~"));
}

export function initialChoices(preview: SchedulePreview, items: PlanItem[]): Record<string, RowChoice> {
  const choices: Record<string, RowChoice> = {};
  const time = preview.start_time.slice(0, 5);
  for (const item of items) {
    // A proposal that clashes starts off the board, with its suggested day kept for the list.
    choices[item.trainingId] = item.slot
      ? { include: item.slot.status === "READY", date: item.slot.date, time: clockIn(item.slot.starts_at, preview.timezone) }
      : { include: false, date: "", time };
  }
  return choices;
}

export type Planned = { item: PlanItem; starts: string; startMs: number; endMs: number };

export function planned(items: PlanItem[], choices: Record<string, RowChoice>, timezone: string): Planned[] {
  return items.flatMap((item) => {
    const choice = choices[item.trainingId];
    if (!choice?.include || !isDate(choice.date) || !/^\d{2}:\d{2}$/.test(choice.time)) return [];
    const starts = zonedRFC3339(choice.date, choice.time, timezone);
    const startMs = Date.parse(starts);
    return [{ item, starts, startMs, endMs: startMs + item.duration * 60000 }];
  });
}

/** Match days the page knows of: fixtures on training days from the preview, and match events on the calendar. */
export function matchDays(preview: SchedulePreview, events: CalendarEvent[]): Map<string, string> {
  const days = new Map(preview.skipped_days.filter((day) => day.reason === "MATCH_DAY").map((day) => [day.date, day.detail]));
  for (const event of events) {
    if (event.event_type === "MATCH" && event.status !== "CANCELLED") {
      const date = clockDate(event.starts_at, preview.timezone);
      if (!days.has(date)) days.set(date, event.title);
    }
  }
  return days;
}

function clockDate(value: string, timezone: string): string {
  return new Intl.DateTimeFormat("en-CA", { timeZone: timezone, year: "numeric", month: "2-digit", day: "2-digit" }).format(new Date(value));
}

/**
 * Why a session cannot go on a day, or "" when it can. The same rules as the server's confirm:
 * inside the session's block, not before today, not on a match day; a skipped date is the
 * coach's own exclusion.
 */
export function dropProblem(item: PlanItem, date: string, today: string, matches: Map<string, string>, skipped: Set<string>): string {
  const { block } = item;
  if (daysBetween(block.start_date, date) < 0 || daysBetween(date, block.end_date) < 0) {
    return `“${item.title}” belongs to block ${block.sequence}, ${formatRange(block.start_date, block.end_date)}.`;
  }
  if (daysBetween(today, date) < 0) return `${formatDay(date)} has already passed.`;
  if (matches.has(date)) return `${formatDay(date)} is a match day (${matches.get(date)}).`;
  if (skipped.has(date)) return `You chose to keep ${formatDay(date)} free.`;
  return "";
}

/**
 * Checks the board against what the page already knows, so obvious problems show before
 * confirming. The server re-checks everything, including other teams' facility bookings; these
 * checks only save a round trip.
 */
export function rowProblems(items: PlanItem[], choices: Record<string, RowChoice>, preview: SchedulePreview,
  events: CalendarEvent[], today: string, checkedAt: number): Record<string, string> {
  const problems: Record<string, string> = {};
  const matches = matchDays(preview, events);
  const skipped = new Set(preview.skipped_days.filter((day) => day.reason === "SKIP_DATE").map((day) => day.date));
  const rows = planned(items, choices, preview.timezone);
  for (const item of items) {
    const choice = choices[item.trainingId];
    if (!choice?.include) continue;
    if (!isDate(choice.date)) { problems[item.trainingId] = "Drop it on a day."; continue; }
    if (!/^\d{2}:\d{2}$/.test(choice.time)) { problems[item.trainingId] = "Choose a start time."; continue; }
    const problem = dropProblem(item, choice.date, today, matches, skipped);
    if (problem) { problems[item.trainingId] = problem; continue; }
    const row = rows.find((planned) => planned.item === item);
    if (row && row.startMs <= checkedAt) { problems[item.trainingId] = "That time has already passed."; continue; }
    // A booking the preview found at its proposed time, such as another team on the facility,
    // still blocks the session until it moves.
    const conflict = row && item.slot?.conflicts.find((other) => Date.parse(other.starts_at) < row.endMs && row.startMs < Date.parse(other.ends_at));
    if (conflict) problems[item.trainingId] = `Overlaps “${conflict.title}”. Move it to a free time or day.`;
  }
  // Sessions of one team cannot overlap each other or anything already on the team's calendar.
  const booked = events.filter((event) => event.status !== "CANCELLED")
    .map((event) => ({ title: event.title, startMs: Date.parse(event.starts_at), endMs: Date.parse(event.ends_at) }));
  for (const row of rows) {
    if (problems[row.item.trainingId]) continue;
    const clash = rows.find((other) => other !== row && other.startMs < row.endMs && row.startMs < other.endMs);
    if (clash) { problems[row.item.trainingId] = `Overlaps “${clash.item.title}”. Give them different times.`; continue; }
    const taken = booked.find((other) => other.startMs < row.endMs && row.startMs < other.endMs);
    if (taken) problems[row.item.trainingId] = `Overlaps “${taken.title}” on the calendar. Move it to a free time or day.`;
  }
  return problems;
}
