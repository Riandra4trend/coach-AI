import { APIError } from "./api";

export type MatchStatus = "SCHEDULED" | "COMPLETED" | "CANCELLED" | "POSTPONED";
export type MatchResult = "WIN" | "DRAW" | "LOSS";
export type PressingMetrics = { high_regains?: number; counterpress_regains?: number; ppda?: number };

export type Match = {
  id: string; organization_id: string; team_id: string; opponent: string; competition: string;
  match_type: string; venue: string; starts_at: string; location: string; status: MatchStatus;
  score_for: number | null; score_against: number | null; result: MatchResult | null; formation: string;
  possession: number | null; shots: number | null; shots_on_target: number | null; xg: number | null;
  passes: number | null; passes_completed: number | null; progressive_passes: number | null;
  final_third_entries: number | null; turnovers: number | null; recoveries: number | null; duels_won: number | null;
  pressing_metrics: PressingMetrics; notes: string; video_url: string; version: number; stats_version: number;
  player_stat_count: number; event_count: number; observation_count: number; review_count: number;
  created_at: string; updated_at: string;
};

export const playerCountKeys = [
  "shots", "shots_on_target", "passes", "passes_completed", "progressive_passes", "dribbles",
  "successful_dribbles", "duels", "duels_won", "recoveries", "interceptions", "tackles", "turnovers",
] as const;
export type PlayerCountKey = (typeof playerCountKeys)[number];

export type PlayerMatchStat = {
  player_id: string; first_name: string; last_name: string; shirt_number: number | null; position: string;
  started: boolean; minutes: number; goals: number; assists: number;
} & Record<PlayerCountKey, number | null>;
export type PlayerStatSheet = { match_id: string; stats_version: number; items: PlayerMatchStat[] };

export type MatchEvent = {
  id: string; match_id: string; minute: number; period: string; event_type: string; zone: string;
  player_id: string | null; player_name: string | null; note: string; created_at: string;
};
export type EventSummary = {
  match_id?: string; total: number; unzoned: number;
  by_type: { event_type: string; count: number }[];
  by_zone: { zone: string; count: number }[];
  cells: { event_type: string; zone: string; count: number }[];
};

export type Observation = {
  id: string; team_id: string; player_id: string | null; player_name: string | null; match_id: string | null;
  match_opponent: string | null; match_starts_at: string | null; training_id: string | null; training_title: string | null;
  category: string; observation: string; severity: string; tags: string[]; created_by: string; author_name: string;
  created_at: string; can_delete: boolean;
};

export type ReviewCitation = { id: string; document_id: string; title: string; section: string; page: number; excerpt: string; scope: string };
export type ReviewContent = {
  summary: string; strengths: string[];
  patterns: { finding: string; evidence: string[]; confidence: string }[];
  development_areas: string[];
  recommended_training_focus: { objective: string; why: string }[];
  data_gaps: string[]; source_ids: string[];
};
export type ReviewInputs = {
  language: string; question: string; match_version: number; stats_version: number; team_stats_recorded: number;
  player_stat_lines: number; events: number; zoned_events: number; match_observations: number; team_observations: number;
  previous_matches: number; training_sessions: number; knowledge_excerpts: number; knowledge_query: string; sparse: boolean;
};
export type MatchReview = {
  id: string; match_id: string; content: ReviewContent; citations: ReviewCitation[]; inputs: ReviewInputs;
  model: string; stale: boolean; created_by: string; author_name: string; created_at: string;
};

export type MatchDetail = Match & {
  player_stats: PlayerMatchStat[]; events: MatchEvent[]; event_summary: EventSummary;
  observations: Observation[]; latest_review: MatchReview | null;
};

