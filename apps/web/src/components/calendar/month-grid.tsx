"use client";

import { Plus } from "lucide-react";
import { useEffect, useRef, type KeyboardEvent, type MouseEvent } from "react";
import type { CalendarEvent } from "../../lib/types";
import { addDays, addMonths, formatLongDay, formatShortMonth, formatWeekday, monthKey, weekdayIndex } from "./dates";
import { isCancelled, segmentLabel, segmentTime, type Segment } from "./model";
import styles from "./calendar.module.css";

/** A cell holds this many lines of events; beyond it the last line becomes "+N more". */
const LINES = 3;
const DOTS = 4;

export function eventCount(count: number): string { return count === 0 ? "no events" : count === 1 ? "1 event" : `${count} events`; }

function dayLabel(date: string, count: number, today: string): string {
  return `${formatLongDay(date)}, ${eventCount(count)}${date === today ? ", today" : ""}`;
}

/** The day a key press moves to, or null for keys the grid does not handle. */
function keyTarget(key: string, date: string): string | null {
  switch (key) {
    case "ArrowLeft": return addDays(date, -1);
    case "ArrowRight": return addDays(date, 1);
    case "ArrowUp": return addDays(date, -7);
    case "ArrowDown": return addDays(date, 7);
    case "Home": return addDays(date, -weekdayIndex(date));
    case "End": return addDays(date, 6 - weekdayIndex(date));
    case "PageUp": return addMonths(date, -1);
    case "PageDown": return addMonths(date, 1);
    default: return null;
  }
}

/**
 * Six weeks around the selected month. Arrow keys move the selected day (and page to the next or
 * previous month at the edges); only the selected day's button is in the tab order. Clicking a
 * cell's empty space adds an event on that day; on narrow screens it selects the day instead, and
 * the panel under the grid lists it.
 */
export function MonthGrid({
  days, selected, today, byDay, labelledBy, narrow, highlight, onSelect, onOpen, onAdd, onMore,
}: {
  days: string[]; selected: string; today: string; byDay: Map<string, Segment[]>; labelledBy: string; narrow: boolean;
  highlight: string; onSelect: (date: string) => void; onOpen: (event: CalendarEvent) => void;
  onAdd: (date: string) => void; onMore: (date: string) => void;
}) {
  const month = monthKey(selected);
  const buttons = useRef(new Map<string, HTMLButtonElement>());
  const keyboardMove = useRef(false);

  // After an arrow key the selected day may sit in a newly rendered month, so focus follows it once rendered.
  useEffect(() => {
    if (!keyboardMove.current) return;
    keyboardMove.current = false;
    buttons.current.get(selected)?.focus();
  }, [selected, days]);

  const onKeyDown = (event: KeyboardEvent<HTMLButtonElement>, date: string) => {
    const target = keyTarget(event.key, date);
    if (!target) return;
    event.preventDefault();
    keyboardMove.current = true;
    onSelect(target);
  };
  const onCellClick = (event: MouseEvent<HTMLDivElement>, date: string) => {
    // Only clicks on the cell itself or its empty event area: buttons inside handle their own.
    if ((event.target as HTMLElement).closest("button")) return;
    onSelect(date);
    if (!narrow) onAdd(date);
  };

  const weeks = Array.from({ length: days.length / 7 }, (_, index) => days.slice(index * 7, index * 7 + 7));
  return (
    <div className={styles.month} role="grid" aria-labelledby={labelledBy}>
      <div className={styles.weekdays} role="row">
        {days.slice(0, 7).map((date) => (
          <div className={styles.weekday} role="columnheader" key={date} aria-label={formatWeekday(date, "long")}>
            <span className={styles.wideLabel} aria-hidden="true">{formatWeekday(date, "short")}</span>
            <span className={styles.narrowLabel} aria-hidden="true">{formatWeekday(date, "narrow")}</span>
          </div>
        ))}
      </div>
      {weeks.map((week) => (
        <div className={styles.week} role="row" key={week[0]}>
          {week.map((date) => {
            const segments = byDay.get(date) ?? [];
            const isSelected = date === selected;
            const shown = segments.length > LINES ? segments.slice(0, LINES - 1) : segments;
            const hidden = segments.length - shown.length;
            const classes = [
              styles.cell, monthKey(date) !== month && styles.outside, date === today && styles.today, isSelected && styles.selected,
            ].filter(Boolean).join(" ");
            return (
              <div className={classes} role="gridcell" aria-selected={isSelected} key={date} onClick={(event) => onCellClick(event, date)}>
                <div className={styles.cellHead}>
                  <button
                    ref={(node) => { if (node) buttons.current.set(date, node); else buttons.current.delete(date); }}
                    className={styles.dayNumber}
                    type="button"
                    tabIndex={isSelected ? 0 : -1}
                    aria-label={dayLabel(date, segments.length, today)}
                    aria-current={date === today ? "date" : undefined}
                    onClick={() => onSelect(date)}
                    onKeyDown={(event) => onKeyDown(event, date)}
                  >
                    {Number(date.slice(8))}
                    {date.endsWith("-01") && <span className={styles.wideLabel}>&nbsp;{formatShortMonth(date)}</span>}
                  </button>
                </div>
                <button
                  className={styles.add}
                  type="button"
                  tabIndex={isSelected ? 0 : -1}
                  aria-label={`Add event on ${formatLongDay(date)}`}
                  title="Add event"
                  onClick={() => { onSelect(date); onAdd(date); }}
                >
                  <Plus size={14} aria-hidden="true" />
                </button>
                {segments.length > 0 && (
                  <ul className={styles.pills}>
                    {shown.map((segment) => (
                      <li key={segment.event.id}>
                        <button
                          className={[styles.tone, styles.pill, isCancelled(segment.event) && styles.cancelled, segment.event.id === highlight && styles.focused].filter(Boolean).join(" ")}
                          data-type={segment.event.event_type}
                          type="button"
                          tabIndex={-1}
                          aria-label={segmentLabel(segment)}
                          onClick={() => onOpen(segment.event)}
                        >
                          <span className={styles.pillTime}>{segmentTime(segment)}</span>
                          <span className={styles.eventTitle}>{segment.event.title}</span>
                        </button>
                      </li>
                    ))}
                    {hidden > 0 && (
                      <li>
                        <button className={styles.more} type="button" tabIndex={-1} onClick={() => onMore(date)}>+{hidden} more</button>
                      </li>
                    )}
                  </ul>
                )}
                {segments.length > 0 && (
                  <div className={styles.dots} aria-hidden="true">
                    {segments.slice(0, DOTS).map((segment) => (
                      <span
                        key={segment.event.id}
                        className={[styles.tone, styles.dot, isCancelled(segment.event) && styles.cancelled].filter(Boolean).join(" ")}
                        data-type={segment.event.event_type}
                      />
                    ))}
                    {segments.length > DOTS && <span className={styles.dotsMore}>+</span>}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      ))}
    </div>
  );
}
