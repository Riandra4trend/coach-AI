// Types and helpers for the analytics module. The shapes mirror services/api/internal/analytics
// (the Go structs are the source of truth). Every average or rate carries the sample size n, and a
// null value means "no data", never zero.

import { NOT_SET } from "./format";

export type Average = { value: number | null; n: number };
export type Rate = Average & { numerator: number; denominator: number };
export type Total = Average;

export type AnalyticsWindow = { from: string; to: string; timezone: string; days: number; starts_at: string; ends_at: string };
export type AnalyticsTeam = { id: string; name: string; age_group: string; level: string };
export type PlayerRef = { id: string; first_name: string; last_name: string; shirt_number: number | null; position: string; status: string };

export type MatchPoint = {
  id: string; date: string; starts_at: string; opponent: string; competition: string; match_type: string;
  score_for: number; score_against: number; result: "W" | "D" | "L";
  possession: number | null; passes: number | null; passes_completed: number | null; pass_completion: number | null;
  shots: number | null; shots_on_target: number | null; xg: number | null; progressive_passes: number | null;
  final_third_entries: number | null; turnovers: number | null; recoveries: number | null; duels_won: number | null;
};
export type TrendMetric = { key: string; label: string; higher_is_better: boolean; recent: Average; previous: Average; change: number | null };
export type Trend = {
  method: "last_k_vs_previous_k" | "insufficient_data" | string; k: number;
  recent: { from: string; to: string; n: number } | null; previous: { from: string; to: string; n: number } | null;
  metrics: TrendMetric[] | null;
};
export type WeekLoad = {
  week: string; week_start: string; programme_sessions: number; feedback_sessions: number;
  minutes: number | null; srpe_load: number | null; average_rpe: Average;
};
export type LoadShare = { load: string; sessions: number; planned_minutes: number; share_pct: number | null };
export type ThemeShare = { theme: string; label: string; sessions: number; weighted_sessions: number; share_pct: number | null };
export type ClassifiedSession = { training_id: string; date: string; date_basis: string; title: string; themes: string[] };
export type PlayerAttendance = { player: PlayerRef; recorded: number; present: number; late: number; excused: number; absent: number; rate: Rate };
export type DomainShare = { domain: string; label: string; blocks: number; overlap_days: number; share_pct: number | null; examples: string[] | null };

export type TeamAnalytics = {
  team: AnalyticsTeam; window: AnalyticsWindow; generated_at: string;
  record: {
    played: number; won: number; drawn: number; lost: number; goals_for: number; goals_against: number;
    goal_difference: number; clean_sheets: number; points: number; win_rate: Rate; points_per_match: Average;
  };
  matches: MatchPoint[] | null;
  averages: Record<string, Average>;
  trend: Trend;
  training: {
    sessions: number; by_status: Record<string, number>; programme_sessions: number; delivered_sessions: number;
    feedback_sessions: number; feedback_missing: number; objective_achieved: Rate; average_rpe: Average;
    load_distribution: { n: number; items: LoadShare[] | null };
    weekly_load: WeekLoad[] | null; weekly_srpe_average: Average;
    attendance: {
      squad_size: number; average_present: Average; rate_pct: Average; sessions_above_squad: number;
      recorded_sessions: number; players: PlayerAttendance[] | null;
    };
    top_objectives: { objective: string; sessions: number }[] | null;
    balance: {
      method: string; n: number; classified: number; unclassified: number; themes: ThemeShare[] | null;
      recent_sessions: ClassifiedSession[] | null; recent_counts: Record<string, number> | null;
    };
  };
  development_focus: { n: number; curricula: number; domains: DomainShare[] | null };
};

export type PlayerMatchSummary = {
  matches_recorded: number; appearances: number; starts: number; minutes: number; goals: number; assists: number;
  pass_completion: Rate; shots: Total; shots_on_target: Total; duels_won_pct: Rate; turnovers: Total; recoveries: Total;
};
export type PlayerRow = PlayerMatchSummary & { player: PlayerRef; training_attendance: Rate; latest_assessment_at: string | null };
export type PlayerTable = { team: AnalyticsTeam; window: AnalyticsWindow; recorded_sessions: number; items: PlayerRow[] | null };

