"use client";

import { ChevronLeft, ChevronRight } from "lucide-react";
import { useId } from "react";
import type { CalendarView } from "./dates";
import { eventTypes } from "./model";
import styles from "./calendar.module.css";

const views: { value: CalendarView; label: string }[] = [{ value: "month", label: "Month" }, { value: "week", label: "Week" }];

export function CalendarToolbar({
  view, onView, title, titleId, onPrevious, onToday, onNext, loading, showCancelled, onShowCancelled, hiddenCancelled,
}: {
  view: CalendarView; onView: (view: CalendarView) => void; title: string; titleId: string;
  onPrevious: () => void; onToday: () => void; onNext: () => void; loading: boolean;
  showCancelled: boolean; onShowCancelled: (show: boolean) => void; hiddenCancelled: number;
}) {
  const id = useId();
  const unit = view === "month" ? "month" : "week";
  return (
    <div className={styles.toolbar}>
      <div className={styles.nav}>
        <button className={`button secondary small ${styles.navIcon}`} type="button" onClick={onPrevious} aria-label={`Previous ${unit}`}>
          <ChevronLeft size={18} aria-hidden="true" />
        </button>
        <button className="button secondary small" type="button" onClick={onToday}>Today</button>
        <button className={`button secondary small ${styles.navIcon}`} type="button" onClick={onNext} aria-label={`Next ${unit}`}>
          <ChevronRight size={18} aria-hidden="true" />
        </button>
        <h2 className={styles.title} id={titleId} aria-live="polite">{title}</h2>
        <span className={styles.status} role="status">
          {loading && <><span className={styles.pulse} aria-hidden="true" />Loading schedule…</>}
        </span>
      </div>
      <div className={styles.options}>
        <label className={styles.check} htmlFor={`${id}-cancelled`}>
          <input id={`${id}-cancelled`} type="checkbox" checked={showCancelled} onChange={(event) => onShowCancelled(event.target.checked)} />
          Show cancelled{!showCancelled && hiddenCancelled > 0 && <span className="muted small">({hiddenCancelled} hidden)</span>}
        </label>
        <div className={styles.segmented} role="group" aria-label="Calendar view">
          {views.map((item) => (
            <button key={item.value} type="button" aria-pressed={view === item.value} onClick={() => onView(item.value)}>{item.label}</button>
          ))}
        </div>
      </div>
    </div>
  );
}

export function Legend() {
  return (
    <ul className={styles.legend} aria-label="Event types">
      {eventTypes.map((type) => (
        <li key={type.value}><span className={`${styles.tone} ${styles.swatch}`} data-type={type.value} aria-hidden="true" />{type.label}</li>
      ))}
    </ul>
  );
}
