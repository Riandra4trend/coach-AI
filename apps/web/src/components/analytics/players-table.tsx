"use client";

import Link from "next/link";
import { useMemo, useState, type ReactNode } from "react";
import { formatInstant, formatNumber, formatPct, playerName, titleCase, type PlayerRow } from "../../lib/analytics";
import { NOT_SET } from "../../lib/format";

type Column = {
  key: string; label: string; numeric?: boolean;
  sort: (row: PlayerRow) => number | string | null;
  cell: (row: PlayerRow) => ReactNode;
};

function rate(value: number | null, n: number, noun: string) {
  return value === null ? <span className="muted">{NOT_SET}</span> : <>{formatPct(value)}<div className="muted small">n = {n} {noun}</div></>;
}

/** Squad table: sortable by any column with the header buttons; missing values always sort last. */
export function PlayersTable({ rows, linkQuery, timezone }: { rows: PlayerRow[]; linkQuery: string; timezone?: string }) {
  const [sort, setSort] = useState<{ key: string; direction: "ascending" | "descending" }>({ key: "", direction: "ascending" });
  const columns: Column[] = useMemo(() => [
    {
      key: "player", label: "Player", sort: (row) => playerName(row.player),
      cell: (row) => (
        <>
          <Link href={`/analytics/players/${row.player.id}${linkQuery}`}>
            {row.player.shirt_number !== null && `${row.player.shirt_number}. `}{playerName(row.player)}
          </Link>
          <div className="muted small">{[row.player.position, titleCase(row.player.status)].filter(Boolean).join(" · ")}</div>
        </>
      ),
    },
    { key: "apps", label: "Appearances", numeric: true, sort: (row) => row.appearances, cell: (row) => <>{row.appearances}<div className="muted small">{row.starts} started</div></> },
    { key: "minutes", label: "Minutes", numeric: true, sort: (row) => row.minutes, cell: (row) => row.minutes },
    { key: "goals", label: "Goals", numeric: true, sort: (row) => row.goals, cell: (row) => row.goals },
    { key: "assists", label: "Assists", numeric: true, sort: (row) => row.assists, cell: (row) => row.assists },
    { key: "pass", label: "Pass completion", numeric: true, sort: (row) => row.pass_completion.value, cell: (row) => rate(row.pass_completion.value, row.pass_completion.n, row.pass_completion.n === 1 ? "match" : "matches") },
    { key: "shots", label: "Shots", numeric: true, sort: (row) => row.shots.value, cell: (row) => row.shots.value === null ? <span className="muted">{NOT_SET}</span> : formatNumber(row.shots.value, 0) },
    { key: "duels", label: "Duels won", numeric: true, sort: (row) => row.duels_won_pct.value, cell: (row) => rate(row.duels_won_pct.value, row.duels_won_pct.n, row.duels_won_pct.n === 1 ? "match" : "matches") },
    { key: "attendance", label: "Training attendance", numeric: true, sort: (row) => row.training_attendance.value, cell: (row) => rate(row.training_attendance.value, row.training_attendance.n, row.training_attendance.n === 1 ? "session" : "sessions") },
    {
      key: "assessed", label: "Last assessed", sort: (row) => row.latest_assessment_at ? Date.parse(row.latest_assessment_at) : null,
      cell: (row) => row.latest_assessment_at ? formatInstant(row.latest_assessment_at, timezone) : <span className="muted">Never</span>,
    },
  ], [linkQuery, timezone]);

  const sorted = useMemo(() => {
    const column = columns.find((item) => item.key === sort.key);
    // Until a header is chosen, keep the API order: shirt number, then name.
    if (!column) return rows;
    const sign = sort.direction === "ascending" ? 1 : -1;
    return [...rows].sort((a, b) => {
      const left = column.sort(a);
      const right = column.sort(b);
      if (left === null && right === null) return playerName(a.player).localeCompare(playerName(b.player));
      if (left === null) return 1;
      if (right === null) return -1;
      const order = typeof left === "number" && typeof right === "number" ? left - right : String(left).localeCompare(String(right));
      return order === 0 ? playerName(a.player).localeCompare(playerName(b.player)) : order * sign;
    });
  }, [rows, columns, sort]);

  const toggle = (key: string, numeric?: boolean) => setSort((current) => current.key === key
    ? { key, direction: current.direction === "ascending" ? "descending" : "ascending" }
    // Numbers are most useful highest first; names and dates start in their natural order.
    : { key, direction: numeric ? "descending" : "ascending" });

  return (
    <div className="table-wrap">
      <table>
        <caption className="an-sr">Squad figures for the selected period. Column headers are buttons that sort the table.</caption>
        <thead>
          <tr>
            {columns.map((column) => (
              <th key={column.key} scope="col" className={column.numeric ? "an-num" : undefined} aria-sort={sort.key === column.key ? sort.direction : undefined}>
                <button type="button" className="an-sort" onClick={() => toggle(column.key, column.numeric)}>
                  {column.label}
                  <span aria-hidden="true">{sort.key === column.key ? (sort.direction === "ascending" ? "▲" : "▼") : ""}</span>
                </button>
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {sorted.map((row) => (
            <tr key={row.player.id}>
              {columns.map((column) => <td key={column.key} className={column.numeric ? "an-num" : undefined}>{column.cell(row)}</td>)}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