export type PlayerMatch = {
  match_id: string; team_id: string; date: string; starts_at: string; opponent: string; score_for: number; score_against: number;
  result: "W" | "D" | "L"; started: boolean; minutes: number; goals: number; assists: number;
  passes: number | null; passes_completed: number | null; pass_completion: number | null; progressive_passes: number | null;
  shots: number | null; shots_on_target: number | null; dribbles: number | null; successful_dribbles: number | null;
  duels: number | null; duels_won: number | null; duels_won_pct: number | null; recoveries: number | null;
  interceptions: number | null; tackles: number | null; turnovers: number | null;
};
export type Assessment = {
  id: string; assessed_at: string; assessor_name: string; notes: string;
  technical: unknown; tactical: unknown; physical: unknown; psychological: unknown; social: unknown;
};
export type DevelopmentGoal = { id: string; title: string; target_date: string | null; status: string; success_metrics: unknown; created_at: string };
export type PlayerDetail = {
  player: PlayerRef & { team_id: string }; window: AnalyticsWindow; generated_at: string;
  summary: PlayerMatchSummary; matches: PlayerMatch[] | null; training_attendance: PlayerAttendance;
  assessments: Assessment[] | null; development_goals: DevelopmentGoal[] | null;
  observations: { n: number; by_category: { category: string; count: number }[] | null };
};

export type ThemeCatalog = { method: string; fields: string[]; neutral_phrases: string[]; items: { theme: string; label: string; keywords: string[] }[] };

export type InsightKind = "STRENGTH" | "DEVELOPMENT_AREA" | "IMBALANCE" | "DATA_GAP";
export type Insight = { title: string; detail: string; metric_keys: string[]; kind: InsightKind; suggested_action: string };
export type MetricValue = { label: string; value: number | null; n: number };
export type InsightsResponse = {
  team: AnalyticsTeam; window: AnalyticsWindow; generated_at: string;
  insights: Insight[] | null; dropped: number; metrics: Record<string, MetricValue>;
};

// Date ranges ----------------------------------------------------------------------------------

export const MAX_RANGE_DAYS = 400;
export type RangeKind = "30" | "90" | "season" | "custom";
export type DateRange = { kind: RangeKind; from: string; to: string; label: string; note?: string };

const isoDate = /^\d{4}-\d{2}-\d{2}$/;

/** Today's calendar date in the organization's timezone, as YYYY-MM-DD. */
export function todayIn(timezone?: string): string {
  const parts = (zone?: string) => new Intl.DateTimeFormat("en-US", { timeZone: zone, year: "numeric", month: "2-digit", day: "2-digit" }).formatToParts(new Date());
  let list: Intl.DateTimeFormatPart[];
  try { list = parts(timezone || undefined); } catch { list = parts(undefined); }
  const part = (type: string) => list.find((item) => item.type === type)?.value ?? "";
  return `${part("year")}-${part("month")}-${part("day")}`;
}

function toUTC(date: string): Date { return new Date(`${date}T00:00:00Z`); }
function fromUTC(date: Date): string { return date.toISOString().slice(0, 10); }
export function addDays(date: string, days: number): string {
  const value = toUTC(date);
  value.setUTCDate(value.getUTCDate() + days);
  return fromUTC(value);
}
export function daysInclusive(from: string, to: string): number {
  return Math.round((toUTC(to).getTime() - toUTC(from).getTime()) / 86400000) + 1;
}
export function validDate(value: string): boolean {
  if (!isoDate.test(value)) return false;
  const parsed = toUTC(value);
  const year = Number(value.slice(0, 4));
  return !Number.isNaN(parsed.getTime()) && fromUTC(parsed) === value && year >= 2000 && year <= 2100;
}

