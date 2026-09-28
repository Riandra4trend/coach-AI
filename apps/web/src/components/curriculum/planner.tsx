"use client";

import Link from "next/link";
import { GripVertical, X } from "lucide-react";
import { useState, type DragEvent, type MouseEvent, type ReactNode } from "react";
import type { CalendarEvent } from "../../lib/types";
import { clockIn, daysBetween, formatDay, formatRange, loadLabel, type Block, type LinkedSession } from "../../lib/curriculum";
import { addDays, formatLongDay, formatMinutes, formatShortMonth, formatWeekday, startOfWeek, weekdayIndex, zonedInstant } from "../calendar/dates";
import { segmentTime, typeLabel, type Segment } from "../calendar/model";
import styles from "../calendar/calendar.module.css";

/*
 * The schedule planner: approved sessions in a list, the curriculum's weeks as a calendar, and the
 * rules confirmation will apply, checked early so the coach sees a problem where it is. The server
 * checks everything again on confirm; nothing here is a guarantee.
 */

export type PlanItem = { block: Block; session: LinkedSession };
export type Placement = { date: string; time: string };
export type PlannedRow = PlanItem & Placement & { startMs: number; endMs: number };

const weekdayNames = ["MONDAY", "TUESDAY", "WEDNESDAY", "THURSDAY", "FRIDAY", "SATURDAY", "SUNDAY"];
/** Team training days as weekday indexes, 0 = Monday, the way the calendar lays out a week. */
export function trainingWeekdays(days: string[]): Set<number> {
  return new Set(days.map((day) => weekdayNames.indexOf(day.trim().toUpperCase())).filter((index) => index >= 0));
}

export const isClock = (value: string) => /^([01]\d|2[0-3]):[0-5]\d$/.test(value);
const minutesOf = (time: string) => Number(time.slice(0, 2)) * 60 + Number(time.slice(3, 5));
/** "17:30" in the reader's own style ("17:30" or "5:30 PM"), matching the calendar's events. */
export const clockLabel = (time: string) => (isClock(time) ? formatMinutes(minutesOf(time)) : time);
const dragType = "text/plain";

/** Monday-to-Sunday rows covering the curriculum. */
export function planWeeks(start: string, end: string): string[][] {
  const weeks: string[][] = [];
  for (let monday = startOfWeek(start); monday <= end; monday = addDays(monday, 7)) {
    weeks.push(Array.from({ length: 7 }, (_, index) => addDays(monday, index)));
  }
  return weeks;
}

/** The placed sessions as instants on the academy's clock, in time order. */
export function plannedRows(items: PlanItem[], placements: Record<string, Placement>, timezone: string): PlannedRow[] {
  return items.flatMap((item) => {
    const placement = placements[item.session.id];
    if (!placement || !isClock(placement.time)) return [];
    const startMs = zonedInstant(placement.date, minutesOf(placement.time), timezone);
    return [{ ...item, ...placement, startMs, endMs: startMs + item.session.duration_minutes * 60000 }];
  }).sort((a, b) => a.startMs - b.startMs);
}

/** Why a session cannot go on a day at all, or "" when the day can take it. */
export function dayRefusal(block: Block, date: string, today: string, matchDays: Map<string, string>): string {
  if (daysBetween(block.start_date, date) < 0 || daysBetween(date, block.end_date) < 0) {
    return `It belongs to block ${block.sequence}, ${formatRange(block.start_date, block.end_date)}.`;
  }
  if (date < today) return "That day has passed.";
  const fixture = matchDays.get(date);
  return fixture ? `That is a match day (${fixture}).` : "";
}

