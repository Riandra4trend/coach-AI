"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useId, useState } from "react";
import { daysInclusive, formatDay, rangeProblem, resolveRange, todayIn, type AnalyticsWindow, type RangeKind } from "../../lib/analytics";

const kinds: { value: RangeKind; label: string }[] = [
  { value: "30", label: "Last 30 days" },
  { value: "90", label: "Last 90 days" },
  { value: "season", label: "This season" },
  { value: "custom", label: "Custom" },
];

/**
 * The selected range lives in the URL (?range=30|90|season|custom&from&to) so a reload, a shared
 * link and the player pages all show the same period.
 */
export function useAnalyticsRange(season: string, timezone?: string) {
  const params = useSearchParams();
  const router = useRouter();
  const pathname = usePathname();
  const raw = params.get("range");
  const kind: RangeKind = raw === "30" || raw === "90" || raw === "season" || raw === "custom" ? raw : "90";
  const custom = { from: params.get("from") || "", to: params.get("to") || "" };
  const range = resolveRange(kind, todayIn(timezone), season, custom);
  const problem = kind === "custom" ? rangeProblem(custom.from, custom.to) : "";

  const select = (next: RangeKind, dates?: { from: string; to: string }) => {
    const search = new URLSearchParams(params.toString());
    search.set("range", next);
    if (next === "custom" && dates) { search.set("from", dates.from); search.set("to", dates.to); }
    else if (next !== "custom") { search.delete("from"); search.delete("to"); }
    router.replace(`${pathname}?${search.toString()}`, { scroll: false });
  };
  const linkQuery = (() => {
    const search = new URLSearchParams({ range: kind });
    if (kind === "custom") { search.set("from", custom.from); search.set("to", custom.to); }
    return `?${search.toString()}`;
  })();
  return { range, problem, select, linkQuery, ready: !problem };
}

type RangeState = ReturnType<typeof useAnalyticsRange>;

export function RangeFilter({ state, window, pending }: { state: RangeState; window?: AnalyticsWindow; pending?: boolean }) {
  const id = useId();
  const { range, problem, select } = state;
  const [draft, setDraft] = useState({ from: range.from, to: range.to });
  const [draftError, setDraftError] = useState("");

  const choose = (next: RangeKind) => {
    setDraftError("");
    if (next === "custom") {
      // Start the custom editor from the dates currently shown, so switching changes nothing yet.
      const start = { from: window?.from || range.from, to: window?.to || range.to };
      setDraft(start);
      select("custom", start);
      return;
    }
    select(next);
  };
  const apply = () => {
    const message = rangeProblem(draft.from, draft.to);
    setDraftError(message);
    if (!message) select("custom", draft);
  };

  return (
    <section className="card" aria-labelledby={`${id}-heading`}>
      <h2 id={`${id}-heading`} className="an-sr">Date range</h2>
      <div className="an-filters">
        <fieldset>
          <legend>Period</legend>
          <div className="an-segments">
            {kinds.map((kind) => (
              <label key={kind.value}>
                <input type="radio" name={`${id}-range`} value={kind.value} checked={range.kind === kind.value} onChange={() => choose(kind.value)} />
                {kind.label}
              </label>
            ))}
          </div>
        </fieldset>
        {range.kind === "custom" && (
          <form className="an-custom" onSubmit={(event) => { event.preventDefault(); apply(); }}>
            <div className="field">
              <label htmlFor={`${id}-from`}>From</label>
              <input id={`${id}-from`} type="date" value={draft.from} onChange={(event) => setDraft({ ...draft, from: event.target.value })} aria-invalid={!!draftError} aria-describedby={`${id}-custom-help`} />
            </div>
            <div className="field">
              <label htmlFor={`${id}-to`}>To</label>
              <input id={`${id}-to`} type="date" value={draft.to} onChange={(event) => setDraft({ ...draft, to: event.target.value })} aria-invalid={!!draftError} aria-describedby={`${id}-custom-help`} />
            </div>
            <button className="button secondary" type="submit">Apply dates</button>
          </form>
        )}
      </div>
      <div id={`${id}-custom-help`} role="status" aria-live="polite" style={{ marginTop: 10 }}>
        {draftError ? <p className="field-error">{draftError}</p>
          : problem ? <p className="field-error">{problem}</p>
            : (
              <p className="muted small">
                {window
                  ? <>Showing {formatDay(window.from)} to {formatDay(window.to)} ({window.days} days, dates in {window.timezone}){pending ? ", updating…" : "."}</>
                  : <>Showing {formatDay(range.from)} to {formatDay(range.to)} ({daysInclusive(range.from, range.to)} days){pending ? ", loading…" : "."}</>}
                {range.note && <> {range.note}</>}
              </p>
            )}
      </div>
    </section>
  );
}