export const matchTypes = ["LEAGUE", "CUP", "FRIENDLY", "TOURNAMENT", "INTERNAL"];
export const venues = [{ value: "HOME", label: "Home" }, { value: "AWAY", label: "Away" }, { value: "NEUTRAL", label: "Neutral" }];
export const periods = [
  { value: "FIRST_HALF", label: "First half" }, { value: "SECOND_HALF", label: "Second half" },
  { value: "EXTRA_TIME_FIRST", label: "Extra time, first period" }, { value: "EXTRA_TIME_SECOND", label: "Extra time, second period" },
];
export const observationCategories = ["TECHNICAL", "TACTICAL", "PHYSICAL", "PSYCHOLOGICAL", "SOCIAL", "GENERAL"];
export const severities = [{ value: "LOW", label: "Low" }, { value: "NORMAL", label: "Normal" }, { value: "HIGH", label: "High" }];

// Mirrors the server vocabulary in internal/matches/events.go; the labels say whose action it was.
export const eventTypes: { value: string; label: string }[] = [
  { value: "GOAL", label: "Goal scored" }, { value: "GOAL_CONCEDED", label: "Goal conceded" },
  { value: "SHOT", label: "Shot" }, { value: "SHOT_CONCEDED", label: "Shot conceded" },
  { value: "CHANCE_CREATED", label: "Chance created" }, { value: "CHANCE_CONCEDED", label: "Chance conceded" },
  { value: "TURNOVER", label: "Turnover (ball lost)" }, { value: "RECOVERY", label: "Recovery (ball won)" },
  { value: "PRESS_WIN", label: "Press win" }, { value: "FOUL", label: "Foul committed" }, { value: "FOUL_WON", label: "Foul won" },
  { value: "CARD_YELLOW", label: "Yellow card" }, { value: "CARD_RED", label: "Red card" },
  { value: "SUBSTITUTION", label: "Substitution" }, { value: "INJURY", label: "Injury" },
  { value: "SET_PIECE_FOR", label: "Set piece for us" }, { value: "SET_PIECE_AGAINST", label: "Set piece against us" },
  { value: "NOTE", label: "Note" },
];
export function eventLabel(type: string): string { return eventTypes.find((item) => item.value === type)?.label ?? type; }
export function periodLabel(value: string): string { return periods.find((item) => item.value === value)?.label ?? ""; }

// Grid rows are listed from the opponent's goal down to ours, so the pitch reads as our team attacks upwards.
export const zoneRows = [
  { third: "ATT", label: "Attacking third" },
  { third: "MID", label: "Middle third" },
  { third: "DEF", label: "Defensive third" },
];
export const zoneColumns = [
  { side: "LEFT", label: "left" }, { side: "CENTRE", label: "centre" }, { side: "RIGHT", label: "right" },
];
export function zoneLabel(zone: string): string {
  const [third, side] = zone.split("_");
  const row = zoneRows.find((item) => item.third === third);
  const column = zoneColumns.find((item) => item.side === side);
  return row && column ? `${row.label}, ${column.label}` : zone || "Not recorded";
}

export function statusLabel(status: string): string {
  return { SCHEDULED: "Scheduled", COMPLETED: "Completed", CANCELLED: "Cancelled", POSTPONED: "Postponed" }[status] ?? status;
}
export function venueLabel(venue: string): string { return venues.find((item) => item.value === venue)?.label ?? "Venue not recorded"; }
export function titleCase(value: string): string { return value ? value.charAt(0) + value.slice(1).toLowerCase().replace(/_/g, " ") : ""; }
export function scoreline(match: Pick<Match, "score_for" | "score_against">): string {
  return match.score_for === null || match.score_against === null ? "" : `${match.score_for}-${match.score_against}`;
}
export function playerName(player: { first_name: string; last_name: string; shirt_number: number | null }): string {
  const name = `${player.first_name} ${player.last_name}`.trim();
  return player.shirt_number === null ? name : `${player.shirt_number}. ${name}`;
}

