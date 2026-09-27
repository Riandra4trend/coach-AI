"use client";

import Link from "next/link";
import { X } from "lucide-react";
import { useEffect, useMemo, useState, type DragEvent } from "react";
import type { CalendarEvent } from "../../lib/types";
import { clockIn, dateIn, daysBetween, formatDay, formatRange, type Block, type SchedulePreview } from "../../lib/curriculum";
import { addDays, formatLongDay, formatShortMonth, formatWeekday, startOfWeek, weekdayIndex } from "../calendar/dates";
import { LoadBadge } from "./common";
import { dropProblem, matchDays, type PlanItem, type RowChoice } from "./schedule-preview";
import calendarStyles from "../calendar/calendar.module.css";

const weekdayNames = ["MONDAY", "TUESDAY", "WEDNESDAY", "THURSDAY", "FRIDAY", "SATURDAY", "SUNDAY"];
const dragType = "text/plain";

/**
 * The schedule page's board: the curriculum's approved sessions on the left, its weeks on the
 * right. A session is dragged onto a day, onto another day to move it, or back to the list to
 * take it off. Without a mouse, "Place" picks a session and the highlighted days become
 * buttons. Only days the session may take accept it; the rest say why.
 */
export function PlannerBoard({ items, choices, problems, preview, start, end, blocks, events, trainingDays, today, disabled, onChange, onReset }: {
  items: PlanItem[]; choices: Record<string, RowChoice>; problems: Record<string, string>; preview: SchedulePreview;
  start: string; end: string; blocks: Block[]; events: CalendarEvent[]; trainingDays: string[]; today: string;
  disabled: boolean; onChange: (trainingId: string, choice: RowChoice) => void; onReset: () => void;
}) {
  const tz = preview.timezone;
  const [dragging, setDragging] = useState<string | null>(null);
  const [picked, setPicked] = useState<string | null>(null);
  const [over, setOver] = useState("");
  const [message, setMessage] = useState("");

  const byId = useMemo(() => new Map(items.map((item) => [item.trainingId, item])), [items]);
  const matches = useMemo(() => matchDays(preview, events), [preview, events]);
  const skipped = useMemo(() => new Set(preview.skipped_days.filter((day) => day.reason === "SKIP_DATE").map((day) => day.date)), [preview]);
  const training = useMemo(() => new Set(trainingDays.map((day) => day.toUpperCase())), [trainingDays]);
  const weeks = useMemo(() => {
    const first = startOfWeek(start);
    const count = Math.max(1, Math.ceil((daysBetween(first, end) + 1) / 7));
    return Array.from({ length: count }, (_, week) => Array.from({ length: 7 }, (_, day) => addDays(first, week * 7 + day)));
  }, [start, end]);
  const eventsByDay = useMemo(() => {
    const days = new Map<string, CalendarEvent[]>();
    for (const event of events) {
      if (event.status === "CANCELLED") continue;
      const date = dateIn(event.starts_at, tz);
      days.set(date, [...(days.get(date) ?? []), event]);
    }
    return days;
  }, [events, tz]);
  const placedByDay = useMemo(() => {
    const days = new Map<string, PlanItem[]>();
    for (const item of items) {
      const choice = choices[item.trainingId];
      if (choice?.include && choice.date) days.set(choice.date, [...(days.get(choice.date) ?? []), item]);
    }
    for (const list of days.values()) list.sort((a, b) => choices[a.trainingId].time.localeCompare(choices[b.trainingId].time));
    return days;
  }, [items, choices]);
  // Draft sessions shown with "Also show draft sessions": where they would go once approved.
  const draftsByDay = useMemo(() => {
    const days = new Map<string, string[]>();
    for (const slot of preview.slots) {
      if (slot.status === "BLOCKED") days.set(slot.date, [...(days.get(slot.date) ?? []), slot.title]);
    }
    return days;
  }, [preview]);

  // Escape puts a picked session back.
  useEffect(() => {
    if (!picked) return;
    const onKey = (event: KeyboardEvent) => { if (event.key === "Escape") setPicked(null); };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [picked]);

  const active = byId.get(dragging ?? picked ?? "");
  const placedCount = items.filter((item) => choices[item.trainingId]?.include && choices[item.trainingId]?.date).length;

  function place(trainingId: string, date: string) {
    const item = byId.get(trainingId);
    const choice = choices[trainingId];
    setPicked(null);
    setOver("");
    if (!item || !choice) return;
    const problem = dropProblem(item, date, today, matches, skipped);
    if (problem) { setMessage(problem); return; }
    const time = /^\d{2}:\d{2}$/.test(choice.time) ? choice.time : preview.start_time.slice(0, 5);
    onChange(trainingId, { include: true, date, time });
    const usual = training.has(weekdayNames[weekdayIndex(date)]) ? "" : " It is not one of the team's usual training days.";
    setMessage(`Placed “${item.title}” on ${formatLongDay(date)} at ${time}.${usual}`);
  }
  function pickChip(item: PlanItem) {
    setPicked(item.trainingId);
    setMessage(`Choose a highlighted day for “${item.title}”, or press Escape.`);
  }
  function unplace(trainingId: string) {
    const item = byId.get(trainingId);
    const choice = choices[trainingId];
    if (!item || !choice) return;
    onChange(trainingId, { ...choice, include: false, date: "" });
    setMessage(`Took “${item.title}” off the calendar.`);
  }

  const dragProps = (trainingId: string) => ({
    draggable: !disabled,
    onDragStart: (event: DragEvent) => {
      event.dataTransfer.setData(dragType, trainingId);
      event.dataTransfer.effectAllowed = "move";
      setDragging(trainingId);
      setPicked(null);
    },
    onDragEnd: () => { setDragging(null); setOver(""); },
  });
  const dropProps = (date: string) => ({
    onDragOver: (event: DragEvent) => {
      if (!active || dropProblem(active, date, today, matches, skipped)) return;
      event.preventDefault();
      event.dataTransfer.dropEffect = "move";
      if (over !== date) setOver(date);
    },
    onDragLeave: () => { if (over === date) setOver(""); },
    onDrop: (event: DragEvent) => {
      event.preventDefault();
      const trainingId = event.dataTransfer.getData(dragType);
      setDragging(null);
      if (trainingId) place(trainingId, date);
    },
  });
  // The list takes a session back when it is dropped there.
  const listDrop = {
    onDragOver: (event: DragEvent) => {
      if (active && choices[active.trainingId]?.include) { event.preventDefault(); event.dataTransfer.dropEffect = "move"; }
    },
    onDrop: (event: DragEvent) => {
      event.preventDefault();
      const trainingId = event.dataTransfer.getData(dragType);
      setDragging(null);
      if (trainingId && choices[trainingId]?.include) unplace(trainingId);
    },
  };

  const blockFor = (week: string[]) => blocks.find((block) => week.some((date) => daysBetween(block.start_date, date) >= 0 && daysBetween(date, block.end_date) >= 0));

  return (
    <div className={`planner${active ? " is-planning" : ""}`}>
      <section className="planner-list" aria-labelledby="planner-list-heading" {...listDrop}>
        <div className="planner-list-head">
          <h3 id="planner-list-heading">Sessions</h3>
          <span className="muted small">{placedCount} of {items.length} placed</span>
        </div>
        <p className="muted small">
          Drag a session onto a day, or choose Place and then a day. Drag it back here to take it off. Nothing is added until you confirm.
        </p>
        {items.length > 0 && (
          <div className="row">
            <button className="button secondary small" type="button" disabled={disabled} onClick={() => { onReset(); setMessage("Back to the suggested days."); }}>
              Use suggested days
            </button>
            <button className="button secondary small" type="button" disabled={disabled || placedCount === 0}
              onClick={() => { items.forEach((item) => { const choice = choices[item.trainingId]; if (choice?.include) onChange(item.trainingId, { ...choice, include: false, date: "" }); }); setMessage("Cleared the board."); }}>
              Clear board
            </button>
          </div>
        )}
        {items.length === 0 && <p className="muted small">No approved session is waiting for a day. Approve sessions on the Training page, then refresh the preview.</p>}
        {blocks.map((block) => {
          const own = items.filter((item) => item.block.id === block.id);
          if (!own.length) return null;
          return (
            <div key={block.id} className="planner-group">
              <h4>Block {block.sequence}: {block.title}<span className="muted"> · {formatRange(block.start_date, block.end_date)}</span></h4>
              <ul className="planner-cards">
                {own.map((item) => {
                  const choice = choices[item.trainingId];
                  const placed = !!choice?.include && !!choice.date;
                  const problem = problems[item.trainingId];
                  const suggestion = !placed && item.slot?.status === "CONFLICT" ? item.slot : undefined;
                  return (
                    <li key={item.trainingId} className={`plan-card${placed ? " is-placed" : ""}${picked === item.trainingId ? " is-picked" : ""}${problem ? " has-problem" : ""}`}>
                      {/* Only the header drags: inputs inside a draggable element cannot be focused in Firefox. */}
                      <div className="plan-card-drag" {...dragProps(item.trainingId)}>
                        <div className="plan-card-head">
                          <span className="plan-grip" aria-hidden="true">⋮⋮</span>
                          <strong>{item.title}</strong>
                          <LoadBadge load={item.load} />
                        </div>
                        <div className="plan-card-when small">
                          {placed ? <>{formatDay(choice.date, false)} · {choice.time}–{endClock(choice.time, item.duration)}</> : <span className="muted">Not on the calendar yet</span>}
                          <span className="muted"> · {item.duration} min · <Link href={`/training/${item.trainingId}`} draggable={false}>Open</Link></span>
                        </div>
                      </div>
                      {suggestion && (
                        <p className="small muted">Suggested {formatDay(suggestion.date, false)} clashes with {suggestion.conflicts.map((conflict) => conflict.title).join(", ")}.</p>
                      )}
                      {problem && <p className="field-error">{problem}</p>}
                      <div className="plan-card-actions">
                        <label className="plan-time">
                          <span>Start</span>
                          <input type="time" value={choice?.time ?? ""} disabled={disabled} aria-label={`Start time for ${item.title}`}
                            onChange={(event) => choice && onChange(item.trainingId, { ...choice, time: event.target.value })} />
                        </label>
                        <button className="button secondary small" type="button" disabled={disabled} aria-pressed={picked === item.trainingId}
                          onClick={() => { setPicked(picked === item.trainingId ? null : item.trainingId); setMessage(picked === item.trainingId ? "" : `Choose a highlighted day for “${item.title}”, or press Escape.`); }}>
                          {picked === item.trainingId ? "Cancel" : placed ? "Move" : "Place"}
                        </button>
                        {placed && (
                          <button className="button secondary small" type="button" disabled={disabled} onClick={() => unplace(item.trainingId)}>Remove</button>
                        )}
                      </div>
                    </li>
                  );
                })}
              </ul>
            </div>
          );
        })}
      </section>

      <section className="planner-board" aria-label={`Calendar from ${formatRange(start, end)}`}>
        <p className="visually-hidden" role="status" aria-live="polite">{message}</p>
        {message && <p className="planner-message small" aria-hidden="true">{message}</p>}
        <div className="plan-grid">
          <div className="plan-weekdays" aria-hidden="true">
            {weeks[0].map((date) => <div key={date}>{formatWeekday(date, "short")}</div>)}
          </div>
          {weeks.map((week) => {
            const block = blockFor(week);
            return (
              <div key={week[0]} className="plan-week">
                <div className="plan-week-label small">
                  Week of {formatDay(week[0], false)}{block && <span className="muted"> · Block {block.sequence}: {block.title}</span>}
                </div>
                <div className="plan-days">
                  {week.map((date) => {
                    const inRange = daysBetween(start, date) >= 0 && daysBetween(date, end) >= 0;
                    const problem = active ? dropProblem(active, date, today, matches, skipped) : "";
                    const target = !!active && !problem;
                    const placedHere = placedByDay.get(date) ?? [];
                    const classes = [
                      "plan-day", !inRange && "is-outside", daysBetween(today, date) < 0 && "is-past",
                      training.has(weekdayNames[weekdayIndex(date)]) && "is-training", matches.has(date) && "is-match",
                      target && "is-target", active && !target && "is-blocked", over === date && "is-over",
                    ].filter(Boolean).join(" ");
                    return (
                      <div key={date} className={classes} data-date={date} {...dropProps(date)} title={active && problem ? problem : undefined}>
                        <div className="plan-day-head">
                          <span className="plan-day-number">{Number(date.slice(8))}{(date.endsWith("-01") || date === week[0]) && ` ${formatShortMonth(date)}`}</span>
                          {matches.has(date) && <span className="badge red" title={matches.get(date)}>Match</span>}
                          {skipped.has(date) && <span className="badge">Kept free</span>}
                        </div>
                        {(eventsByDay.get(date) ?? []).map((event) => (
                          <div key={event.id} className={`${calendarStyles.tone} plan-event`} data-type={event.event_type} title={event.title}>
                            {clockIn(event.starts_at, tz)} {event.title}
                          </div>
                        ))}
                        {(draftsByDay.get(date) ?? []).map((title) => (
                          <div key={title} className="plan-draft" title="Approve it on the Training page before it can be scheduled">Draft: {title}</div>
                        ))}
                        {placedHere.map((item) => (
                          <div key={item.trainingId} className={`plan-chip${problems[item.trainingId] ? " has-problem" : ""}${picked === item.trainingId ? " is-picked" : ""}`}
                            {...dragProps(item.trainingId)} title={problems[item.trainingId] || item.title}>
                            {/* A span, not a button: Firefox starts no drag from a button. */}
                            <span className="plan-chip-body" role="button" tabIndex={disabled ? -1 : 0} aria-disabled={disabled}
                              aria-label={`${item.title}, ${formatLongDay(date)} at ${choices[item.trainingId].time}. Move it`}
                              onClick={() => !disabled && pickChip(item)}
                              onKeyDown={(event) => { if (!disabled && (event.key === "Enter" || event.key === " ")) { event.preventDefault(); pickChip(item); } }}>
                              <span className="plan-chip-time">{choices[item.trainingId].time}</span> {item.title}
                            </span>
                            <button type="button" className="plan-chip-remove" disabled={disabled} aria-label={`Take ${item.title} off ${formatLongDay(date)}`}
                              onClick={() => unplace(item.trainingId)}>
                              <X size={12} aria-hidden="true" />
                            </button>
                          </div>
                        ))}
                        {picked && target && (
                          <button type="button" className="plan-day-pick" onClick={() => place(picked, date)}
                            aria-label={`Place ${byId.get(picked)?.title} on ${formatLongDay(date)}`}>
                            Place here
                          </button>
                        )}
                      </div>
                    );
                  })}
                </div>
              </div>
            );
          })}
        </div>
      </section>
    </div>
  );
}

function endClock(time: string, minutes: number): string {
  const [hour, minute] = time.split(":").map(Number);
  if (Number.isNaN(hour) || Number.isNaN(minute)) return "";
  const total = (hour * 60 + minute + minutes) % 1440;
  return `${String(Math.floor(total / 60)).padStart(2, "0")}:${String(total % 60).padStart(2, "0")}`;
}
