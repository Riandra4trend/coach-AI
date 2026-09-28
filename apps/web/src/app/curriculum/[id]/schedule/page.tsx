"use client";

import Link from "next/link";
import { useParams, useSearchParams } from "next/navigation";
import { useEffect, useId, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CheckCheck, Eraser, WandSparkles } from "lucide-react";
import { api, orgPath, queryString, useAction, useResource } from "../../../../lib/api";
import type { CalendarEvent, Facility, Items } from "../../../../lib/types";
import {
  clockIn, formatDay, formatInstant, formatRange, instantRFC3339, isDate, liveSession, permissionsFor, sessionCount, zonedRFC3339,
  type CurriculumDetail, type SchedulePreview, type ScheduleResult,
} from "../../../../lib/curriculum";
import { addDays, daysBetween, resolveZone, wallClock, zonedInstant } from "../../../../components/calendar/dates";
import { useNow } from "../../../../components/calendar/hooks";
import { segmentsByDay, typeLabel, type Segment } from "../../../../components/calendar/model";
import { useWorkspace } from "../../../../components/session";
import { Loading, PageHeading } from "../../../../components/ui";
import { ActionError, Progress, StatusBadge, Warnings } from "../../../../components/curriculum/common";
import { ApproveAllDialog } from "../../../../components/curriculum/bulk-actions";
import {
  PlanCalendar, PlanLegend, SessionCard, TrayDropZone, clockLabel, dayRefusal, isClock, placementProblems, planWeeks, plannedRows,
  trainingWeekdays, usualStartTime, type PlanItem, type Placement, type PlannedRow,
} from "../../../../components/curriculum/planner";
import "../../curriculum.css";

/** The calendar API answers at most 366 days per request; a season-long plan takes two. */
function spans(from: string, to: string): [string, string][] {
  const parts: [string, string][] = [];
  for (let start = from; start < to; start = addDays(start, 366)) {
    const end = addDays(start, 366);
    parts.push([start, end < to ? end : to]);
  }
  return parts;
}

