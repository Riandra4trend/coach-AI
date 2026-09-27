"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useId, useMemo, useRef, useState } from "react";
import { api, localDateTime, orgPath, queryString, useAction, useResource } from "../../lib/api";
import type { CalendarEvent, Facility, Items } from "../../lib/types";
import { useWorkspace } from "../../components/session";
import { RequireTeam } from "../../components/shell";
import { DataForm, ErrorNotice, Modal, PageHeading, type Field, type FormValues } from "../../components/ui";
import {
  addDays, addMonths, formatMonth, formatWeekRange, monthKey, resolveZone, visibleRange, wallClock, zonedInstant, type CalendarView,
} from "../../components/calendar/dates";
import { DayPanel } from "../../components/calendar/day-panel";
import { EventDetails, eventWhen } from "../../components/calendar/event-details";
import { useCalendarEvents, useMediaQuery, useNow, usePreference } from "../../components/calendar/hooks";
import { eventTypes, isCancelled, segmentsByDay } from "../../components/calendar/model";
import { MonthGrid } from "../../components/calendar/month-grid";
import { CalendarToolbar, Legend } from "../../components/calendar/toolbar";
import { WeekGrid } from "../../components/calendar/week-grid";
import styles from "../../components/calendar/calendar.module.css";

const views: readonly CalendarView[] = ["month", "week"];
const cancelledChoices = ["hidden", "shown"] as const;

/**
 * Form values for a new event on a day. The add and edit forms work in device-local time (the save
 * sends `new Date(value)`), so the draft is built on the device clock; only the day was chosen on
 * the academy's calendar.
 */
function draftFor(date: string, minutes: number, duration: number): FormValues {
  const [year, month, day] = date.split("-").map(Number);
  const start = new Date(year, month - 1, day, 0, minutes);
  const end = new Date(start.getTime() + duration * 60000);
  return { event_type: "TEAM_MEETING", starts_at: localDateTime(start.toISOString()), ends_at: localDateTime(end.toISOString()) };
}

