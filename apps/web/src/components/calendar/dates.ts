/**
 * Date math for the calendar. Days are civil dates ("YYYY-MM-DD") in the academy's time zone;
 * arithmetic on them runs in UTC, where a day is always 24 hours, so a daylight-saving change never
 * shifts a grid cell. Instants are read into a zone with Intl, never with the browser's local Date
 * methods, so an event at 23:30 in the academy lands on the academy's day wherever the coach is.
 */

const DAY_MS = 86400000;

const partFormatters = new Map<string, Intl.DateTimeFormat>();
function partsIn(timezone: string): Intl.DateTimeFormat {
  let formatter = partFormatters.get(timezone);
  if (!formatter) {
    formatter = new Intl.DateTimeFormat("en-US", {
      timeZone: timezone, hourCycle: "h23", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit",
    });
    partFormatters.set(timezone, formatter);
  }
  return formatter;
}

/** The academy's zone when this browser knows it, otherwise the browser's own zone. */
export function resolveZone(timezone?: string | null): string {
  if (timezone) {
    try {
      partsIn(timezone);
      return timezone;
    } catch { /* An unknown zone name falls back to the device zone below. */ }
  }
  return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
}

export type WallClock = { date: string; minutes: number };

/** The civil date and minutes after midnight that an instant shows on a wall clock in a zone. */
export function wallClock(ms: number, timezone: string): WallClock {
  const parts = partsIn(timezone).formatToParts(new Date(ms));
  const part = (type: Intl.DateTimeFormatPartTypes) => parts.find((item) => item.type === type)?.value ?? "00";
  // Some engines still print midnight as hour 24 despite h23.
  const hour = Number(part("hour")) % 24;
  return { date: `${part("year")}-${part("month")}-${part("day")}`, minutes: hour * 60 + Number(part("minute")) };
}

function civilMs(date: string): number {
  const [year, month, day] = date.split("-").map(Number);
  return Date.UTC(year, month - 1, day);
}
function civilDate(ms: number): string { return new Date(ms).toISOString().slice(0, 10); }

function offsetMinutes(ms: number, timezone: string): number {
  const wall = wallClock(ms, timezone);
  return Math.round((civilMs(wall.date) + wall.minutes * 60000 - Math.floor(ms / 60000) * 60000) / 60000);
}

/**
 * The instant a wall-clock time on a civil date happens in a zone. Two passes settle the offset around
 * DST changes; a time that a spring-forward jump skips moves forward by the jump, as clocks do, so
 * midnight stays on its own day in zones that change at midnight (America/Santiago, for one).
 */
export function zonedInstant(date: string, minutes: number, timezone: string): number {
  const wall = civilMs(date) + minutes * 60000;
  const first = wall - offsetMinutes(wall, timezone) * 60000;
  const second = wall - offsetMinutes(first, timezone) * 60000;
  const shows = (ms: number) => {
    const clock = wallClock(ms, timezone);
    return clock.date === date && clock.minutes === minutes;
  };
  if (shows(second)) return second;
  if (shows(first)) return first;
  return Math.max(first, second);
}

export function addDays(date: string, days: number): string { return civilDate(civilMs(date) + days * DAY_MS); }
export function daysBetween(from: string, to: string): number { return Math.round((civilMs(to) - civilMs(from)) / DAY_MS); }

/** Same day of the month, clamped to the target month's length (31 Jan + 1 month = 28 or 29 Feb). */
export function addMonths(date: string, months: number): string {
  const [year, month, day] = date.split("-").map(Number);
  const first = new Date(Date.UTC(year, month - 1 + months, 1));
  const length = new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 0)).getUTCDate();
  return civilDate(Date.UTC(first.getUTCFullYear(), first.getUTCMonth(), Math.min(day, length)));
}

/** 0 = Monday … 6 = Sunday. Weeks start on Monday, as team training days are listed. */
export function weekdayIndex(date: string): number { return (new Date(civilMs(date)).getUTCDay() + 6) % 7; }
export function startOfWeek(date: string): string { return addDays(date, -weekdayIndex(date)); }
export function monthKey(date: string): string { return date.slice(0, 7); }