/** Formats a calendar date (already local to the organization) without shifting it by a timezone. */
export function formatDay(date: string, style: "short" | "medium" = "medium"): string {
  if (!validDate(date)) return date;
  return new Intl.DateTimeFormat(undefined, style === "short"
    ? { day: "numeric", month: "short", timeZone: "UTC" }
    : { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" }).format(toUTC(date));
}

/** Formats an RFC 3339 instant as a calendar date in the organization's timezone. */
export function formatInstant(value: string, timezone?: string): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  try {
    return new Intl.DateTimeFormat(undefined, { dateStyle: "medium", ...(timezone ? { timeZone: timezone } : {}) }).format(date);
  } catch {
    return new Intl.DateTimeFormat(undefined, { dateStyle: "medium" }).format(date);
  }
}

/**
 * Reads a season start from the team's free-text season. Recognised forms: two ISO dates
 * ("2026-01-10 – 2026-11-30"), a split season ("2025/26", "2025-2026", taken as 1 July to 30 June)
 * and a single year ("2026", the calendar year). Anything else returns null.
 */
export function seasonStart(season: string): { from: string; to?: string; description: string } | null {
  const text = season.trim();
  if (!text) return null;
  const dates = text.match(/\d{4}-\d{2}-\d{2}/g);
  if (dates && dates.length >= 1 && validDate(dates[0])) {
    // An end before the start is ignored rather than sent as a reversed range the API rejects.
    const end = dates[1] && validDate(dates[1]) && dates[1] >= dates[0] ? dates[1] : undefined;
    return { from: dates[0], to: end, description: `season ${text}` };
  }
  const split = text.match(/^(?:season\s+)?(\d{4})\s*[/\-–]\s*(\d{2}|\d{4})$/i);
  if (split) {
    const first = Number(split[1]);
    const second = Number(split[2].length === 2 ? `${split[1].slice(0, 2)}${split[2]}` : split[2]);
    if (second === first + 1 && first >= 2000 && first < 2100) return { from: `${first}-07-01`, to: `${second}-06-30`, description: `season ${text} (1 July ${first} to 30 June ${second})` };
  }
  const single = text.match(/^(?:season\s+)?(\d{4})$/i);
  if (single) {
    const year = Number(single[1]);
    if (year >= 2000 && year <= 2100) return { from: `${year}-01-01`, to: `${year}-12-31`, description: `season ${year}` };
  }
  return null;
}

/** Resolves the selected preset into concrete inclusive dates, clipped to today and to the API's 400-day limit. */
export function resolveRange(kind: RangeKind, today: string, season: string, custom: { from: string; to: string }): DateRange {
  if (kind === "30") return { kind, from: addDays(today, -29), to: today, label: "Last 30 days" };
  if (kind === "90") return { kind, from: addDays(today, -89), to: today, label: "Last 90 days" };
  if (kind === "season") {
    const parsed = seasonStart(season);
    let from = `${today.slice(0, 4)}-01-01`;
    let to = today;
    let note = season.trim()
      ? `The team season "${season.trim()}" is not a recognised date format, so this season starts on 1 January.`
      : "No season is set on the team, so this season starts on 1 January.";
    if (parsed && parsed.from <= today) {
      from = parsed.from;
      if (parsed.to && parsed.to < today) to = parsed.to;
      note = `Using the team ${parsed.description}.`;
    } else if (parsed) {
      note = `The team ${parsed.description} has not started yet, so this season starts on 1 January.`;
    }
    if (daysInclusive(from, to) > MAX_RANGE_DAYS) {
      from = addDays(to, -(MAX_RANGE_DAYS - 1));
      note += ` Analytics covers at most ${MAX_RANGE_DAYS} days, so the range starts on ${formatDay(from)}.`;
    }
    return { kind, from, to, label: "This season", note };
  }
  return { kind, from: custom.from, to: custom.to, label: "Custom range" };
}

/** Returns an actionable message when a custom range cannot be sent, or "" when it is valid. */
export function rangeProblem(from: string, to: string): string {
  if (!from || !to) return "Choose both a start and an end date.";
  if (!validDate(from) || !validDate(to)) return "Dates must be real calendar dates between 2000 and 2100.";
  if (from > to) return "The start date must be on or before the end date.";
  if (daysInclusive(from, to) > MAX_RANGE_DAYS) return `The range can span at most ${MAX_RANGE_DAYS} days. Move the start date later.`;
  return "";
}

// Formatting -----------------------------------------------------------------------------------

export function formatNumber(value: number | null | undefined, digits = 1): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return NOT_SET;
  return new Intl.NumberFormat(undefined, { maximumFractionDigits: digits }).format(value);
}
export function formatPct(value: number | null | undefined, digits = 1): string {
  return value === null || value === undefined ? NOT_SET : `${formatNumber(value, digits)}%`;
}
export function sample(n: number, noun = "matches"): string {
  return n === 0 ? `no ${noun} with data` : `n = ${n}`;
}
export function playerName(player: { first_name: string; last_name: string }): string {
  return [player.first_name, player.last_name].filter(Boolean).join(" ");
}
export function resultWord(result: string): string {
  return result === "W" ? "Won" : result === "D" ? "Drew" : result === "L" ? "Lost" : result;
}
export function titleCase(value: string): string {
  return value.toLowerCase().split(/[_\s]+/).filter(Boolean).map((word) => word.charAt(0).toUpperCase() + word.slice(1)).join(" ");
}
export function items<T>(value: T[] | null | undefined): T[] { return value ?? []; }

export const insightKinds: Record<InsightKind, { label: string; tone: string }> = {
  STRENGTH: { label: "Strength", tone: "green" },
  DEVELOPMENT_AREA: { label: "Development area", tone: "amber" },
  IMBALANCE: { label: "Imbalance", tone: "amber" },
  DATA_GAP: { label: "Data gap", tone: "" },
};
