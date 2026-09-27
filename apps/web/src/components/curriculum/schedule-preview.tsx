"use client";

import Link from "next/link";
import {
  clockIn, daysBetween, formatDay, formatInstant, formatRange, isDate, zonedRFC3339,
  type Block, type SchedulePreview, type Slot,
} from "../../lib/curriculum";
import { LoadBadge, StatusBadge } from "./common";

export type RowChoice = { include: boolean; date: string; time: string };

/** A preview slot the coach can still send: an approved session that is not on the calendar. */
export function selectable(slot: Slot): boolean {
  return (slot.status === "READY" || slot.status === "CONFLICT") && slot.training_status === "APPROVED";
}

export function initialChoices(preview: SchedulePreview): Record<string, RowChoice> {
  const choices: Record<string, RowChoice> = {};
  for (const slot of preview.slots) {
    if (!selectable(slot)) continue;
    // Conflicting slots start excluded: the coach moves them, then includes them.
    choices[slot.training_id] = { include: slot.status === "READY", date: slot.date, time: clockIn(slot.starts_at, preview.timezone) };
  }
  return choices;
}

export type Planned = { slot: Slot; starts: string; startMs: number; endMs: number };

export function planned(preview: SchedulePreview, choices: Record<string, RowChoice>): Planned[] {
  return preview.slots.flatMap((slot) => {
    const choice = choices[slot.training_id];
    if (!choice?.include || !isDate(choice.date) || !/^\d{2}:\d{2}$/.test(choice.time)) return [];
    const starts = zonedRFC3339(choice.date, choice.time, preview.timezone);
    const startMs = Date.parse(starts);
    const endMs = startMs + slot.duration_minutes * 60000;
    return [{ slot, starts, startMs, endMs }];
  });
}

/**
 * Checks the coach's choices against what the page already knows, so obvious problems show
 * before confirming. The server re-checks everything; these checks only save a round trip.
 */
export function rowProblems(preview: SchedulePreview, choices: Record<string, RowChoice>, blocks: Block[], checkedAt: number): Record<string, string> {
  const problems: Record<string, string> = {};
  const matchDays = new Map(preview.skipped_days.filter((day) => day.reason === "MATCH_DAY").map((day) => [day.date, day.detail]));
  const rows = planned(preview, choices);
  for (const slot of preview.slots) {
    const choice = choices[slot.training_id];
    if (!choice?.include) continue;
    if (!isDate(choice.date)) { problems[slot.training_id] = "Choose a date."; continue; }
    if (!/^\d{2}:\d{2}$/.test(choice.time)) { problems[slot.training_id] = "Choose a start time."; continue; }
    const block = blocks.find((item) => item.id === slot.block_id);
    if (block && (daysBetween(block.start_date, choice.date) < 0 || daysBetween(choice.date, block.end_date) < 0)) {
      problems[slot.training_id] = `Choose a day inside block ${block.sequence} (${formatRange(block.start_date, block.end_date)}).`;
      continue;
    }
    if (matchDays.has(choice.date)) { problems[slot.training_id] = `That day is a match day (${matchDays.get(choice.date)}).`; continue; }
    const row = rows.find((item) => item.slot.training_id === slot.training_id);
    if (!row) continue;
    if (row.startMs <= checkedAt) { problems[slot.training_id] = "That time has already passed."; continue; }
    // A booking the preview found at the proposed time still blocks the row until it is moved.
    const booked = slot.conflicts.find((conflict) => Date.parse(conflict.starts_at) < row.endMs && row.startMs < Date.parse(conflict.ends_at));
    if (booked) problems[slot.training_id] = `Still overlaps “${booked.title}”. Move it to a free time or day.`;
  }
  // Sessions of one team cannot overlap each other, or sessions already on the calendar.
  const existing = preview.slots.filter((slot) => slot.status === "SCHEDULED" || slot.status === "COMPLETED")
    .map((slot) => ({ title: slot.title, startMs: Date.parse(slot.starts_at), endMs: Date.parse(slot.ends_at) }));
  for (const row of rows) {
    if (problems[row.slot.training_id]) continue;
    const clash = rows.find((other) => other !== row && other.startMs < row.endMs && row.startMs < other.endMs)
      ?? existing.find((other) => other.startMs < row.endMs && row.startMs < other.endMs);
    if (clash) problems[row.slot.training_id] = `Overlaps “${"slot" in clash ? clash.slot.title : clash.title}”. Give them different times.`;
  }
  return problems;
}

