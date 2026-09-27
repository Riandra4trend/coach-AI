"use client";

import { useMemo, useState, type FormEvent } from "react";
import { api, errorMessage, orgPath, useAction, useResource } from "../../lib/api";
import type { Items, Player } from "../../lib/types";
import {
  inputValue, numberOrNull, playerName, sheetLineError, titleCase,
  type MatchDetail, type PlayerCountKey, type PlayerStatSheet,
} from "../../lib/matches";
import { Confirm, Empty, ErrorNotice, Loading } from "../ui";
import { ActionError, useReload } from "./common";

type Column = { key: "minutes" | "goals" | "assists" | PlayerCountKey; label: string; max: number; core: boolean };
const columns: Column[] = [
  { key: "minutes", label: "Minutes", max: 150, core: true },
  { key: "goals", label: "Goals", max: 20, core: true },
  { key: "assists", label: "Assists", max: 20, core: true },
  { key: "shots", label: "Shots", max: 100, core: true },
  { key: "shots_on_target", label: "On target", max: 100, core: true },
  { key: "passes", label: "Passes", max: 1000, core: true },
  { key: "passes_completed", label: "Completed", max: 1000, core: true },
  { key: "turnovers", label: "Turnovers", max: 300, core: true },
  { key: "progressive_passes", label: "Progressive passes", max: 1000, core: false },
  { key: "dribbles", label: "Dribbles", max: 200, core: false },
  { key: "successful_dribbles", label: "Successful dribbles", max: 200, core: false },
  { key: "duels", label: "Duels", max: 300, core: false },
  { key: "duels_won", label: "Duels won", max: 300, core: false },
  { key: "recoveries", label: "Recoveries", max: 300, core: false },
  { key: "interceptions", label: "Interceptions", max: 300, core: false },
  { key: "tackles", label: "Tackles", max: 300, core: false },
];
const pairs: [PlayerCountKey, PlayerCountKey, string][] = [
  ["shots_on_target", "shots", "shots on target cannot exceed shots"],
  ["passes_completed", "passes", "passes completed cannot exceed passes"],
  ["successful_dribbles", "dribbles", "successful dribbles cannot exceed dribbles"],
  ["duels_won", "duels", "duels won cannot exceed duels"],
];

type Row = { player_id: string; name: string; position: string; started: boolean; values: Record<Column["key"], string> };

function emptyValues(): Row["values"] {
  return Object.fromEntries(columns.map((column) => [column.key, ""])) as Row["values"];
}

/** Every squad player gets a row; a row joins the sheet once minutes played are entered. */
export function PlayerSheet({ match, path, organizationId, canWrite, onSaved }: {
  match: MatchDetail; path: string; organizationId: string; canWrite: boolean; onSaved: (message: string) => void;
}) {
  const squad = useResource<Items<Player>>(canWrite ? orgPath(organizationId, `/teams/${match.team_id}/players`) : null);
  if (!canWrite) return <SheetView match={match} />;
  if (squad.isLoading) return <Loading label="Loading squad…" />;
  if (squad.error) return <ErrorNotice error={squad.error} />;
  if (!squad.data) return null;
  return <SheetEditor key={match.stats_version} match={match} path={path} squad={squad.data.items} onSaved={onSaved} />;
}