export default function ScheduleCurriculumPage() {
  const params = useParams<{ id: string }>();
  const justApproved = Number(useSearchParams().get("approved")) || 0;
  const id = useId();
  const cache = useQueryClient();
  const { organizationId, organization, teams } = useWorkspace();
  const can = permissionsFor(organization?.role);
  const timezone = resolveZone(organization?.timezone);
  const now = useNow();
  const today = wallClock(now, timezone).date;
  const path = organizationId ? orgPath(organizationId, `/curricula/${encodeURIComponent(params.id)}`) : null;
  const detail = useResource<CurriculumDetail>(path);
  const curriculum = detail.data;
  const open = curriculum?.status === "DRAFT" || curriculum?.status === "ACTIVE";
  const team = teams.find((item) => item.id === curriculum?.team_id);
  const facilities = useResource<Items<Facility>>(organizationId && can.schedule ? orgPath(organizationId, "/facilities") : null);

  const weeks = useMemo(() => (curriculum ? planWeeks(curriculum.start_date, curriculum.end_date) : []), [curriculum]);
  const first = weeks[0]?.[0] ?? "";
  const after = weeks.length ? addDays(weeks[weeks.length - 1][6], 1) : "";
  const ready = !!organizationId && !!curriculum && open && can.schedule;
  // The team's own calendar over the weeks on screen: what a session must not overlap.
  const events = useQuery<CalendarEvent[], Error>({
    queryKey: [orgPath(organizationId, "/calendar/events"), curriculum?.team_id, first, after, timezone],
    queryFn: async ({ signal }) => {
      const lists = await Promise.all(spans(first, after).map(([from, to]) => api<Items<CalendarEvent>>(orgPath(organizationId, `/calendar/events${queryString({
        team_id: curriculum!.team_id, from: new Date(zonedInstant(from, 0, timezone)).toISOString(), to: new Date(zonedInstant(to, 0, timezone)).toISOString(),
      })}`), { signal })));
      return [...new Map(lists.flatMap((list) => list.items).map((event) => [event.id, event])).values()];
    },
    enabled: ready && !!first,
    retry: false,
  });
  // Match days come from the schedule preview, which also counts recorded matches that have no
  // calendar event. It is read-only; the start time only affects its slots, which are unused here.
  const context = useQuery<SchedulePreview, Error>({
    queryKey: [`${path}/schedule/preview`, "match-days"],
    queryFn: ({ signal }) => api<SchedulePreview>(`${path}/schedule/preview`, { method: "POST", body: { start_time: "12:00" }, signal }),
    enabled: ready,
    retry: false,
  });

  const [placements, setPlacements] = useState<Record<string, Placement>>({});
  const [selected, setSelected] = useState<string | null>(null);
  const [dragging, setDragging] = useState<string | null>(null);
  // Null until the coach sets it: until then new sessions start when the team usually trains.
  const [startTime, setStartTime] = useState<string | null>(null);
  const [facilityId, setFacilityId] = useState("");
  const [location, setLocation] = useState("");
  const [skipDates, setSkipDates] = useState<string[]>([]);
  const [skipInput, setSkipInput] = useState("");
  const [message, setMessage] = useState("");
  const [autoSummary, setAutoSummary] = useState<{ placed: number; taken: string[]; noDay: string[] } | null>(null);
  const [approving, setApproving] = useState(false);
  const [approvedHere, setApprovedHere] = useState(0);
  const [result, setResult] = useState<ScheduleResult | null>(null);

  const items = useMemo<PlanItem[]>(() => (curriculum?.blocks ?? []).flatMap((block) => block.sessions.filter(liveSession).map((session) => ({ block, session }))), [curriculum]);
  const approved = useMemo(() => items.filter(({ session }) => session.status === "APPROVED" && !session.event_id), [items]);
  const waiting = useMemo(() => items.filter(({ session }) => session.status === "DRAFT"), [items]);
  const scheduled = useMemo(() => items.filter(({ session }) => !!session.event_id), [items]);
  const teamEvents = useMemo(() => events.data ?? [], [events.data]);
  const time = startTime ?? usualStartTime(teamEvents, timezone) ?? "17:00";
  // Recomputed on every render: a season holds at most a few hundred sessions and events.
  const matchDays = new Map<string, string>(context.data?.match_days.map((day) => [day.date, day.detail]) ?? []);
  if (!context.data) {
    // Without the preview, fall back to the fixtures that are on the calendar.
    for (const event of teamEvents) {
      if (event.status === "CANCELLED" || !["MATCH", "FRIENDLY", "TOURNAMENT"].includes(event.event_type)) continue;
      const date = wallClock(Date.parse(event.starts_at), timezone).date;
      matchDays.set(date, [matchDays.get(date), `${typeLabel(event.event_type)}: ${event.title}`].filter(Boolean).join("; "));
    }
  }
  const rows = plannedRows(approved, placements, timezone);
  const problems = placementProblems(rows, teamEvents, today, matchDays, now, timezone);
  for (const { session } of approved) {
    const placement = placements[session.id];
    if (placement && !isClock(placement.time)) problems[session.id] = "Choose a start time.";
  }
  const plannedByDay = new Map<string, PlannedRow[]>();
  for (const row of rows) plannedByDay.set(row.date, [...(plannedByDay.get(row.date) ?? []), row]);
  const eventsByDay = first
    ? segmentsByDay(teamEvents.filter((event) => event.status !== "CANCELLED"), timezone, first, after)
    : new Map<string, Segment[]>();
  const byId = new Map(approved.map((item) => [item.session.id, item]));
  const active = byId.get(dragging ?? selected ?? "") ?? null;

  useEffect(() => {
    if (!selected) return;
    const cancel = (event: KeyboardEvent) => { if (event.key === "Escape") { setSelected(null); setMessage(""); } };
    window.addEventListener("keydown", cancel);
    return () => window.removeEventListener("keydown", cancel);
  }, [selected]);

  const autoPlace = useMutation<SchedulePreview, Error, void>({
    mutationFn: () => api<SchedulePreview>(`${path}/schedule/preview`, {
      method: "POST", body: { start_time: time, facility_id: facilityId, location, skip_dates: skipDates },
    }),
    onSuccess: (preview) => {
      const next = { ...placements };
      // One session a day, as the server's planner does; days the coach already used stay theirs.
      const used = new Set(Object.values(next).map((placement) => placement.date));
      let placed = 0;
      const taken: string[] = [];
      for (const slot of preview.slots) {
        if (!byId.has(slot.training_id) || next[slot.training_id]) continue;
        if (slot.status === "READY" && !used.has(slot.date)) {
          next[slot.training_id] = { date: slot.date, time: clockIn(slot.starts_at, preview.timezone) };
          used.add(slot.date);
          placed++;
        } else {
          taken.push(slot.title);
        }
      }
      const noDay = preview.unplaced.filter((item) => item.reason === "NO_TRAINING_DAY" && byId.has(item.training_id) && !next[item.training_id]).map((item) => item.title);
      setPlacements(next);
      setAutoSummary({ placed, taken, noDay });
      setMessage("");
    },
  });
  const confirm = useAction(async (body: { version: number; slots: unknown[] }) => api<ScheduleResult>(`${path}/schedule`, { method: "POST", body }));

  if (detail.isPending) return <Loading label="Loading curriculum…" />;
  if (detail.error || !curriculum) return (
    <>
      <PageHeading title="Schedule curriculum" />
      <ActionError error={detail.error ?? new Error("This curriculum could not be loaded.")} />
      <p><Link className="button secondary" href="/curriculum">Back to curricula</Link></p>
    </>
  );

  const back = <Link className="small" href={`/curriculum/${curriculum.id}`}>← Back to {curriculum.title}</Link>;
  const heading = (
    <PageHeading
      title="Schedule curriculum"
      description={`${curriculum.title} · ${formatRange(curriculum.start_date, curriculum.end_date)}. Put each approved session on a day inside its block. Nothing is added to the calendar until you confirm.`}
      actions={<StatusBadge status={curriculum.status} />}
    />
  );
  if (!can.schedule) return (
    <>{heading}<p>{back}</p><p className="notice error" role="alert">Your role cannot add events to the calendar. A head coach, director or team manager can schedule this curriculum.</p></>
  );
  if (!open) return (
    <>{heading}<p>{back}</p><p className="notice">Completed and archived curricula are kept as history and cannot be scheduled.</p></>
  );

  if (result) return (
    <>
      {heading}
      <p>{back}</p>
      <section className="card stack" aria-live="polite">
        <h2>{result.items.length === 1 ? "1 session added to the calendar" : `${result.items.length} sessions added to the calendar`}</h2>
        <Warnings title="Load the day before a match" items={result.warnings} />
        <div className="table-wrap">
          <table>
            <thead><tr><th scope="col">Session</th><th scope="col">When</th><th scope="col">Location</th><th scope="col">Equipment</th></tr></thead>
            <tbody>
              {result.items.map((event) => (
                <tr key={event.id}>
                  <td>{event.training_id ? <Link href={`/training/${event.training_id}`}>{event.title}</Link> : event.title}</td>
                  <td className="small">{formatInstant(event.starts_at, event.timezone)}–{clockIn(event.ends_at, event.timezone)}</td>
                  <td className="small">{event.location || <span className="muted">Not set</span>}</td>
                  <td className="small">
                    {event.warnings?.length
                      ? <span className="warning-text">{event.warnings.map((item) => `${item.name}: needs ${item.required}, inventory has ${item.available}`).join("; ")}</span>
                      : <span className="muted">No shortfall</span>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <div className="actions">
          <Link className="button" href="/calendar">Open calendar</Link>
          {approved.length > 0 && <button className="button secondary" type="button" onClick={() => { confirm.reset(); setResult(null); }}>Plan the remaining {sessionCount(approved.length)}</button>}
          <Link className="button secondary" href={`/curriculum/${curriculum.id}`}>Back to the curriculum</Link>
          {result.items.some((event) => event.warnings?.length) && <Link className="button secondary" href="/settings">Update inventory</Link>}
        </div>
      </section>
    </>
  );

  // The plan stays still while auto-place or confirmation works on it.
  const busy = confirm.isPending || autoPlace.isPending;
  const issues = Object.keys(problems).length;
  const confirmable = curriculum.status === "ACTIVE" && rows.length > 0 && issues === 0 && !busy;
  const trainingDays = trainingWeekdays(team?.training_days ?? []);

  function place(trainingId: string, date: string) {
    const item = byId.get(trainingId);
    setDragging(null);
    if (!item) return;
    const refusal = dayRefusal(item.block, date, today, matchDays);
    if (refusal) {
      setMessage(`“${item.session.title}” cannot go on ${formatDay(date, false)}. ${refusal}`);
      return;
    }
    const kept = placements[trainingId]?.time ?? "";
    const at = isClock(kept) ? kept : time;
    setPlacements((current) => ({ ...current, [trainingId]: { date, time: at } }));
    setSelected(null);
    setMessage(`“${item.session.title}” planned for ${formatDay(date, false)} at ${clockLabel(at)}.`);
  }
  function unplace(trainingId: string) {
    setDragging(null);
    setPlacements((current) => {
      const next = { ...current };
      delete next[trainingId];
      return next;
    });
    const item = byId.get(trainingId);
    if (item) setMessage(`“${item.session.title}” taken off the plan.`);
  }
  function submit() {
    if (!confirmable) return;
    confirm.mutate({
      version: curriculum!.version,
      slots: rows.map((row) => ({
        training_id: row.session.id, starts_at: zonedRFC3339(row.date, row.time, timezone), ends_at: instantRFC3339(row.endMs, timezone),
        facility_id: facilityId, location,
      })),
    }, { onSuccess: (data) => { setResult(data); setPlacements({}); setAutoSummary(null); setMessage(""); } });
  }
  function addSkipDate() {
    if (!isDate(skipInput)) return;
    setSkipDates((current) => [...new Set([...current, skipInput])].sort());
    setSkipInput("");
  }

  const groups = curriculum.blocks
    .map((block) => ({ block, items: approved.filter((item) => item.block.id === block.id) }))
    .filter((group) => group.items.length > 0);
  const approvedNotice = approvedHere || justApproved;

  return (
    <>
      {heading}
      <p>{back}</p>
      {approvedNotice > 0 && (
        <p className="notice info" role="status">
          {sessionCount(approvedNotice)} approved. Drag each one onto a day, or select it and then choose a day. Auto-place puts them on the
          team&apos;s training days for you.
        </p>
      )}
      {curriculum.status === "DRAFT" && (
        <p className="notice warning">This curriculum is still a draft. You can plan where its sessions go, but it must be approved before anything is added to the calendar.</p>
      )}

      <section className="card plan-toolbar">
        <div className="form-grid">
          <div className="field">
            <label htmlFor={`${id}-time`}>Start time</label>
            <input id={`${id}-time`} type="time" value={time} aria-describedby={`${id}-time-hint`} onChange={(event) => setStartTime(event.target.value)} />
            <p className="field-hint" id={`${id}-time-hint`}>
              For the sessions you place next, on the academy&apos;s clock ({timezone}).{" "}
              {rows.length > 0 && isClock(time) && (
                <button type="button" className="link-button" onClick={() => setPlacements((current) => Object.fromEntries(Object.entries(current).map(([key, value]) => [key, { ...value, time }])))}>
                  Use it for all {sessionCount(rows.length)} placed
                </button>
              )}
            </p>
          </div>
          <div className="field">
            <label htmlFor={`${id}-facility`}>Facility</label>
            <select id={`${id}-facility`} value={facilityId} aria-describedby={`${id}-facility-hint`} onChange={(event) => setFacilityId(event.target.value)}>
              <option value="">No facility</option>
              {(facilities.data?.items ?? []).map((facility) => <option key={facility.id} value={facility.id}>{facility.name}</option>)}
            </select>
            <p className="field-hint" id={`${id}-facility-hint`}>Optional. Other teams&apos; bookings are checked when you confirm.</p>
          </div>
          <div className="field">
            <label htmlFor={`${id}-location`}>Location</label>
            <input id={`${id}-location`} value={location} onChange={(event) => setLocation(event.target.value)} placeholder="For example: Pitch 1" />
          </div>
        </div>
        <div className="actions">
          <button className="button secondary" type="button" disabled={!approved.length || autoPlace.isPending || !isClock(time) || busy} onClick={() => autoPlace.mutate()}>
            <WandSparkles size={16} aria-hidden="true" />{autoPlace.isPending ? "Placing…" : "Auto-place on training days"}
          </button>
          <button className="button secondary" type="button" disabled={!rows.length || busy} onClick={() => { setPlacements({}); setAutoSummary(null); setMessage("All sessions taken off the plan."); }}>
            <Eraser size={16} aria-hidden="true" />Clear the plan
          </button>
          <details className="plan-skip">
            <summary>Days auto-place skips{skipDates.length ? ` (${skipDates.length})` : ""}</summary>
            <div className="row nowrap">
              <input type="date" value={skipInput} min={curriculum.start_date} max={curriculum.end_date} aria-label="A date auto-place should skip"
                onChange={(event) => setSkipInput(event.target.value)} />
              <button className="button secondary small" type="button" disabled={!isDate(skipInput)} onClick={addSkipDate}>Add</button>
            </div>
            {skipDates.length > 0 && (
              <ul className="chip-list" aria-label="Dates to skip">
                {skipDates.map((date) => (
                  <li key={date}>
                    <span>{formatDay(date)}</span>
                    <button type="button" className="chip" onClick={() => setSkipDates((current) => current.filter((item) => item !== date))} aria-label={`Stop skipping ${formatDay(date)}`}>Remove</button>
                  </li>
                ))}
              </ul>
            )}
            <p className="field-hint">Holidays or pitch closures. Match days are always skipped.</p>
          </details>
        </div>
        {autoPlace.isPending && <Progress>Finding free training days in each block…</Progress>}
        <ActionError error={autoPlace.error} />
        {autoPlace.error && /training days/i.test(autoPlace.error.message) && (
          <p><Link className="button secondary small" href="/teams">Set training days on the Teams page</Link></p>
        )}
        {autoSummary && (
          <div className={`notice ${autoSummary.taken.length || autoSummary.noDay.length ? "warning" : "info"}`} role="status">
            {autoSummary.placed ? `Placed ${sessionCount(autoSummary.placed)} on training days.` : "No session could be placed automatically."}
            {autoSummary.noDay.length > 0 && (
              <> {sessionCount(autoSummary.noDay.length)} did not fit: their block has more sessions than free training days. Place them on other days by hand, or add training days on the <Link href="/teams">Teams page</Link>.</>
            )}
            {autoSummary.taken.length > 0 && <> {sessionCount(autoSummary.taken.length)} overlapped a booking or a day you already used; place them by hand.</>}
          </div>
        )}
      </section>

      <div className="planner">
        <TrayDropZone className="planner-list" dragging={dragging} onUnplace={unplace}>
          <section className="card stack" aria-labelledby={`${id}-sessions`}>
            <div className="between">
              <h2 id={`${id}-sessions`}>Approved sessions</h2>
              <span className="muted small">{rows.length} of {approved.length} placed</span>
            </div>
            {approved.length === 0 ? (
              <p className="muted small">
                {waiting.length ? "Approve the sessions below first; only approved sessions can be scheduled." : scheduled.length ? "Every approved session is already on the calendar." : "No sessions are linked yet. Draft or link them on the curriculum page."}
              </p>
            ) : (
              groups.map(({ block, items: blockItems }) => (
                <div className="plan-group" key={block.id}>
                  <h3>Block {block.sequence}: {block.title}</h3>
                  <p className="muted small">{formatRange(block.start_date, block.end_date)}</p>
                  <ul className="plan-sessions">
                    {blockItems.map((item) => (
                      <SessionCard
                        key={item.session.id}
                        item={item}
                        placement={placements[item.session.id]}
                        problem={problems[item.session.id]}
                        selected={selected === item.session.id}
                        disabled={busy}
                        timezone={timezone}
                        onSelect={(next) => { setSelected(next); setMessage(""); }}
                        onTime={(trainingId, value) => setPlacements((current) => ({ ...current, [trainingId]: { ...current[trainingId], time: value } }))}
                        onUnplace={unplace}
                        onDragStart={setDragging}
                        onDragEnd={() => setDragging(null)}
                      />
                    ))}
                  </ul>
                </div>
              ))
            )}
          </section>

          {waiting.length > 0 && (
            <section className="card stack" aria-labelledby={`${id}-waiting`}>
              <div className="between">
                <h2 id={`${id}-waiting`}>Waiting for approval</h2>
                {can.approve && (
                  <button className="button small" type="button" onClick={() => setApproving(true)}>
                    <CheckCheck size={15} aria-hidden="true" />Approve all ({waiting.length})
                  </button>
                )}
              </div>
              <ul className="plain-list">
                {waiting.map(({ block, session }) => (
                  <li key={session.id} className="small">
                    <Link href={`/training/${session.id}`}>{session.title}</Link>
                    <div className="muted small">Block {block.sequence} · {session.duration_minutes} min</div>
                  </li>
                ))}
              </ul>
              {!can.approve && <p className="muted small">A head coach or director approves them before they can be scheduled.</p>}
            </section>
          )}

          {scheduled.length > 0 && (
            <details className="card plan-scheduled">
              <summary>Already on the calendar ({scheduled.length})</summary>
              <ul className="plain-list">
                {scheduled.map(({ session }) => (
                  <li key={session.id} className="small">
                    <Link href={`/training/${session.id}`}>{session.title}</Link>
                    {session.scheduled_at && <div className="muted small">{formatInstant(session.scheduled_at, timezone)}</div>}
                  </li>
                ))}
              </ul>
            </details>
          )}
        </TrayDropZone>

        <section className="card stack plan-board" aria-labelledby={`${id}-calendar`}>
          <div className="between">
            <h2 id={`${id}-calendar`}>Calendar</h2>
            <span className="muted small">{team?.name}{team?.training_days.length ? ` trains ${team.training_days.map((day) => day.charAt(0) + day.slice(1, 3).toLowerCase()).join(", ")}` : ""}</span>
          </div>
          <div className={`plan-instructions${active ? " placing" : ""}`} aria-live="polite">
            {active && !dragging ? (
              <>
                <span>
                  Placing “{active.session.title}”: choose a highlighted day in block {active.block.sequence} (
                  {formatRange(active.block.start_date, active.block.end_date)}). Esc cancels.
                </span>
                <button className="button secondary small" type="button" onClick={() => { setSelected(null); setMessage(""); }}>Cancel</button>
                {message && <span className="plan-refusal">{message}</span>}
              </>
            ) : (
              <span>{message || "Drag a session from the list onto a day, or select it and then choose a day. Drag it back to the list to take it off."}</span>
            )}
          </div>
          <ActionError error={events.error} />
          {context.error && !/training days/i.test(context.error.message) && <ActionError error={context.error} />}
          {events.isPending ? <Loading label="Loading the team's calendar…" /> : (
            <PlanCalendar
              weeks={weeks}
              start={curriculum.start_date}
              end={curriculum.end_date}
              blocks={curriculum.blocks}
              today={today}
              trainingDays={trainingDays}
              matchDays={matchDays}
              eventsByDay={eventsByDay}
              plannedByDay={plannedByDay}
              problems={problems}
              active={active}
              disabled={busy}
              onPlace={place}
              onSelect={(next) => { setSelected(next); setMessage(""); }}
              onUnplace={unplace}
              onDragStart={setDragging}
              onDragEnd={() => setDragging(null)}
            />
          )}
          <PlanLegend />
        </section>
      </div>

      <section className="card stack plan-footer" aria-live="polite">
        <ActionError error={confirm.error} onReload={() => { confirm.reset(); void cache.invalidateQueries(); }} reloadLabel="Reload the latest data" />
        <div className="between">
          <p className="small">
            <strong>{approved.length ? `${rows.length} of ${sessionCount(approved.length)} placed` : "No approved session is waiting to be placed"}</strong>
            {issues > 0 && <span className="warning-text"> · {issues === 1 ? "1 needs" : `${issues} need`} attention</span>}.
            {" "}Every slot is checked again when you confirm; if one fails, nothing is added.
            {daysBetween(today, curriculum.end_date) < 0 && " This curriculum has ended, so its days have passed."}
            {curriculum.status !== "ACTIVE" && " Available once the curriculum is approved."}
            {curriculum.status === "ACTIVE" && issues > 0 && " Fix the sessions marked in red first."}
          </p>
          <button className="button" type="button" disabled={!confirmable} onClick={submit}>
            {busy && confirm.isPending ? "Adding…" : rows.length ? `Add ${sessionCount(rows.length)} to the calendar` : "Add to the calendar"}
          </button>
        </div>
      </section>

      {can.approve && path && (
        <ApproveAllDialog
          open={approving}
          onOpenChange={setApproving}
          curriculumPath={path}
          items={waiting}
          onReload={() => { void cache.invalidateQueries(); }}
          onApproved={(sessions) => { void cache.invalidateQueries(); setApproving(false); setApprovedHere(sessions.length); }}
        />
      )}
    </>
  );
}