// Mirrors services/api/internal/auth/policy.go so controls can be hidden; the API still enforces every rule.
const matchWriters = ["OWNER", "ACADEMY_ADMIN", "TECHNICAL_DIRECTOR", "HEAD_COACH", "ASSISTANT_COACH", "ANALYST"];
const aiUsers = [...matchWriters, "STRENGTH_COACH"];
export function canWriteMatches(role?: string): boolean { return !!role && matchWriters.includes(role); }
export function canUseAI(role?: string): boolean { return !!role && aiUsers.includes(role); }

export function isConflict(error: unknown): boolean { return error instanceof APIError && error.status === 409; }

/** Parses a number input: blank means "not recorded" (null), never zero. */
export function numberOrNull(value: string): number | null {
  const trimmed = value.trim();
  if (!trimmed) return null;
  const parsed = Number(trimmed);
  return Number.isFinite(parsed) ? parsed : Number.NaN;
}
export function inputValue(value: number | null | undefined): string { return value === null || value === undefined ? "" : String(value); }

function zoneParts(instant: Date, timezone: string) {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone: timezone, hourCycle: "h23", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit",
  }).formatToParts(instant);
  const get = (type: string) => Number(parts.find((part) => part.type === type)?.value ?? 0);
  return { year: get("year"), month: get("month"), day: get("day"), hour: get("hour"), minute: get("minute"), second: get("second") };
}
function offsetMinutes(instant: Date, timezone: string): number {
  const p = zoneParts(instant, timezone);
  return Math.round((Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second) - instant.getTime()) / 60000);
}
const pad = (value: number) => String(value).padStart(2, "0");

/** Wall-clock "YYYY-MM-DDTHH:mm" in the academy time zone → RFC 3339 with that zone's offset. */
export function zonedToRFC3339(local: string, timezone: string): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(local);
  if (!match) return local;
  const [year, month, day, hour, minute] = match.slice(1).map(Number);
  const wall = Date.UTC(year, month - 1, day, hour, minute);
  // Two passes settle the offset around daylight-saving changes.
  let offset = offsetMinutes(new Date(wall), timezone);
  offset = offsetMinutes(new Date(wall - offset * 60000), timezone);
  const sign = offset < 0 ? "-" : "+";
  const absolute = Math.abs(offset);
  return `${match[1]}-${match[2]}-${match[3]}T${match[4]}:${match[5]}:00${sign}${pad(Math.floor(absolute / 60))}:${pad(absolute % 60)}`;
}
/** An instant → "YYYY-MM-DDTHH:mm" as the academy's clock shows it, for datetime-local inputs. */
export function zonedInput(value: string | Date, timezone: string): string {
  const p = zoneParts(new Date(value), timezone);
  return `${p.year}-${pad(p.month)}-${pad(p.day)}T${pad(p.hour)}:${pad(p.minute)}`;
}
export function matchDate(value: string, timezone?: string): string {
  return new Intl.DateTimeFormat(undefined, { weekday: "short", day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit", ...(timezone ? { timeZone: timezone } : {}) }).format(new Date(value));
}
export function shortDate(value: string, timezone?: string): string {
  return new Intl.DateTimeFormat(undefined, { dateStyle: "medium", ...(timezone ? { timeZone: timezone } : {}) }).format(new Date(value));
}

/** The API names sheet errors "Line N: …"; map N back to the row the coach is looking at. */
export function sheetLineError(message: string): { line: number; text: string } | null {
  const match = /^Line (\d+): (.*)$/s.exec(message);
  return match ? { line: Number(match[1]), text: match[2] } : null;
}

export function coachPrompt(objective: string, why: string, match: Pick<Match, "opponent" | "starts_at">, teamName: string, timezone?: string): string {
  const sentence = (text: string) => text.trim().replace(/[.\s]+$/, "");
  const reason = why.trim() ? ` Why: ${sentence(why)}.` : "";
  return `Plan a training session for ${teamName || "my team"} with this objective: ${sentence(objective)}.${reason} (From the review of our match against ${match.opponent} on ${shortDate(match.starts_at, timezone)}.)`;
}
