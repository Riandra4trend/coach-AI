"use client";

import Link from "next/link";
import { Plus } from "lucide-react";
import type { Ref } from "react";
import type { CalendarEvent } from "../../lib/types";
import { formatLongDay } from "./dates";
import { isCancelled, segmentRange, typeLabel, type Segment } from "./model";
import styles from "./calendar.module.css";

/**
 * The selected day's events as a list under the month grid. It is the full list when a cell
 * overflows, the only list on narrow screens where cells show dots, and the keyboard route to a
 * day's events, which the grid keeps out of the tab order.
 */
export function DayPanel({ date, today, segments, headingRef, facilityNames, onOpen, onAdd }: {
  date: string; today: string; segments: Segment[]; headingRef: Ref<HTMLHeadingElement>;
  facilityNames: Map<string, string>; onOpen: (event: CalendarEvent) => void; onAdd: (date: string) => void;
}) {
  const day = formatLongDay(date);
  return (
    <section className={styles.panel} aria-label={`Events on ${day}`}>
      <div className={styles.panelHead}>
        <h3 ref={headingRef} tabIndex={-1}>{day}{date === today && <span className="muted"> · Today</span>}</h3>
        <button className="button secondary small" type="button" onClick={() => onAdd(date)} aria-label={`Add event on ${day}`}>
          <Plus size={16} aria-hidden="true" />Add event
        </button>
      </div>
      {segments.length === 0 ? (
        <p className={styles.hint}>Nothing scheduled on this day.</p>
      ) : (
        <ul className={styles.agenda}>
          {segments.map((segment) => {
            const { event } = segment;
            const facility = event.facility_id ? facilityNames.get(event.facility_id) : "";
            return (
              <li key={event.id}>
                <button
                  className={[styles.tone, styles.agendaItem, isCancelled(event) && styles.cancelled].filter(Boolean).join(" ")}
                  data-type={event.event_type}
                  type="button"
                  onClick={() => onOpen(event)}
                >
                  <span className={styles.agendaTime}>{segmentRange(segment)}</span>
                  <span className={styles.agendaMain}>
                    <strong>{event.title}</strong>
                    <span className={styles.agendaMeta}>
                      <span className={styles.typeBadge}><span className={styles.dot} aria-hidden="true" />{typeLabel(event.event_type)}</span>
                      {isCancelled(event) && <span className="badge red">Cancelled</span>}
                      {event.location && <span>{event.location}</span>}
                      {facility && <span>{facility}</span>}
                    </span>
                  </span>
                </button>
                {event.training_id && (
                  <Link className={styles.agendaLink} href={`/training/${event.training_id}`}>Open training plan</Link>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