export type CalendarView = "month" | "week";
export type VisibleRange = { start: string; end: string; days: string[] };

/**
 * The days on screen: six full weeks around the month (so the grid never changes height), or one
 * Monday-to-Sunday week. `end` is exclusive.
 */
export function visibleRange(view: CalendarView, date: string): VisibleRange {
  const start = view === "month" ? startOfWeek(`${monthKey(date)}-01`) : startOfWeek(date);
  const length = view === "month" ? 42 : 7;
  return { start, end: addDays(start, length), days: Array.from({ length }, (_, index) => addDays(start, index)) };
}

/* Formatting --------------------------------------------------------------- */

const displayFormatters = new Map<string, Intl.DateTimeFormat>();
function display(options: Intl.DateTimeFormatOptions): Intl.DateTimeFormat {
  const key = JSON.stringify(options);
  let formatter = displayFormatters.get(key);
  if (!formatter) {
    formatter = new Intl.DateTimeFormat(undefined, options);
    displayFormatters.set(key, formatter);
  }
  return formatter;
}
const civil = (date: string) => new Date(civilMs(date));

export function formatMonth(date: string): string { return display({ month: "long", year: "numeric", timeZone: "UTC" }).format(civil(date)); }
export function formatMonthName(date: string): string { return display({ month: "long", timeZone: "UTC" }).format(civil(date)); }
export function formatShortMonth(date: string): string { return display({ month: "short", timeZone: "UTC" }).format(civil(date)); }
/** "22 – 28 Sep 2026", "28 Sep – 4 Oct 2026" or "29 Dec 2025 – 4 Jan 2026", in the reader's locale. */
export function formatWeekRange(start: string): string {
  return display({ day: "numeric", month: "short", year: "numeric", timeZone: "UTC" }).formatRange(civil(start), civil(addDays(start, 6)));
}
/** "Tuesday 29 September". */
export function formatLongDay(date: string): string { return display({ weekday: "long", day: "numeric", month: "long", timeZone: "UTC" }).format(civil(date)); }
export function formatWeekday(date: string, style: "long" | "short" | "narrow"): string { return display({ weekday: style, timeZone: "UTC" }).format(civil(date)); }
/** A time of day from minutes after midnight, independent of any zone: "18:00" or "6:00 PM". */
export function formatMinutes(minutes: number): string {
  return display({ timeStyle: "short", timeZone: "UTC" }).format(new Date(Date.UTC(2000, 0, 1) + minutes * 60000));
}
/** An hour-grid label: "7 AM", or "07:00" in 24-hour locales, where the bare hour would read "07". */
export function formatHour(hour: number): string {
  const date = new Date(Date.UTC(2000, 0, 1, hour));
  const short = display({ hour: "numeric", timeZone: "UTC" }).format(date);
  return /\d$/.test(short) ? display({ timeStyle: "short", timeZone: "UTC" }).format(date) : short;
}
export function formatDuration(ms: number): string {
  const minutes = Math.round(ms / 60000);
  const days = Math.floor(minutes / 1440);
  const hours = Math.floor((minutes % 1440) / 60);
  const rest = minutes % 60;
  return [days && `${days} d`, hours && `${hours} h`, rest && `${rest} min`].filter(Boolean).join(" ") || "0 min";
}
/**
 * An event's span in a zone, with shared parts said once: "Tuesday 29 September 2026, 18:00 – 19:30",
 * or both dates when it runs over midnight. Falls back to `fallbackZone` for a zone this browser does not know.
 */
export function formatSpan(startMs: number, endMs: number, timezone: string, fallbackZone: string, style: "short" | "long" = "long"): string {
  const options: Intl.DateTimeFormatOptions = style === "long"
    ? { weekday: "long", day: "numeric", month: "long", year: "numeric", hour: "numeric", minute: "2-digit" }
    : { weekday: "short", day: "numeric", month: "short", hour: "numeric", minute: "2-digit" };
  let formatter: Intl.DateTimeFormat;
  try {
    formatter = display({ ...options, timeZone: timezone });
  } catch {
    formatter = display({ ...options, timeZone: fallbackZone });
  }
  return formatter.formatRange(new Date(startMs), new Date(endMs));
}