/** The first problem of each placed session, by training id. */
export function placementProblems(rows: PlannedRow[], events: CalendarEvent[], today: string, matchDays: Map<string, string>, now: number, timezone: string): Record<string, string> {
  const problems: Record<string, string> = {};
  const booked = events.filter((event) => event.status !== "CANCELLED");
  for (const row of rows) {
    const id = row.session.id;
    const refusal = dayRefusal(row.block, row.date, today, matchDays);
    if (refusal) { problems[id] = refusal; continue; }
    if (row.startMs <= now) { problems[id] = "That time has already passed."; continue; }
    const clash = booked.find((event) => event.training_id !== id && Date.parse(event.starts_at) < row.endMs && row.startMs < Date.parse(event.ends_at));
    if (clash) {
      problems[id] = `Overlaps “${clash.title}” (${clockIn(clash.starts_at, timezone)}–${clockIn(clash.ends_at, timezone)}). Change the time or the day.`;
      continue;
    }
    const other = rows.find((item) => item !== row && item.startMs < row.endMs && row.startMs < item.endMs);
    if (other) problems[id] = `Overlaps “${other.session.title}”, planned at the same time. Change the time or the day.`;
  }
  return problems;
}

/** The start time the team trains at most often, as a default for new placements. */
export function usualStartTime(events: CalendarEvent[], timezone: string): string | null {
  const counts = new Map<string, number>();
  for (const event of events) {
    if (event.event_type !== "TRAINING" || event.status === "CANCELLED") continue;
    const time = clockIn(event.starts_at, timezone);
    counts.set(time, (counts.get(time) ?? 0) + 1);
  }
  let best: string | null = null;
  let most = 0;
  for (const [time, count] of counts) if (count > most) { best = time; most = count; }
  return best;
}

function startDrag(event: DragEvent<HTMLElement>, id: string, onDragStart: (id: string) => void) {
  event.dataTransfer.setData(dragType, id);
  event.dataTransfer.effectAllowed = "move";
  onDragStart(id);
}

/* The list ----------------------------------------------------------------------- */

export function SessionCard({ item, placement, problem, selected, disabled, timezone, onSelect, onTime, onUnplace, onDragStart, onDragEnd }: {
  item: PlanItem; placement?: Placement; problem?: string; selected: boolean; disabled: boolean; timezone: string;
  onSelect: (id: string | null) => void; onTime: (id: string, time: string) => void; onUnplace: (id: string) => void;
  onDragStart: (id: string) => void; onDragEnd: () => void;
}) {
  const { session } = item;
  const ends = placement && isClock(placement.time)
    ? clockLabel(clockIn(new Date(zonedInstant(placement.date, minutesOf(placement.time), timezone) + session.duration_minutes * 60000).toISOString(), timezone))
    : "";
  const classes = ["plan-session", placement && "placed", selected && "selected", problem && "problem"].filter(Boolean).join(" ");
  return (
    <li
      className={classes}
      draggable={!disabled}
      onDragStart={(event) => startDrag(event, session.id, onDragStart)}
      onDragEnd={onDragEnd}
    >
      <div className="plan-session-head">
        <GripVertical size={16} className="plan-grip" aria-hidden="true" />
        <button type="button" className="plan-pick" aria-pressed={selected} disabled={disabled} onClick={() => onSelect(selected ? null : session.id)}>
          <strong>{session.title}</strong>
          <span className="muted small">{session.duration_minutes} min · {loadLabel(session.training_load).toLowerCase()} load</span>
        </button>
      </div>
      {placement ? (
        <div className="plan-when">
          <span className="plan-date">{formatDay(placement.date, false)}</span>
          <input type="time" value={placement.time} disabled={disabled} aria-label={`Start time for ${session.title}`}
            onChange={(event) => onTime(session.id, event.target.value)} />
          {ends && <span className="muted small">to {ends}</span>}
          <button type="button" className="icon-button plan-remove-button" disabled={disabled} aria-label={`Take ${session.title} off the plan`} title="Take off the plan"
            onClick={() => onUnplace(session.id)}>
            <X size={15} aria-hidden="true" />
          </button>
        </div>
      ) : (
        <p className="muted small">{selected ? "Now choose a day on the calendar." : "Not placed yet."}</p>
      )}
      {problem && <p className="field-error" role="alert">{problem}</p>}
      <Link className="small" href={`/training/${session.id}`}>Open session</Link>
    </li>
  );
}

