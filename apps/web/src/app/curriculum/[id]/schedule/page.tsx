"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { useId, useMemo, useState, type FormEvent } from "react";
import { useMutation } from "@tanstack/react-query";
import { api, orgPath, queryString, useAction, useResource } from "../../../../lib/api";
import type { CalendarEvent, Facility, Items } from "../../../../lib/types";
import {
  addDays, clockIn, formatDay, formatInstant, formatRange, hasStatus, instantRFC3339, isDate, permissionsFor, todayIn,
  type CurriculumDetail, type SchedulePreview, type ScheduleResult,
} from "../../../../lib/curriculum";
import { resolveZone, startOfWeek, zonedInstant } from "../../../../components/calendar/dates";
import { useWorkspace } from "../../../../components/session";
import { Loading, PageHeading } from "../../../../components/ui";
import { ActionError, Progress, StatusBadge, Warnings } from "../../../../components/curriculum/common";
import { PlannerBoard } from "../../../../components/curriculum/planner-board";
import { initialChoices, planItems, planned, rowProblems, type RowChoice } from "../../../../components/curriculum/schedule-preview";
import "../../curriculum.css";

type PreviewForm = { start_time: string; facility_id: string; location: string; skip_dates: string[]; include_unapproved: boolean };

const unplacedLabels: Record<string, string> = {
  NOT_APPROVED: "Not approved", NO_TRAINING_DAY: "No free training day", UNAVAILABLE: "Unavailable", COMPLETED: "Already delivered",
};

