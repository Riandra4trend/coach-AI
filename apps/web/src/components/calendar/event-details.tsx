"use client";

import Link from "next/link";
import type { CalendarEvent } from "../../lib/types";
import { Confirm, ErrorNotice } from "../ui";
import { formatDuration, formatSpan } from "./dates";
import { isCancelled, typeLabel } from "./model";
import styles from "./calendar.module.css";

/** "Tuesday 29 September 2026, 18:00 – 19:30" in the event's own zone, for the dialog's description. */
export function eventWhen(event: CalendarEvent, fallbackZone: string): string {
  return formatSpan(Date.parse(event.starts_at), Date.parse(event.ends_at), event.timezone || fallbackZone, fallbackZone);
}

/**
 * The body of the event dialog: what, where and the coach's actions. Times are shown in the zone the
 * event was booked in; when that differs from the academy's, the academy time is listed as well.
 */
export function EventDetails({ event, timezone, facilityName, error, onEdit, onCancel }: {
  event: CalendarEvent; timezone: string; facilityName: string; error: unknown;
  onEdit: () => void; onCancel: () => Promise<void>;
}) {
  const cancelled = isCancelled(event);
  const startMs = Date.parse(event.starts_at);
  const endMs = Date.parse(event.ends_at);
  const zone = event.timezone || timezone;
  return (
    <>
      <div className={styles.detailBadges}>
        <span className={`${styles.tone} ${styles.typeBadge}`} data-type={event.event_type}>
          <span className={styles.dot} aria-hidden="true" />
          {typeLabel(event.event_type)}
        </span>
        {cancelled ? <span className="badge red">Cancelled</span> : <span className="badge green">Confirmed</span>}
        <span className="badge">{formatDuration(endMs - startMs)}</span>
      </div>
      <dl className={styles.facts}>
        <dt>Time zone</dt>
        <dd>{zone}</dd>
        {zone !== timezone && (
          <>
            <dt>Academy time</dt>
            <dd>{formatSpan(startMs, endMs, timezone, timezone)} ({timezone})</dd>
          </>
        )}
        <dt>Location</dt>
        <dd>{event.location || <span className="muted">Not set</span>}</dd>
        <dt>Facility</dt>
        <dd>{event.facility_id ? facilityName || <span className="muted">Unknown facility</span> : <span className="muted">None booked</span>}</dd>
        {event.description && (
          <>
            <dt>Notes</dt>
            <dd className={styles.notes}>{event.description}</dd>
          </>
        )}
      </dl>
      <ErrorNotice error={error} />
      <div className="actions">
        {event.training_id && <Link className="button secondary" href={`/training/${event.training_id}`}>Open training plan</Link>}
        {!cancelled && (
          <>
            <button className="button secondary" type="button" onClick={onEdit}>Edit</button>
            <Confirm label="Cancel" title={`Cancel ${event.title}?`} onConfirm={() => void onCancel()}>
              The event is marked cancelled and removed from any connected Google Calendar. A linked training plan
              returns to approved so it can be rescheduled.
            </Confirm>
          </>
        )}
      </div>
    </>
  );
}