/** The list takes planned sessions back: dropping one here takes it off the plan. */
export function TrayDropZone({ className, dragging, onUnplace, children }: {
  className: string; dragging: string | null; onUnplace: (id: string) => void; children: ReactNode;
}) {
  const [over, setOver] = useState(false);
  return (
    <div
      className={`${className}${over ? " drop-over" : ""}`}
      onDragOver={(event) => { if (dragging) { event.preventDefault(); setOver(true); } }}
      onDragLeave={() => setOver(false)}
      onDrop={(event) => {
        event.preventDefault();
        setOver(false);
        const id = event.dataTransfer.getData(dragType) || dragging;
        if (id) onUnplace(id);
      }}
    >
      {children}
    </div>
  );
}

/* The calendar --------------------------------------------------------------------- */

export function PlanCalendar({
  weeks, start, end, blocks, today, trainingDays, matchDays, eventsByDay, plannedByDay, problems, active, disabled,
  onPlace, onSelect, onUnplace, onDragStart, onDragEnd,
}: {
  weeks: string[][]; start: string; end: string; blocks: Block[]; today: string; trainingDays: Set<number>;
  matchDays: Map<string, string>; eventsByDay: Map<string, Segment[]>; plannedByDay: Map<string, PlannedRow[]>;
  problems: Record<string, string>; active: PlanItem | null; disabled: boolean;
  onPlace: (id: string, date: string) => void; onSelect: (id: string | null) => void; onUnplace: (id: string) => void;
  onDragStart: (id: string) => void; onDragEnd: () => void;
}) {
  const [over, setOver] = useState("");
  const blockOn = (date: string) => blocks.find((block) => daysBetween(block.start_date, date) >= 0 && daysBetween(date, block.end_date) >= 0);

  return (
    <div className="plan-scroll">
      <div className="plan-calendar" role="grid" aria-label="Curriculum weeks">
        <div className="plan-weekdays" role="row">
          {weeks[0]?.map((date) => (
            <div role="columnheader" key={date} aria-label={formatWeekday(date, "long")}>
              <span aria-hidden="true">{formatWeekday(date, "short")}</span>
              {trainingDays.has(weekdayIndex(date)) && <span className="plan-training-mark" aria-hidden="true"> · training</span>}
            </div>
          ))}
        </div>
        {weeks.map((week) => (
          <div className="plan-week" role="row" key={week[0]}>
            {week.map((date) => {
              const inRange = date >= start && date <= end;
              const block = inRange ? blockOn(date) : undefined;
              const fixture = matchDays.get(date);
              const existing = eventsByDay.get(date) ?? [];
              const planned = plannedByDay.get(date) ?? [];
              const refusal = active && inRange ? dayRefusal(active.block, date, today, matchDays) : "";
              const target = !!active && inRange && !refusal;
              const tagged = !!block && (date === block.start_date || (weekdayIndex(date) === 0 && date !== start));
              const classes = [
                "plan-cell", !inRange && "outside", inRange && trainingDays.has(weekdayIndex(date)) && "training-day", date < today && "past",
                date === today && "today", target && "target", active && inRange && !target && "refused", over === date && target && "drop-over",
              ].filter(Boolean).join(" ");
              const facts = [
                formatLongDay(date),
                inRange && trainingDays.has(weekdayIndex(date)) ? "training day" : "",
                fixture ? `match day: ${fixture}` : "",
                existing.length ? `${existing.length} on the calendar` : "",
                planned.length ? `${planned.length} planned` : "",
              ].filter(Boolean).join(", ");
              const label = !active || !inRange ? facts : target ? `Place ${active.session.title} on ${facts}` : `${facts}. ${refusal}`;
              const place = (event: MouseEvent<HTMLDivElement>) => {
                if (!active || !inRange || (event.target as HTMLElement).closest("button, a, input")) return;
                onPlace(active.session.id, date);
              };
              return (
                <div
                  className={classes}
                  role="gridcell"
                  key={date}
                  data-date={date}
                  onClick={place}
                  onDragOver={(event) => {
                    if (!target) return;
                    event.preventDefault();
                    event.dataTransfer.dropEffect = "move";
                    if (over !== date) setOver(date);
                  }}
                  onDragLeave={() => { if (over === date) setOver(""); }}
                  onDrop={(event) => {
                    event.preventDefault();
                    setOver("");
                    const id = event.dataTransfer.getData(dragType) || active?.session.id;
                    if (id && inRange) onPlace(id, date);
                  }}
                >
                  <div className="plan-cell-head">
                    <button type="button" className="plan-day" disabled={disabled || !inRange} aria-label={label}
                      onClick={() => { if (active && inRange) onPlace(active.session.id, date); }}>
                      {Number(date.slice(8))}
                      {(date.endsWith("-01") || date === weeks[0][0]) && <span className="plan-month">&nbsp;{formatShortMonth(date)}</span>}
                    </button>
                    {tagged && <span className="plan-block-tag" title={block!.title}>Block {block!.sequence}</span>}
                  </div>
                  {inRange && fixture && <p className="plan-match" title={fixture}>Match day</p>}
                  {(existing.length > 0 || planned.length > 0) && (
                    <ul className="plan-items">
                      {existing.map((segment) => (
                        <li key={segment.event.id}>
                          <span className={`${styles.tone} plan-event`} data-type={segment.event.event_type}
                            title={`${segment.event.title} (${typeLabel(segment.event.event_type)})`}>
                            <span className="plan-time">{segmentTime(segment)}</span> <span className="plan-title">{segment.event.title}</span>
                          </span>
                        </li>
                      ))}
                      {planned.map((row) => (
                        <li key={row.session.id}>
                          <div
                            className={`plan-planned${problems[row.session.id] ? " problem" : ""}${active?.session.id === row.session.id ? " selected" : ""}`}
                            draggable={!disabled}
                            onDragStart={(event) => startDrag(event, row.session.id, onDragStart)}
                            onDragEnd={onDragEnd}
                          >
                            <button type="button" className="plan-planned-pick" disabled={disabled}
                              title={problems[row.session.id] ?? `${row.session.title}: select, then choose another day to move it`}
                              aria-label={`${row.session.title}, planned ${clockLabel(row.time)}${problems[row.session.id] ? `. ${problems[row.session.id]}` : ""}. Select to move it.`}
                              onClick={() => onSelect(active?.session.id === row.session.id ? null : row.session.id)}>
                              <span className="plan-time">{clockLabel(row.time)}</span> <span className="plan-title">{row.session.title}</span>
                            </button>
                            <button type="button" className="plan-remove" disabled={disabled} aria-label={`Take ${row.session.title} off the plan`}
                              onClick={() => onUnplace(row.session.id)}>
                              <X size={13} aria-hidden="true" />
                            </button>
                          </div>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              );
            })}
          </div>
        ))}
      </div>
    </div>
  );
}

export function PlanLegend() {
  return (
    <ul className="plan-legend" aria-label="Legend">
      <li><span className="plan-swatch training" aria-hidden="true" />Training day</li>
      <li><span className="plan-swatch planned" aria-hidden="true" />Planned, not saved yet</li>
      <li><span className={`${styles.tone} plan-swatch existing`} data-type="TRAINING" aria-hidden="true" />Already on the calendar</li>
      <li><span className="plan-swatch match" aria-hidden="true" />Match day: sessions cannot go here</li>
    </ul>
  );
}
