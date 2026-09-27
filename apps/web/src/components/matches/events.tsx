"use client";

import { useId, useMemo, useState, type FormEvent } from "react";
import { api, orgPath, useAction, useResource } from "../../lib/api";
import type { Items, Player } from "../../lib/types";
import {
  eventLabel, eventTypes, periodLabel, periods, playerName, zoneColumns, zoneLabel, zoneRows,
  type EventSummary, type MatchDetail, type MatchEvent,
} from "../../lib/matches";
import { Confirm, Empty } from "../ui";
import { ActionError } from "./common";

/** A 3x3 pitch of toggle buttons, drawn with our team attacking upwards. */
export function ZonePicker({ value, onChange, disabled }: { value: string; onChange: (zone: string) => void; disabled?: boolean }) {
  const id = useId();
  return (
    <div className="zone-picker" role="group" aria-labelledby={`${id}-label`} aria-describedby={`${id}-help`}>
      <span id={`${id}-label`} style={{ fontSize: "0.8rem", fontWeight: 600, color: "var(--ink-700)" }}>Pitch zone</span>
      <span className="pitch-caption" id={`${id}-help`}>We attack upwards: the top row is the opponent&apos;s third, the bottom row is ours.</span>
      <span className="pitch-caption" aria-hidden="true">Opponent&apos;s goal</span>
      <div className="zone-grid">
        {zoneRows.flatMap((row) => zoneColumns.map((column) => {
          const zone = `${row.third}_${column.side}`;
          return (
            <button key={zone} type="button" aria-pressed={value === zone} disabled={disabled}
              onClick={() => onChange(value === zone ? "" : zone)}>
              {zoneLabel(zone)}
            </button>
          );
        }))}
      </div>
      <span className="pitch-caption" aria-hidden="true">Our goal</span>
      <div className="row">
        <button className="button secondary small" type="button" aria-pressed={value === ""} disabled={disabled} onClick={() => onChange("")}>
          No zone
        </button>
        <span className="muted small" aria-live="polite">{value ? `Selected: ${zoneLabel(value)}` : "No zone selected"}</span>
      </div>
    </div>
  );
}

