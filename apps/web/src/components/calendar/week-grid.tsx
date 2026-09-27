"use client";

import { Plus } from "lucide-react";
import { useMemo, type MouseEvent } from "react";
import type { CalendarEvent } from "../../lib/types";
import { formatHour, formatLongDay, formatSpan, formatWeekday, wallClock } from "./dates";
import { allDayBars, hourRange, isCancelled, layoutDay, segmentLabel, segmentRange, typeLabel, type Segment } from "./model";
import styles from "./calendar.module.css";

const HOUR_HEIGHT = 48;
const MIN_BLOCK_HEIGHT = 22;

/**
 * Seven day columns on an hour grid. Events of 24 hours or more run as bars across the all-day
 * row; shorter ones sit at their times, side by side where they overlap. Clicking an empty slot
 * adds an event at that half hour; the "+" in each day's header does the same from the keyboard.
 */
export function WeekGrid({
  days, selected, today, now, timezone, byDay, labelledBy, highlight, onOpen, onAdd,
}: {
  days: string[]; selected: string; today: string; now: number; timezone: string; byDay: Map<string, Segment[]>;
  labelledBy: string; highlight: string; onOpen: (event: CalendarEvent) => void; onAdd: (date: string, minutes?: number) => void;
}) {
  const layout = useMemo(() => {
    const timed = days.map((date) => (byDay.get(date) ?? []).filter((segment) => !segment.long));
    return { columns: timed.map(layoutDay), hours: hourRange(timed.flat()), bars: allDayBars(days, byDay) };
  }, [days, byDay]);
  const { from, to } = layout.hours;
  const offset = (minutes: number) => ((minutes - from * 60) / 60) * HOUR_HEIGHT;
  const clock = wallClock(now, timezone);
  const lanes = layout.bars.reduce((count, bar) => Math.max(count, bar.lane + 1), 0);

  const onColumnClick = (event: MouseEvent<HTMLDivElement>, date: string) => {
    if (event.target !== event.currentTarget) return;
    const y = event.clientY - event.currentTarget.getBoundingClientRect().top;
    const minutes = from * 60 + Math.floor((y / HOUR_HEIGHT) * 2) * 30;
    onAdd(date, Math.min(Math.max(minutes, 0), 23 * 60 + 30));
  };

  return (
    <div className={styles.weekScroll}>
      <div className={styles.weekGrid} role="group" aria-labelledby={labelledBy}>
        <div className={styles.weekHead}>
          <div aria-hidden="true" />
          {days.map((date) => (
            <div className={[styles.dayHead, date === today && styles.today, date === selected && styles.selected].filter(Boolean).join(" ")} key={date}>
              <span className={styles.dayHeadLabel}>
                <span>{formatWeekday(date, "short")}</span>
                <span className={styles.dayHeadNumber} aria-current={date === today ? "date" : undefined}>{Number(date.slice(8))}</span>
              </span>
              <button className={styles.add} type="button" aria-label={`Add event on ${formatLongDay(date)}`} title="Add event" onClick={() => onAdd(date)}>
                <Plus size={14} aria-hidden="true" />
              </button>
            </div>
          ))}
        </div>

        {lanes > 0 && (
          <div className={styles.allDay}>
            <div className={styles.gutterLabel}>All day</div>
            <div className={styles.allDayGrid} style={{ gridTemplateRows: `repeat(${lanes}, auto)` }}>
              {layout.bars.map((bar) => (
                <button
                  key={bar.event.id}
                  className={[styles.tone, styles.bar, bar.before && styles.before, bar.after && styles.after, isCancelled(bar.event) && styles.cancelled, bar.event.id === highlight && styles.focused].filter(Boolean).join(" ")}
                  data-type={bar.event.event_type}
                  style={{ gridColumn: `${bar.from + 1} / ${bar.to + 2}`, gridRow: bar.lane + 1 }}
                  type="button"
                  aria-label={`${bar.event.title}, ${typeLabel(bar.event.event_type)}, ${formatSpan(Date.parse(bar.event.starts_at), Date.parse(bar.event.ends_at), timezone, timezone, "short")}${isCancelled(bar.event) ? ", cancelled" : ""}`}
                  onClick={() => onOpen(bar.event)}
                >
                  <span className={styles.eventTitle}>{bar.event.title}</span>
                </button>
              ))}
            </div>
          </div>
        )}

        <div className={styles.weekBody} style={{ height: (to - from) * HOUR_HEIGHT }}>
          <div className={styles.hours} aria-hidden="true">
            {Array.from({ length: to - from }, (_, index) => (
              <span className={styles.hourLabel} key={index} style={{ top: index * HOUR_HEIGHT }}>{formatHour(from + index)}</span>
            ))}
          </div>
          {days.map((date, index) => (
            <div
              className={[styles.column, date === today && styles.todayColumn].filter(Boolean).join(" ")}
              key={date}
              onClick={(event) => onColumnClick(event, date)}
            >
              {layout.columns[index].map((segment) => {
                const height = Math.max(MIN_BLOCK_HEIGHT, ((segment.end - segment.start) / 60) * HOUR_HEIGHT - 2);
                return (
                  <button
                    key={segment.event.id}
                    className={[styles.tone, styles.block, isCancelled(segment.event) && styles.cancelled, segment.event.id === highlight && styles.focused].filter(Boolean).join(" ")}
                    data-type={segment.event.event_type}
                    style={{
                      top: offset(segment.start) + 1, height,
                      left: `calc(${(segment.column / segment.columns) * 100}% + 2px)`, width: `calc(${100 / segment.columns}% - 4px)`,
                    }}
                    type="button"
                    aria-label={`${segmentLabel(segment)}, ${formatLongDay(date)}`}
                    onClick={() => onOpen(segment.event)}
                  >
                    <span className={styles.eventTitle}>{segment.event.title}</span>
                    {height >= 36 && <span className={styles.blockTime}>{segmentRange(segment)}</span>}
                    {height >= 56 && segment.event.location && <span className={styles.blockMeta}>{segment.event.location}</span>}
                  </button>
                );
              })}
              {date === clock.date && clock.minutes >= from * 60 && clock.minutes <= to * 60 && (
                <div className={styles.nowLine} style={{ top: offset(clock.minutes) }} aria-hidden="true" />
              )}
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