export default function CalendarPage() {
  const { organizationId, teamId, team, organization } = useWorkspace();
  const focus = useSearchParams().get("focus") || "";
  const titleId = useId();
  const panelHeading = useRef<HTMLHeadingElement>(null);
  const opener = useRef<HTMLElement | null>(null);
  const narrow = useMediaQuery("(max-width: 699.98px)");
  const timezone = resolveZone(organization?.timezone);
  const now = useNow();
  const clock = wallClock(now, timezone);
  const today = clock.date;

  const [view, setView] = usePreference("coach.calendar.view", views, "month");
  const [cancelledChoice, setCancelledChoice] = usePreference("coach.calendar.cancelled", cancelledChoices, "hidden");
  const showCancelled = cancelledChoice === "shown";
  // Null follows today until the coach picks a day or a ?focus= link places the calendar on its event.
  const [picked, setPicked] = useState<string | null>(null);
  const [focusPlaced, setFocusPlaced] = useState("");
  const [draft, setDraft] = useState<FormValues | null>(null);
  const [details, setDetails] = useState<CalendarEvent | null>(null);
  const [editing, setEditing] = useState<CalendarEvent | null>(null);
  const [actionError, setActionError] = useState<unknown>(null);

  const selected = picked ?? today;
  const range = useMemo(() => visibleRange(view, selected), [view, selected]);
  // Midnight at both ends of the visible days in the academy's zone. Memoised so the query key, and
  // with it the request, changes only when the visible range does (an inline new Date() would refetch
  // on every render).
  const span = useMemo(() => ({
    from: new Date(zonedInstant(range.start, 0, timezone)).toISOString(),
    to: new Date(zonedInstant(range.end, 0, timezone)).toISOString(),
  }), [range, timezone]);
  const scoped = !!organizationId && !!teamId;
  const events = useCalendarEvents(
    scoped ? orgPath(organizationId, `/calendar/events${queryString({ team_id: teamId, from: span.from, to: span.to })}`) : null,
    scoped ? `${orgPath(organizationId, "/calendar/events")}${queryString({ team_id: teamId })}&` : "");
  const facilities = useResource<Items<Facility>>(organizationId ? orgPath(organizationId, "/facilities") : null);

  // A link from a training plan (?focus=<event>) opens the calendar on that event's day, once. An
  // event outside the first range loaded, such as a session scheduled weeks ahead, is looked up
  // over the year around today, within the API's 366-day limit.
  const placingFocus = !!focus && focusPlaced !== focus && picked === null;
  const loadedFocus = events.data?.items.find((event) => event.id === focus);
  const focusSpan = useMemo(() => ({
    from: new Date(zonedInstant(addDays(today, -60), 0, timezone)).toISOString(),
    to: new Date(zonedInstant(addDays(today, 300), 0, timezone)).toISOString(),
  }), [today, timezone]);
  const focusSearch = useResource<Items<CalendarEvent>>(
    scoped && placingFocus && events.data && !loadedFocus
      ? orgPath(organizationId, `/calendar/events${queryString({ team_id: teamId, ...focusSpan })}`)
      : null);
  if (placingFocus) {
    const target = loadedFocus ?? focusSearch.data?.items.find((event) => event.id === focus);
    if (target) {
      setFocusPlaced(focus);
      setPicked(wallClock(Date.parse(target.starts_at), timezone).date);
    } else if (focusSearch.data || focusSearch.error) {
      // Not this team's event, or no longer scheduled: the calendar stays on today.
      setFocusPlaced(focus);
    }
  }

  const all = useMemo(() => events.data?.items ?? [], [events.data]);
  const shown = useMemo(() => (showCancelled ? all : all.filter((event) => !isCancelled(event))), [all, showCancelled]);
  const byDay = useMemo(() => segmentsByDay(shown, timezone, range.start, range.end), [shown, timezone, range]);
  const facilityNames = useMemo(() => new Map((facilities.data?.items ?? []).map((facility) => [facility.id, facility.name])), [facilities.data]);
  const periodDays = view === "month" ? range.days.filter((date) => monthKey(date) === monthKey(selected)) : range.days;
  const periodEmpty = !periodDays.some((date) => byDay.get(date)?.length);
  const title = view === "month" ? formatMonth(selected) : formatWeekRange(range.start);
  // The dialog reads the event from the latest data, so a cancellation shows in it at once.
  const current = details ? all.find((event) => event.id === details.id) ?? details : null;

  // The dialogs open from grid buttons rather than dialog triggers, so focus is handed back by hand
  // when one closes; otherwise a keyboard user would land at the top of the page.
  const rememberOpener = () => { opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null; };
  const returnFocus = () => requestAnimationFrame(() => { if (opener.current?.isConnected) opener.current.focus(); });

  const duration = team && team.duration_minutes > 0 ? Math.min(team.duration_minutes, 1440) : 90;
  const openDraft = (date: string, minutes?: number) => {
    rememberOpener();
    // Sessions usually run in the evening; later today, the next full hour instead.
    const start = minutes ?? (date === today && clock.minutes >= 17 * 60 ? Math.min(23 * 60, (Math.floor(clock.minutes / 60) + 1) * 60) : 18 * 60);
    setDraft(draftFor(date, start, duration));
  };
  const addOn = (date: string, minutes?: number) => {
    setPicked(date);
    openDraft(date, minutes);
  };
  const openDetails = (event: CalendarEvent) => {
    rememberOpener();
    setActionError(null);
    setDetails(event);
  };
  const showDay = (date: string) => {
    setPicked(date);
    // Focus moves to the panel once it shows the new day, so keyboard and screen reader users follow.
    requestAnimationFrame(() => panelHeading.current?.focus());
  };
  const step = (direction: number) => setPicked(view === "month" ? addMonths(selected, direction) : addDays(selected, direction * 7));

  const fields: Field[] = [
    { name: "title", label: "Title", required: true },
    { name: "event_type", label: "Event type", type: "select", required: true, options: eventTypes },
    { name: "starts_at", label: "Start", type: "datetime-local", required: true },
    { name: "ends_at", label: "End", type: "datetime-local", required: true },
    { name: "location", label: "Location" },
    {
      name: "facility_id", label: "Facility", type: "select",
      options: (facilities.data?.items ?? []).map((facility) => ({ value: facility.id, label: facility.name })),
      hint: "A facility cannot host two events at once.",
    },
    { name: "description", label: "Notes", type: "textarea" },
  ];

  const save = useAction(async (input: { event?: CalendarEvent; values: FormValues }) => {
    const body = {
      team_id: teamId,
      training_id: input.event?.training_id ?? "",
      facility_id: input.values.facility_id || "",
      title: input.values.title,
      event_type: input.values.event_type,
      starts_at: new Date(input.values.starts_at).toISOString(),
      ends_at: new Date(input.values.ends_at).toISOString(),
      timezone: organization?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone,
      location: input.values.location || "",
      description: input.values.description || "",
      ...(input.event ? { version: input.event.version } : {}),
    };
    return api<CalendarEvent>(
      input.event ? orgPath(organizationId, `/calendar/events/${input.event.id}`) : orgPath(organizationId, "/calendar/events"),
      { method: input.event ? "PATCH" : "POST", body });
  });
  const cancel = useAction(async (event: CalendarEvent) =>
    api(orgPath(organizationId, `/calendar/events/${event.id}`), {
      method: "DELETE", body: { version: event.version, confirmed: true },
    }));
  // After a save the calendar moves to the event's day, which may be in another month.
  const followEvent = (event: CalendarEvent) => setPicked(wallClock(Date.parse(event.starts_at), timezone).date);

  return (
    <>
      <PageHeading
        title="Calendar"
        description={team ? `Schedule for ${team.name}. Overlapping events for the same team or facility are rejected.` : "Team schedule."}
        actions={<button className="button" type="button" onClick={() => openDraft(selected < today ? today : selected)} disabled={!teamId}>Add event</button>}
      />
      <RequireTeam>
        <section className={`card ${styles.calendar}`} aria-labelledby={titleId}>
          <CalendarToolbar
            view={view}
            onView={setView}
            title={title}
            titleId={titleId}
            onPrevious={() => step(-1)}
            onToday={() => setPicked(today)}
            onNext={() => step(1)}
            loading={events.isFetching}
            showCancelled={showCancelled}
            onShowCancelled={(show) => setCancelledChoice(show ? "shown" : "hidden")}
            hiddenCancelled={all.length - shown.length}
          />
          <ErrorNotice error={actionError} />
          <ErrorNotice error={events.error} />
          {events.data && periodEmpty && (
            <p className={styles.hint}>
              Nothing scheduled for {title}. {narrow ? "Tap" : "Click"} a day to add a match or team meeting, or schedule an
              approved plan from the <Link href="/training">training library</Link>.
            </p>
          )}
          {view === "month" ? (
            <MonthGrid
              days={range.days}
              selected={selected}
              today={today}
              byDay={byDay}
              labelledBy={titleId}
              narrow={narrow}
              highlight={focus}
              onSelect={setPicked}
              onOpen={openDetails}
              onAdd={openDraft}
              onMore={showDay}
            />
          ) : (
            <WeekGrid
              days={range.days}
              selected={selected}
              today={today}
              now={now}
              timezone={timezone}
              byDay={byDay}
              labelledBy={titleId}
              highlight={focus}
              onOpen={openDetails}
              onAdd={addOn}
            />
          )}
          <Legend />
        </section>
        {view === "month" && (
          <DayPanel
            date={selected}
            today={today}
            segments={byDay.get(selected) ?? []}
            headingRef={panelHeading}
            facilityNames={facilityNames}
            onOpen={openDetails}
            onAdd={openDraft}
          />
        )}
      </RequireTeam>

      <Modal
        title={current?.title ?? "Event"}
        description={current ? eventWhen(current, timezone) : ""}
        open={!!current}
        onOpenChange={(open) => { if (!open) { setDetails(null); returnFocus(); } }}
      >
        {current && (
          <EventDetails
            event={current}
            timezone={timezone}
            facilityName={current.facility_id ? facilityNames.get(current.facility_id) ?? "" : ""}
            error={actionError}
            onEdit={() => { setDetails(null); setEditing(current); }}
            onCancel={async () => {
              setActionError(null);
              try { await cancel.mutateAsync(current); } catch (failure) { setActionError(failure); }
            }}
          />
        )}
      </Modal>

      <Modal title="Add event" description="Creates an event for the active team. Times use your device time zone." open={!!draft} onOpenChange={(open) => { if (!open) { setDraft(null); returnFocus(); } }}>
        {draft && (
          <DataForm
            fields={fields}
            submitLabel="Create event"
            pending={save.isPending}
            error={save.error}
            initial={draft}
            onSubmit={async (values) => { followEvent(await save.mutateAsync({ values })); setDraft(null); returnFocus(); }}
          />
        )}
      </Modal>

      <Modal
        title={`Edit ${editing?.title ?? "event"}`}
        description="Times use your device time zone. Conflicts with other events are rejected."
        open={!!editing}
        onOpenChange={(open) => { if (!open) { setEditing(null); returnFocus(); } }}
      >
        {editing && (
          <DataForm
            fields={fields}
            submitLabel="Save event"
            pending={save.isPending}
            error={save.error}
            initial={{
              title: editing.title, event_type: editing.event_type,
              starts_at: localDateTime(editing.starts_at), ends_at: localDateTime(editing.ends_at),
              location: editing.location, description: editing.description, facility_id: editing.facility_id ?? "",
            }}
            onSubmit={async (values) => { followEvent(await save.mutateAsync({ event: editing, values })); setEditing(null); returnFocus(); }}
          />
        )}
      </Modal>
    </>
  );
}