export function EventLog({ match, path, organizationId, canWrite, kickedOff, onSaved }: {
  match: MatchDetail; path: string; organizationId: string; canWrite: boolean; kickedOff: boolean; onSaved: (message: string) => void;
}) {
  const id = useId();
  const squad = useResource<Items<Player>>(canWrite ? orgPath(organizationId, `/teams/${match.team_id}/players`) : null);
  const [form, setForm] = useState({ minute: "", period: "FIRST_HALF", event_type: "TURNOVER", zone: "", player_id: "", note: "" });
  const [problem, setProblem] = useState("");
  const add = useAction(async (body: unknown) => api<MatchEvent>(`${path}/events`, { method: "POST", body }));
  const remove = useAction(async (eventID: string) => api(`${path}/events/${eventID}`, { method: "DELETE" }));
  // The API accepts events once a scheduled match has kicked off, and for completed matches.
  const open = match.status === "COMPLETED" || (match.status === "SCHEDULED" && kickedOff);
  const set = (name: keyof typeof form) => (value: string) => setForm((current) => ({ ...current, [name]: value }));

  async function submit(event: FormEvent) {
    event.preventDefault();
    const minute = Number(form.minute);
    if (form.minute.trim() === "" || !Number.isInteger(minute) || minute < 0 || minute > 150) { setProblem("Enter the minute as a whole number from 0 to 150."); return; }
    if (form.note.length > 280) { setProblem("Keep the note to 280 characters."); return; }
    setProblem("");
    try {
      const created = await add.mutateAsync({ ...form, minute, note: form.note.trim() });
      // Keep minute, period and type: coaches often tag several moments of the same kind in a row.
      setForm((current) => ({ ...current, zone: "", player_id: "", note: "" }));
      onSaved(`${eventLabel(created.event_type)} at ${created.minute}' added.`);
    } catch { /* Shown below the form. */ }
  }

  return (
    <div className="stack">
      {canWrite && !open && (
        <p className="notice">
          {match.status === "SCHEDULED"
            ? "This match has not kicked off yet. Events can be tagged from kick-off onwards."
            : `This match is ${match.status.toLowerCase()}. Events are recorded for matches that have kicked off or are completed.`}
        </p>
      )}
      {canWrite && open && (
        <form className="form-stack card" onSubmit={submit} noValidate style={{ background: "var(--surface-2)" }}>
          <h3>Tag an event</h3>
          <div className="form-grid">
            <div className="field">
              <label htmlFor={`${id}-minute`}>Minute <span aria-hidden="true">*</span></label>
              <input id={`${id}-minute`} type="number" inputMode="numeric" min={0} max={150} value={form.minute} required
                onChange={(event) => set("minute")(event.target.value)} aria-invalid={!!problem && problem.includes("minute")} />
            </div>
            <div className="field">
              <label htmlFor={`${id}-period`}>Period</label>
              <select id={`${id}-period`} value={form.period} onChange={(event) => set("period")(event.target.value)}>
                <option value="">Not recorded</option>
                {periods.map((period) => <option key={period.value} value={period.value}>{period.label}</option>)}
              </select>
            </div>
            <div className="field">
              <label htmlFor={`${id}-type`}>Event <span aria-hidden="true">*</span></label>
              <select id={`${id}-type`} value={form.event_type} onChange={(event) => set("event_type")(event.target.value)}>
                {eventTypes.map((type) => <option key={type.value} value={type.value}>{type.label}</option>)}
              </select>
            </div>
            <div className="field">
              <label htmlFor={`${id}-player`}>Player</label>
              <select id={`${id}-player`} value={form.player_id} onChange={(event) => set("player_id")(event.target.value)} aria-describedby={`${id}-player-help`}>
                <option value="">No player / opponent action</option>
                {(squad.data?.items ?? []).map((player) => <option key={player.id} value={player.id}>{playerName(player)}</option>)}
              </select>
              <p className="field-hint" id={`${id}-player-help`}>{squad.isLoading ? "Loading squad…" : squad.error ? "The squad could not be loaded; the event can still be saved without a player." : "Optional."}</p>
            </div>
          </div>
          <ZonePicker value={form.zone} onChange={set("zone")} />
          <div className="field">
            <label htmlFor={`${id}-note`}>Note</label>
            <textarea id={`${id}-note`} rows={2} maxLength={280} value={form.note} onChange={(event) => set("note")(event.target.value)} aria-describedby={`${id}-note-count`} />
            <p className="field-hint" id={`${id}-note-count`}>{form.note.length}/280 characters.</p>
          </div>
          {problem && <p className="field-error" role="alert">{problem}</p>}
          <ActionError error={add.error} />
          <div className="actions"><button className="button" type="submit" disabled={add.isPending}>{add.isPending ? "Adding…" : "Add event"}</button></div>
        </form>
      )}
      <ActionError error={remove.error} />
      {match.events.length === 0 ? (
        <Empty title="No events tagged">
          <p>{canWrite ? "Tag turnovers, recoveries, chances and goals with their pitch zone to see where things happen." : "Tagged events appear here."}</p>
        </Empty>
      ) : (
        <div className="table-wrap">
          <table>
            <caption className="muted small" style={{ textAlign: "left", padding: "8px 12px 0" }}>{match.events.length} tagged events, in match order</caption>
            <thead><tr><th scope="col">Minute</th><th scope="col">Event</th><th scope="col">Zone</th><th scope="col">Player</th><th scope="col">Note</th>{canWrite && <th scope="col">Actions</th>}</tr></thead>
            <tbody>
              {match.events.map((event) => (
                <tr key={event.id}>
                  <td className="small">{event.minute}&apos;{event.period && <div className="muted small">{periodLabel(event.period)}</div>}</td>
                  <td className="small">{eventLabel(event.event_type)}</td>
                  <td className="small">{event.zone ? zoneLabel(event.zone) : <span className="muted">Not recorded</span>}</td>
                  <td className="small">{event.player_name ?? <span className="muted">–</span>}</td>
                  <td className="small" style={{ overflowWrap: "anywhere" }}>{event.note}</td>
                  {canWrite && (
                    <td>
                      <Confirm label="Delete" title="Delete this event?" disabled={remove.isPending}
                        onConfirm={async () => { try { await remove.mutateAsync(event.id); onSaved("Event deleted."); } catch { /* Shown above the table. */ } }}>
                        {eventLabel(event.event_type)} at {event.minute}&apos; is removed from this match. Events cannot be edited, so delete and add again to correct one.
                      </Confirm>
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

const W = 200, H = 300, CELL_W = W / 3, CELL_H = H / 3;

/** Where events happened, as counts on a small pitch with a table carrying the same numbers. */
export function ZoneSummary({ summary }: { summary: EventSummary }) {
  const id = useId();
  const types = summary.by_type.filter((item) => item.count > 0);
  const [chosen, setChosen] = useState(() => (types.some((item) => item.event_type === "TURNOVER") ? "TURNOVER" : ""));
  const type = chosen && types.some((item) => item.event_type === chosen) ? chosen : "";
  const counts = useMemo(() => {
    const result = new Map<string, number>();
    if (type) for (const cell of summary.cells) { if (cell.event_type === type) result.set(cell.zone, cell.count); }
    else for (const zone of summary.by_zone) result.set(zone.zone, zone.count);
    return result;
  }, [summary, type]);
  const total = type ? (types.find((item) => item.event_type === type)?.count ?? 0) : summary.total;
  const zoned = [...counts.values()].reduce((sum, count) => sum + count, 0);
  const unzoned = total - zoned;
  const max = Math.max(0, ...counts.values());
  const label = type ? eventLabel(type) : "All tagged events";

  if (summary.total === 0) {
    return <Empty title="No zone data yet"><p>Tag events with a pitch zone to see where the team wins and loses the ball.</p></Empty>;
  }

  return (
    <div className="stack">
      <div className="field" style={{ maxWidth: 320 }}>
        <label htmlFor={`${id}-type`}>Show</label>
        <select id={`${id}-type`} value={type} onChange={(event) => setChosen(event.target.value)}>
          <option value="">All tagged events ({summary.total})</option>
          {types.map((item) => <option key={item.event_type} value={item.event_type}>{eventLabel(item.event_type)} ({item.count})</option>)}
        </select>
      </div>
      <div className="pitch-summary">
        <figure style={{ margin: 0 }}>
          <svg viewBox={`-6 -6 ${W + 12} ${H + 12}`} role="img" aria-labelledby={`${id}-title ${id}-desc`}>
            <title id={`${id}-title`}>{`${label} by pitch zone`}</title>
            <desc id={`${id}-desc`}>Our team attacks upwards. The table next to this pitch lists the same counts.</desc>
            <rect className="pitch-grass" x={0} y={0} width={W} height={H} />
            {zoneRows.flatMap((row, r) => zoneColumns.map((column, c) => {
              const zone = `${row.third}_${column.side}`;
              const count = counts.get(zone) ?? 0;
              const strength = max ? count / max : 0;
              return (
                <g key={zone}>
                  {count > 0 && <rect className="pitch-cell" x={c * CELL_W + 2} y={r * CELL_H + 2} width={CELL_W - 4} height={CELL_H - 4} rx={3} opacity={0.15 + strength * 0.7} />}
                  <text className={`pitch-count${strength > 0.55 ? " strong" : ""}`} x={c * CELL_W + CELL_W / 2} y={r * CELL_H + CELL_H / 2}>{count}</text>
                </g>
              );
            }))}
            <rect className="pitch-line" x={0} y={0} width={W} height={H} />
            <line className="pitch-line" x1={0} y1={H / 2} x2={W} y2={H / 2} />
            <circle className="pitch-line" cx={W / 2} cy={H / 2} r={24} />
            <rect className="pitch-line" x={50} y={0} width={100} height={40} />
            <rect className="pitch-line" x={50} y={H - 40} width={100} height={40} />
            <line className="pitch-line" x1={0} y1={CELL_H} x2={W} y2={CELL_H} strokeDasharray="4 4" />
            <line className="pitch-line" x1={0} y1={CELL_H * 2} x2={W} y2={CELL_H * 2} strokeDasharray="4 4" />
            <line className="pitch-line" x1={CELL_W} y1={0} x2={CELL_W} y2={H} strokeDasharray="4 4" />
            <line className="pitch-line" x1={CELL_W * 2} y1={0} x2={CELL_W * 2} y2={H} strokeDasharray="4 4" />
          </svg>
          <figcaption className="pitch-caption" style={{ textAlign: "center" }}>Top: opponent&apos;s goal. Bottom: our goal.</figcaption>
        </figure>
        <div className="stack">
          <div className="table-wrap">
            <table>
              <caption className="muted small" style={{ textAlign: "left", padding: "8px 12px 0" }}>{label}: {total} in total</caption>
              <thead><tr><th scope="col">Zone</th><th scope="col">Count</th></tr></thead>
              <tbody>
                {zoneRows.flatMap((row) => zoneColumns.map((column) => {
                  const zone = `${row.third}_${column.side}`;
                  return <tr key={zone}><td className="small">{zoneLabel(zone)}</td><td className="small">{counts.get(zone) ?? 0}</td></tr>;
                }))}
                <tr><td className="small">Zone not recorded</td><td className="small">{unzoned}</td></tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </div>
  );
}