function SheetEditor({ match, path, squad, onSaved }: { match: MatchDetail; path: string; squad: Player[]; onSaved: (message: string) => void }) {
  const reload = useReload();
  const [rows, setRows] = useState<Row[]>(() => {
    const lines = new Map(match.player_stats.map((line) => [line.player_id, line]));
    const players = [...squad].sort((a, b) => (a.shirt_number ?? 999) - (b.shirt_number ?? 999) || a.last_name.localeCompare(b.last_name));
    const result: Row[] = players.map((player) => {
      const line = lines.get(player.id);
      const values = emptyValues();
      if (line) for (const column of columns) values[column.key] = inputValue(line[column.key]);
      return { player_id: player.id, name: playerName(player), position: player.position, started: line?.started ?? false, values };
    });
    // Keep lines for players who have since left the squad list, so saving never drops them silently.
    for (const line of match.player_stats) {
      if (players.some((player) => player.id === line.player_id)) continue;
      const values = emptyValues();
      for (const column of columns) values[column.key] = inputValue(line[column.key]);
      result.push({ player_id: line.player_id, name: playerName(line), position: line.position, started: line.started, values });
    }
    return result;
  });
  const [detailed, setDetailed] = useState(false);
  const [rowErrors, setRowErrors] = useState<Record<string, string>>({});
  const [problem, setProblem] = useState("");
  const save = useAction(async (body: unknown) => api<PlayerStatSheet>(`${path}/player-stats`, { method: "PUT", body }));
  const clear = useAction(async () => api<PlayerStatSheet>(`${path}/player-stats`, { method: "PUT", body: { stats_version: match.stats_version, items: [] } }));
  const completed = match.status === "COMPLETED";
  const included = useMemo(() => rows.filter((row) => row.values.minutes.trim() !== ""), [rows]);
  const visible = columns.filter((column) => detailed || column.core);

  const update = (playerID: string, change: (row: Row) => Row) =>
    setRows((current) => current.map((row) => (row.player_id === playerID ? change(row) : row)));

  function validate(): Record<string, string> {
    const found: Record<string, string> = {};
    for (const row of rows) {
      const filled = columns.some((column) => row.values[column.key].trim() !== "");
      if (row.values.minutes.trim() === "") {
        if (filled || row.started) found[row.player_id] = "Enter minutes played, or clear this row.";
        continue;
      }
      for (const column of columns) {
        const value = numberOrNull(row.values[column.key]);
        if (value !== null && (!Number.isInteger(value) || value < 0 || value > column.max)) {
          found[row.player_id] = `${column.label}: enter a whole number from 0 to ${column.max}.`;
          break;
        }
      }
      if (found[row.player_id]) continue;
      for (const [done, attempted, message] of pairs) {
        const a = numberOrNull(row.values[done]), b = numberOrNull(row.values[attempted]);
        if (a !== null && (b === null || a > b)) { found[row.player_id] = `${message.charAt(0).toUpperCase()}${message.slice(1)} (record both).`; break; }
      }
    }
    return found;
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    setProblem("");
    const found = validate();
    setRowErrors(found);
    if (Object.keys(found).length) { setProblem("Some rows need attention before the sheet can be saved."); return; }
    if (included.filter((row) => row.started).length > 11) { setProblem("At most 11 players can be marked as starters."); return; }
    const goals = included.reduce((sum, row) => sum + (numberOrNull(row.values.goals) ?? 0), 0);
    if (match.score_for !== null && goals > match.score_for) { setProblem(`Players are credited with ${goals} goals but the team scored ${match.score_for}.`); return; }
    const items = included.map((row) => ({
      player_id: row.player_id,
      started: row.started,
      ...Object.fromEntries(columns.map((column) => [column.key, numberOrNull(row.values[column.key])]).filter(([, value]) => value !== null)),
    }));
    try {
      await save.mutateAsync({ stats_version: match.stats_version, items });
      onSaved(`Player sheet saved with ${items.length} ${items.length === 1 ? "player" : "players"}.`);
    } catch (failure) {
      // Line numbers in API messages count the rows that were sent.
      const line = sheetLineError(errorMessage(failure));
      if (line && included[line.line - 1]) setRowErrors({ [included[line.line - 1].player_id]: line.text });
    }
  }

  if (rows.length === 0) {
    return <Empty title="No players in this squad"><p>Add players to the team on the Players page, then record their minutes here.</p></Empty>;
  }
  const lineFailure = save.error && sheetLineError(errorMessage(save.error));

  return (
    <form className="form-stack" onSubmit={submit} noValidate>
      {!completed && (
        <p className="notice">Player statistics are recorded once the match is completed with its score. Record the result first.</p>
      )}
      <div className="between">
        <p className="muted small">
          Enter minutes for everyone who played; leave other boxes empty when they were not recorded.
          {" "}{included.length} on the sheet, {included.filter((row) => row.started).length} starters.
        </p>
        <label className="row small" style={{ gap: 6 }}>
          <input type="checkbox" checked={detailed} onChange={(event) => setDetailed(event.target.checked)} style={{ width: 18, minHeight: 18 }} />
          Show all statistic columns
        </label>
      </div>
      <div className="table-wrap sheet">
        <table>
          <caption className="muted small" style={{ textAlign: "left", padding: "8px 8px 0" }}>Player statistics against {match.opponent}</caption>
          <thead>
            <tr>
              <th scope="col">Player</th>
              <th scope="col">Started</th>
              {visible.map((column) => <th scope="col" key={column.key}>{column.label}</th>)}
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr key={row.player_id} className={rowErrors[row.player_id] ? "line-error" : undefined}>
                <th scope="row" className="player-cell">
                  {row.name}
                  {row.position && <div className="muted small">{titleCase(row.position)}</div>}
                  {rowErrors[row.player_id] && <p className="field-error" id={`sheet-error-${row.player_id}`}>{rowErrors[row.player_id]}</p>}
                </th>
                <td>
                  <input type="checkbox" checked={row.started} aria-label={`${row.name} started`} disabled={!completed}
                    onChange={(event) => update(row.player_id, (current) => ({ ...current, started: event.target.checked }))} />
                </td>
                {visible.map((column) => (
                  <td key={column.key}>
                    <input type="number" inputMode="numeric" min={0} max={column.max} step={1} value={row.values[column.key]} disabled={!completed}
                      aria-label={`${row.name} ${column.label.toLowerCase()}`}
                      aria-invalid={!!rowErrors[row.player_id]}
                      aria-describedby={rowErrors[row.player_id] ? `sheet-error-${row.player_id}` : undefined}
                      onChange={(event) => update(row.player_id, (current) => ({ ...current, values: { ...current.values, [column.key]: event.target.value } }))} />
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {problem && <p className="notice error" role="alert">{problem}</p>}
      {save.error && !lineFailure && <ActionError error={save.error} onReload={reload} />}
      {lineFailure && <p className="notice error" role="alert">The sheet was not saved. {lineFailure.text}</p>}
      <ActionError error={clear.error} onReload={reload} />
      <div className="actions">
        <button className="button" type="submit" disabled={!completed || save.isPending}>{save.isPending ? "Saving…" : "Save sheet"}</button>
        {match.player_stat_count > 0 && (
          <Confirm label="Clear sheet" title="Clear the player sheet?" disabled={clear.isPending}
            onConfirm={async () => { try { await clear.mutateAsync(); onSaved("Player sheet cleared."); } catch { /* Shown above. */ } }}>
            Every player line for this match is removed. Team statistics, events and observations stay.
          </Confirm>
        )}
      </div>
    </form>
  );
}

function SheetView({ match }: { match: MatchDetail }) {
  if (match.player_stats.length === 0) {
    return <Empty title="No player statistics recorded"><p>A coach or analyst can add the player sheet once the match is completed.</p></Empty>;
  }
  return (
    <div className="table-wrap sheet">
      <table>
        <thead><tr><th scope="col">Player</th><th scope="col">Started</th>{columns.map((column) => <th scope="col" key={column.key}>{column.label}</th>)}</tr></thead>
        <tbody>
          {match.player_stats.map((line) => (
            <tr key={line.player_id}>
              <td>{playerName(line)}</td>
              <td>{line.started ? "Yes" : "No"}</td>
              {columns.map((column) => <td key={column.key}>{line[column.key] ?? <span className="muted">–</span>}</td>)}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