export default function ScheduleCurriculumPage() {
  const params = useParams<{ id: string }>();
  const id = useId();
  const { organizationId, organization, teams } = useWorkspace();
  const can = permissionsFor(organization?.role);
  const path = organizationId ? orgPath(organizationId, `/curricula/${encodeURIComponent(params.id)}`) : null;
  const detail = useResource<CurriculumDetail>(path);
  const facilities = useResource<Items<Facility>>(organizationId && can.schedule ? orgPath(organizationId, "/facilities") : null);

  const [form, setForm] = useState<PreviewForm>({ start_time: "", facility_id: "", location: "", skip_dates: [], include_unapproved: false });
  const [skipInput, setSkipInput] = useState("");
  const [formError, setFormError] = useState("");
  const [preview, setPreview] = useState<SchedulePreview | null>(null);
  const [choices, setChoices] = useState<Record<string, RowChoice>>({});
  const [checkedAt, setCheckedAt] = useState(0);
  const [result, setResult] = useState<ScheduleResult | null>(null);

  const blocks = useMemo(() => detail.data?.blocks ?? [], [detail.data]);
  const previewing = useMutation<SchedulePreview, Error, PreviewForm>({
    mutationFn: (body) => api<SchedulePreview>(`${path}/schedule/preview`, { method: "POST", body }),
    onSuccess: (data) => { setPreview(data); setChoices(initialChoices(data, planItems(data, blocks))); setCheckedAt(Date.now()); },
  });
  const confirm = useAction(async (body: { version: number; slots: unknown[] }) =>
    api<ScheduleResult>(`${path}/schedule`, { method: "POST", body }));

  // The team's calendar over the curriculum's weeks, for the board: what is already booked, and
  // the match days it must avoid.
  const timezone = resolveZone(organization?.timezone);
  const span = detail.data;
  const eventsPath = organizationId && span && can.schedule
    ? orgPath(organizationId, `/calendar/events${queryString({
      team_id: span.team_id,
      from: new Date(zonedInstant(startOfWeek(span.start_date), 0, timezone)).toISOString(),
      to: new Date(zonedInstant(addDays(startOfWeek(span.end_date), 7), 0, timezone)).toISOString(),
    })}`)
    : null;
  const teamEvents = useResource<Items<CalendarEvent>>(eventsPath);
  const events = useMemo(() => teamEvents.data?.items ?? [], [teamEvents.data]);
  const [openedAt] = useState(() => Date.now());
  const today = todayIn(timezone, checkedAt || openedAt);

  const items = useMemo(() => preview ? planItems(preview, blocks) : [], [preview, blocks]);
  const problems = useMemo(() => preview ? rowProblems(items, choices, preview, events, today, checkedAt) : {},
    [items, choices, preview, events, today, checkedAt]);
  const rows = useMemo(() => preview ? planned(items, choices, preview.timezone) : [], [items, choices, preview]);

  function runPreview(event?: FormEvent) {
    event?.preventDefault();
    if (!/^\d{2}:\d{2}$/.test(form.start_time)) { setFormError("Choose the usual start time, for example 17:30."); return; }
    setFormError("");
    confirm.reset();
    previewing.mutate(form);
  }
  function addSkipDate() {
    if (!isDate(skipInput)) { setFormError("Choose a date to skip first."); return; }
    setFormError("");
    setForm((current) => ({ ...current, skip_dates: [...new Set([...current.skip_dates, skipInput])].sort() }));
    setSkipInput("");
  }
  function submitConfirm() {
    if (!preview || !rows.length || Object.keys(problems).length) return;
    confirm.mutate({
      version: preview.version,
      slots: rows.map((row) => ({
        training_id: row.item.trainingId, starts_at: row.starts, ends_at: instantRFC3339(row.endMs, preview.timezone),
        facility_id: row.item.slot?.facility_id ?? preview.facility_id ?? "", location: row.item.slot?.location ?? preview.location,
      })),
    }, { onSuccess: (data) => { setResult(data); setPreview(null); } });
  }

  if (detail.isPending) return <Loading label="Loading curriculum…" />;
  if (detail.error || !detail.data) return (
    <>
      <PageHeading title="Schedule curriculum" />
      <ActionError error={detail.error ?? new Error("This curriculum could not be loaded.")} />
      <p><Link className="button secondary" href="/curriculum">Back to curricula</Link></p>
    </>
  );
  const curriculum = detail.data;
  const back = <Link className="small" href={`/curriculum/${curriculum.id}`}>← Back to {curriculum.title}</Link>;
  const heading = (
    <PageHeading
      title="Schedule curriculum"
      description={`${curriculum.title} · ${formatRange(curriculum.start_date, curriculum.end_date)}. The preview suggests a training day for each approved session inside its block; drag sessions onto other days to change it. Nothing is added until you confirm.`}
      actions={<StatusBadge status={curriculum.status} />}
    />
  );

  if (!can.schedule) return (
    <>{heading}<p>{back}</p><p className="notice error" role="alert">Your role cannot add events to the calendar. A head coach, director or team manager can schedule this curriculum.</p></>
  );
  if (curriculum.status === "COMPLETED" || curriculum.status === "ARCHIVED") return (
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
          <Link className="button secondary" href={`/curriculum/${curriculum.id}`}>Back to the curriculum</Link>
          {result.items.some((event) => event.warnings?.length) && <Link className="button secondary" href="/settings">Update inventory</Link>}
        </div>
      </section>
    </>
  );

  const issues = Object.keys(problems).length;
  const onBoard = new Set(items.map((item) => item.trainingId));
  const unplaced = preview?.unplaced.filter((item) => !onBoard.has(item.training_id)) ?? [];
  const team = teams.find((item) => item.id === curriculum.team_id);
  const confirmable = !!preview && preview.can_confirm && rows.length > 0 && issues === 0;

  return (
    <>
      {heading}
      <p>{back}</p>
      {curriculum.status === "DRAFT" && (
        <p className="notice warning">This curriculum is still a draft. You can preview how its sessions would fall, but it must be approved before anything is scheduled.</p>
      )}

      <section className="card">
        <form className="form-stack" onSubmit={runPreview} noValidate>
          <h2>When and where</h2>
          <div className="form-grid">
            <div className="field">
              <label htmlFor={`${id}-time`}>Start time<span aria-hidden="true"> *</span></label>
              <input id={`${id}-time`} type="time" value={form.start_time} required aria-describedby={`${id}-time-hint`}
                onChange={(event) => setForm({ ...form, start_time: event.target.value })} />
              <p className="field-hint" id={`${id}-time-hint`}>On the academy&apos;s clock ({organization?.timezone}). You can change single days in the preview.</p>
            </div>
            <div className="field">
              <label htmlFor={`${id}-facility`}>Facility</label>
              <select id={`${id}-facility`} value={form.facility_id} aria-describedby={`${id}-facility-hint`}
                onChange={(event) => setForm({ ...form, facility_id: event.target.value })}>
                <option value="">No facility</option>
                {(facilities.data?.items ?? []).map((facility) => <option key={facility.id} value={facility.id}>{facility.name}</option>)}
              </select>
              <p className="field-hint" id={`${id}-facility-hint`}>
                {facilities.isLoading ? "Loading facilities…" : facilities.error ? "Facilities could not be loaded." : facilities.data?.items.length ? "Optional. Other teams' bookings show as conflicts." : "No facilities recorded yet. Add them in Settings."}
              </p>
            </div>
            <div className="field">
              <label htmlFor={`${id}-location`}>Location</label>
              <input id={`${id}-location`} value={form.location} onChange={(event) => setForm({ ...form, location: event.target.value })} placeholder="For example: Pitch 1" />
            </div>
            <div className="field">
              <label htmlFor={`${id}-skip`}>Skip a date</label>
              <div className="row nowrap">
                <input id={`${id}-skip`} type="date" value={skipInput} min={curriculum.start_date} max={curriculum.end_date} aria-describedby={`${id}-skip-hint`}
                  onChange={(event) => setSkipInput(event.target.value)} />
                <button className="button secondary small" type="button" onClick={addSkipDate}>Add</button>
              </div>
              <p className="field-hint" id={`${id}-skip-hint`}>Holidays or pitch closures. Match days are skipped automatically.</p>
            </div>
          </div>
          {form.skip_dates.length > 0 && (
            <ul className="chip-list" aria-label="Dates to skip">
              {form.skip_dates.map((date) => (
                <li key={date}>
                  <span>{formatDay(date)}</span>
                  <button type="button" className="chip" onClick={() => setForm({ ...form, skip_dates: form.skip_dates.filter((item) => item !== date) })}
                    aria-label={`Stop skipping ${formatDay(date)}`}>Remove</button>
                </li>
              ))}
            </ul>
          )}
          <label className="check" htmlFor={`${id}-drafts`}>
            <input id={`${id}-drafts`} type="checkbox" checked={form.include_unapproved} onChange={(event) => setForm({ ...form, include_unapproved: event.target.checked })} />
            <span>Also show draft sessions on the days they would take. They still need approval before they can be scheduled.</span>
          </label>
          {formError && <p className="field-error" role="alert">{formError}</p>}
          <ActionError error={previewing.error} />
          {previewing.error && hasStatus(previewing.error, 409) && /training days/i.test(previewing.error.message) && (
            <p><Link className="button secondary small" href="/teams">Set training days on the Teams page</Link></p>
          )}
          <div className="actions">
            <button className="button" type="submit" disabled={previewing.isPending}>{previewing.isPending ? "Building preview…" : preview ? "Refresh preview" : "Preview schedule"}</button>
          </div>
          {previewing.isPending && <Progress>Placing sessions on training days and checking the calendar…</Progress>}
        </form>
      </section>

      {preview && (
        <section className="stack" aria-labelledby={`${id}-preview`}>
          <div className="between">
            <h2 id={`${id}-preview`}>Plan the sessions</h2>
            <span className="muted small">Times in {preview.timezone}</span>
          </div>
          {preview.notice && <p className="notice warning">{preview.notice}</p>}
          <ActionError error={teamEvents.error} />
          <PlannerBoard
            items={items}
            choices={choices}
            problems={problems}
            preview={preview}
            start={curriculum.start_date}
            end={curriculum.end_date}
            blocks={blocks}
            events={events}
            trainingDays={team?.training_days ?? []}
            today={today}
            disabled={confirm.isPending}
            onChange={(trainingId, choice) => setChoices((current) => ({ ...current, [trainingId]: choice }))}
            onReset={() => setChoices(initialChoices(preview, items))}
          />

          {unplaced.length > 0 && (
            <div className="card">
              <h3>Not ready to schedule</h3>
              <ul className="plain-list">
                {unplaced.map((item) => (
                  <li key={item.training_id}>
                    <Link href={`/training/${item.training_id}`}>{item.title}</Link>{" "}
                    <span className="badge amber">{unplacedLabels[item.reason] ?? item.reason}</span>
                    <div className="muted small">Block {item.block_sequence}: {item.block_title}. {item.message}</div>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {preview.slots.length === 0 && preview.unplaced.length === 0 && (
            <div className="empty">
              <h3>No sessions linked yet</h3>
              <p>Link training sessions to the blocks, or draft them from the outlines, then preview again.</p>
            </div>
          )}

          <div className="card stack">
            <p className="small" aria-live="polite">
              {rows.length === 1 ? "1 session on the board" : `${rows.length} sessions on the board`}
              {issues > 0 && ` · ${issues === 1 ? "1 row needs" : `${issues} rows need`} attention`}
              . Every slot is checked again when you confirm; if one fails, nothing is added.
            </p>
            <ActionError error={confirm.error} onReload={() => runPreview()} reloadLabel="Refresh the preview" />
            {confirm.isPending && <Progress>Adding the sessions to the calendar…</Progress>}
            <div className="actions">
              <button className="button" type="button" disabled={!confirmable || confirm.isPending} onClick={submitConfirm}>
                {confirm.isPending ? "Scheduling…" : `Confirm ${rows.length === 1 ? "1 session" : `${rows.length} sessions`}`}
              </button>
              {!preview.can_confirm && <span className="muted small">Confirming is available once the curriculum is active and a session is ready.</span>}
            </div>
          </div>
        </section>
      )}
    </>
  );
}
