import type { CalendarEvent } from "../../lib/types";
import { addDays, daysBetween, formatMinutes, wallClock } from "./dates";

/** Event types in the order the form and the legend list them; colours live in calendar.module.css. */
export const eventTypes = [
  { value: "TRAINING", label: "Training" },
  { value: "MATCH", label: "Match" },
  { value: "FRIENDLY", label: "Friendly" },
  { value: "TOURNAMENT", label: "Tournament" },
  { value: "RECOVERY", label: "Recovery" },
  { value: "VIDEO_SESSION", label: "Video session" },
  { value: "ASSESSMENT", label: "Assessment" },
  { value: "TEAM_MEETING", label: "Team meeting" },
  { value: "INDIVIDUAL_SESSION", label: "Individual session" },
];
export function typeLabel(type: string): string {
  return eventTypes.find((item) => item.value === type)?.label ?? type.replace(/_/g, " ").toLowerCase();
}
export function isCancelled(event: CalendarEvent): boolean { return event.status === "CANCELLED"; }

/** The part of an event drawn on one day. Minutes are wall-clock minutes after midnight in the academy's zone. */
export type Segment = {
  event: CalendarEvent;
  date: string;
  start: number;
  end: number;
  /** The event begins on this day. */
  first: boolean;
  /** The event ends on this day. */
  last: boolean;
  /** 24 hours or longer: the week view draws it in the all-day row rather than on the hour grid. */
  long: boolean;
};

/**
 * Splits events into one segment per day they cover in `timezone`, for the days in [from, to).
 * The end is exclusive, so an event that finishes at midnight does not spill onto the next day.
 */
export function segmentsByDay(events: CalendarEvent[], timezone: string, from: string, to: string): Map<string, Segment[]> {
  const days = new Map<string, Segment[]>();
  for (const event of events) {
    const startMs = Date.parse(event.starts_at);
    const endMs = Date.parse(event.ends_at);
    if (!Number.isFinite(startMs) || !Number.isFinite(endMs) || endMs <= startMs) continue;
    const start = wallClock(startMs, timezone);
    const endWall = wallClock(endMs, timezone);
    const endsAtMidnight = endWall.minutes === 0 && endWall.date > start.date;
    const lastDay = endsAtMidnight ? addDays(endWall.date, -1) : endWall.date;
    const endMinutes = endsAtMidnight ? 1440 : endWall.minutes;
    const long = endMs - startMs >= 86400000;

    const firstShown = start.date > from ? start.date : from;
    const lastShown = lastDay < addDays(to, -1) ? lastDay : addDays(to, -1);
    const count = daysBetween(firstShown, lastShown);
    for (let offset = 0; offset <= count; offset++) {
      const date = addDays(firstShown, offset);
      const first = date === start.date;
      const last = date === lastDay;
      const segment = { event, date, start: first ? start.minutes : 0, end: last ? endMinutes : 1440, first, last, long };
      const list = days.get(date);
      if (list) list.push(segment);
      else days.set(date, [segment]);
    }
  }
  for (const list of days.values()) {
    // Pieces carried over from an earlier day read like all-day items, so they come first.
    list.sort((a, b) => Number(b.long) - Number(a.long) || a.start - b.start || a.event.title.localeCompare(b.event.title));
  }
  return days;
}

/** The time shown before a title: "18:00", or where a multi-day event sits on this day. */
export function segmentTime(segment: Segment): string {
  if (segment.first) return formatMinutes(segment.start);
  if (!segment.last) return "All day";
  return `Until ${formatMinutes(segment.end)}`;
}
/** "18:00 – 19:30", or how a multi-day event covers this day, for the day panel and screen readers. */
export function segmentRange(segment: Segment): string {
  if (segment.first && segment.last) return `${formatMinutes(segment.start)} – ${formatMinutes(segment.end % 1440)}`;
  if (segment.first) return `From ${formatMinutes(segment.start)}`;
  if (segment.last) return `Until ${formatMinutes(segment.end)}`;
  return "All day";
}
export function segmentLabel(segment: Segment): string {
  const { event } = segment;
  return `${event.title}, ${typeLabel(event.event_type)}, ${segmentRange(segment)}${isCancelled(event) ? ", cancelled" : ""}`;
}

/* Week view layout ---------------------------------------------------------- */

/** Pieces shorter than this still get a readable block, so they are laid out as if this long. */
const MIN_BLOCK_MINUTES = 30;

export type Positioned = Segment & { column: number; columns: number };

/**
 * Lays out one day's timed segments. Segments that overlap, directly or through a chain of
 * others, form a cluster that shares the day's width: each takes the first free column.
 */
export function layoutDay(segments: Segment[]): Positioned[] {
  const sorted = [...segments].sort((a, b) => a.start - b.start || b.end - a.end);
  const placed: Positioned[] = [];
  let cluster: Positioned[] = [];
  let columnEnds: number[] = [];
  let clusterEnd = -1;
  const close = () => {
    for (const item of cluster) item.columns = columnEnds.length;
    cluster = [];
    columnEnds = [];
    clusterEnd = -1;
  };
  for (const segment of sorted) {
    const end = Math.max(segment.end, segment.start + MIN_BLOCK_MINUTES);
    if (cluster.length && segment.start >= clusterEnd) close();
    let column = columnEnds.findIndex((columnEnd) => columnEnd <= segment.start);
    if (column === -1) {
      column = columnEnds.length;
      columnEnds.push(end);
    } else {
      columnEnds[column] = end;
    }
    const item = { ...segment, column, columns: 1 };
    cluster.push(item);
    placed.push(item);
    clusterEnd = Math.max(clusterEnd, end);
  }
  close();
  return placed;
}

/** The hours the week grid shows: 07:00–21:00, widened to fit any event outside it. */
export function hourRange(segments: Segment[]): { from: number; to: number } {
  let from = 7;
  let to = 21;
  for (const segment of segments) {
    from = Math.min(from, Math.floor(segment.start / 60));
    to = Math.max(to, Math.ceil(segment.end / 60));
  }
  return { from: Math.max(0, from), to: Math.min(24, to) };
}

export type Bar = { event: CalendarEvent; from: number; to: number; lane: number; before: boolean; after: boolean };

/**
 * Long events as bars across the week's all-day row: `from` and `to` are day columns (inclusive),
 * lanes stack bars that share a day, and `before`/`after` mark bars that continue off the week.
 */
export function allDayBars(days: string[], byDay: Map<string, Segment[]>): Bar[] {
  const bars = new Map<string, Bar>();
  days.forEach((date, index) => {
    for (const segment of byDay.get(date) ?? []) {
      if (!segment.long) continue;
      const bar = bars.get(segment.event.id);
      if (bar) {
        bar.to = index;
        bar.after = !segment.last;
      } else {
        bars.set(segment.event.id, { event: segment.event, from: index, to: index, lane: 0, before: !segment.first, after: !segment.last });
      }
    }
  });
  const sorted = [...bars.values()].sort((a, b) => a.from - b.from || b.to - a.to);
  const laneEnds: number[] = [];
  for (const bar of sorted) {
    let lane = laneEnds.findIndex((end) => end < bar.from);
    if (lane === -1) lane = laneEnds.length;
    laneEnds[lane] = bar.to;
    bar.lane = lane;
  }
  return sorted;
}