export function PreviewTable({ preview, choices, problems, blocks, disabled, onChange }: {
  preview: SchedulePreview; choices: Record<string, RowChoice>; problems: Record<string, string>; blocks: Block[];
  disabled: boolean; onChange: (trainingId: string, choice: RowChoice) => void;
}) {
  const tz = preview.timezone;
  if (!preview.slots.length) {
    return <p className="muted small">No session could be placed. The list below says why for each linked session.</p>;
  }
  return (
    <div className="table-wrap schedule-wrap">
      <table className="schedule-table">
        <caption className="visually-hidden">Proposed training days in {tz}</caption>
        <thead>
          <tr>
            <th scope="col">Include</th><th scope="col">Date</th><th scope="col">Time</th><th scope="col">Session</th>
            <th scope="col">Load</th><th scope="col">Status</th><th scope="col">Warnings</th>
          </tr>
        </thead>
        <tbody>
          {preview.slots.map((slot) => {
            const choice = choices[slot.training_id];
            const block = blocks.find((item) => item.id === slot.block_id);
            const problem = problems[slot.training_id];
            const changed = !!choice && (choice.date !== slot.date || choice.time !== clockIn(slot.starts_at, tz));
            const endClock = clockIn(slot.ends_at, tz);
            return (
              <tr key={slot.training_id} className={choice?.include ? "included" : undefined}>
                <td data-label="Include">
                  {choice ? (
                    <input type="checkbox" className="row-check" checked={choice.include} disabled={disabled}
                      aria-label={`Include ${slot.title}`} onChange={(event) => onChange(slot.training_id, { ...choice, include: event.target.checked })} />
                  ) : <span className="muted small">{slot.status === "BLOCKED" ? "Not yet" : "On the calendar"}</span>}
                </td>
                <td data-label="Date">
                  {choice ? (
                    <>
                      <input type="date" value={choice.date} disabled={disabled} min={block?.start_date} max={block?.end_date}
                        aria-label={`Date for ${slot.title}`} onChange={(event) => onChange(slot.training_id, { ...choice, date: event.target.value })} />
                      {isDate(choice.date) && <div className="muted small">{formatDay(choice.date)}</div>}
                    </>
                  ) : formatDay(slot.date)}
                </td>
                <td data-label="Time">
                  {choice ? (
                    <>
                      <input type="time" value={choice.time} disabled={disabled} aria-label={`Start time for ${slot.title}`}
                        onChange={(event) => onChange(slot.training_id, { ...choice, time: event.target.value })} />
                      <div className="muted small">{slot.duration_minutes} min</div>
                    </>
                  ) : `${clockIn(slot.starts_at, tz)}–${endClock}`}
                </td>
                <td data-label="Session">
                  <Link href={`/training/${slot.training_id}`}>{slot.title}</Link>
                  <div className="muted small">Block {slot.block_sequence}: {slot.block_title}</div>
                  {slot.location && <div className="muted small">{slot.location}</div>}
                </td>
                <td data-label="Load"><LoadBadge load={slot.training_load} /></td>
                <td data-label="Status">
                  <StatusBadge status={slot.status} />
                  {slot.message && <div className="small">{slot.message}</div>}
                  {slot.status === "BLOCKED" && <div className="small"><Link href={`/training/${slot.training_id}`}>Approve it</Link></div>}
                </td>
                <td data-label="Warnings">
                  {problem && <p className="field-error" role="alert">{problem}</p>}
                  {changed && !problem && <p className="small">Moved from {formatDay(slot.date, false)} {clockIn(slot.starts_at, tz)}; checked again when you confirm.</p>}
                  {!changed && slot.conflicts.length > 0 && (
                    <ul className="curriculum-list small">
                      {slot.conflicts.map((conflict, index) => (
                        <li key={`${conflict.event_id ?? "other"}-${index}`}>
                          Overlaps {conflict.title}{conflict.event_type && ` (${conflict.event_type.replace(/_/g, " ").toLowerCase()})`},{" "}
                          {formatInstant(conflict.starts_at, tz)}–{clockIn(conflict.ends_at, tz)}
                        </li>
                      ))}
                    </ul>
                  )}
                  {slot.warnings.length > 0 && <ul className="curriculum-list small warning-text">{slot.warnings.map((warning, index) => <li key={`${index}-${warning}`}>{warning}</li>)}</ul>}
                  {!problem && !changed && !slot.conflicts.length && !slot.warnings.length && <span className="muted small">None</span>}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
