"use client";

import Link from "next/link";
import { useState, type ReactNode } from "react";
import { orgPath, useResource } from "../../lib/api";
import {
  formatDay, formatNumber, formatPct, items, playerName, resultWord, titleCase,
  type Average, type MatchPoint, type TeamAnalytics, type ThemeCatalog,
} from "../../lib/analytics";
import { ColumnChart, DataTable, HBars, Legend, LineChart, MirrorChart } from "./charts";
import { ErrorNotice, Loading } from "../ui";

export function MissingNote({ title, children }: { title: string; children: ReactNode }) {
  return <div className="an-missing-note"><strong>{title}</strong>{children}</div>;
}

function plural(count: number, one: string, many = `${one}s`): string {
  return `${count} ${count === 1 ? one : many}`;
}
function none(average: Average | undefined): Average { return average ?? { value: null, n: 0 }; }
function cell(value: number | null, digits = 1, suffix = ""): string {
  return value === null ? "not recorded" : `${formatNumber(value, digits)}${suffix}`;
}
function matchName(match: MatchPoint): string {
  return `${formatDay(match.date)} vs ${match.opponent || "opponent not named"}`;
}

// KPI tiles -----------------------------------------------------------------------------------

export function Kpis({ data }: { data: TeamAnalytics }) {
  const { record, training } = data;
  const pass = none(data.averages.pass_completion);
  const attendance = training.attendance;
  const matches = plural(record.played, "completed match", "completed matches");
  const tiles: { label: string; value: string; n: string }[] = [
    { label: "Played", value: String(record.played), n: `n = ${matches}` },
    {
      label: "Won-drawn-lost", value: `${record.won}-${record.drawn}-${record.lost}`,
      n: record.played ? `${formatNumber(record.points_per_match.value, 2)} points per match · n = ${record.played}` : "no completed matches",
    },
    {
      label: "Goals for / against", value: `${record.goals_for} / ${record.goals_against}`,
      n: record.played ? `difference ${record.goal_difference > 0 ? "+" : ""}${record.goal_difference} · ${plural(record.clean_sheets, "clean sheet")} · n = ${record.played}` : "no completed matches",
    },
    {
      label: "Average pass completion", value: formatPct(pass.value),
      n: pass.n ? `n = ${plural(pass.n, "match", "matches")} with passes recorded` : "no match has passes recorded",
    },
    {
      label: "Average training attendance", value: formatPct(attendance.rate_pct.value),
      n: attendance.rate_pct.n
        ? `${formatNumber(attendance.average_present.value)} of ${attendance.squad_size} players · n = ${plural(attendance.rate_pct.n, "session")} with feedback`
        : attendance.average_present.n
          ? `${formatNumber(attendance.average_present.value)} players on average · no active players on the squad list`
          : "no session feedback with attendance",
    },
    {
      label: "Sessions delivered", value: String(training.delivered_sessions),
      n: `completed or with feedback · n = ${plural(training.programme_sessions, "programme session")}`,
    },
  ];
  return (
    <section className="an-kpis" aria-label="Key figures for the selected period">
      {tiles.map((tile) => (
        <div className="metric" key={tile.label}>
          <div className="value">{tile.value}</div>
          <div className="label">{tile.label}</div>
          <div className="n">{tile.n}</div>
        </div>
      ))}
    </section>
  );
}

// Trend ---------------------------------------------------------------------------------------

export function TrendCard({ data }: { data: TeamAnalytics }) {
  const { trend } = data;
  const all = items(trend.metrics);
  // A measure recorded in neither span says nothing about form; list it by name instead of as a card.
  const metrics = all.filter((metric) => metric.recent.n > 0 || metric.previous.n > 0);
  const unrecorded = all.filter((metric) => metric.recent.n === 0 && metric.previous.n === 0);
  if (trend.method !== "last_k_vs_previous_k" || !trend.recent || !trend.previous || all.length === 0) {
    return (
      <section className="card">
        <h2>Recent form</h2>
        <p className="muted small" style={{ marginTop: 4 }}>
          Recent form compares the latest matches with the ones before them, so it needs at least two completed matches in this period
          ({data.record.played === 1 ? "there is one" : `there are ${data.record.played}`}).
        </p>
      </section>
    );
  }
  return (
    <section className="card">
      <h2>Recent form</h2>
      <p className="muted small">
        The last {plural(trend.k, "match", "matches")} ({formatDay(trend.recent.from)} to {formatDay(trend.recent.to)}) against
        the {trend.k === 1 ? "match" : `${trend.k} matches`} before ({formatDay(trend.previous.from)} to {formatDay(trend.previous.to)}).
        With so few matches, treat a change as something to watch, not a verdict.
      </p>
      <ul className="an-trend">
        {metrics.map((metric) => {
          const better = metric.change === null || metric.change === 0 ? null : (metric.change > 0) === metric.higher_is_better;
          return (
            <li key={metric.key}>
              <div className="between">
                <span>{metric.label}</span>
                {better === null
                  ? <span className="badge">{metric.change === 0 ? "No change" : "Not comparable"}</span>
                  : <span className={`badge ${better ? "green" : "amber"}`}>{better ? "Better" : "Worse"}</span>}
              </div>
              <div className="figures small">
                {formatNumber(metric.recent.value, 2)} now (n = {metric.recent.n}) · {formatNumber(metric.previous.value, 2)} before (n = {metric.previous.n})
                {metric.change !== null && <> · change {metric.change > 0 ? "+" : ""}{formatNumber(metric.change, 2)}</>}
              </div>
            </li>
          );
        })}
      </ul>
      {unrecorded.length > 0 && (
        <p className="muted small" style={{ marginTop: 8 }}>
          Not recorded in these matches: {unrecorded.map((metric) => metric.label.replace(/ per match$/, "")).join(", ")}. Add them with team statistics in <Link href="/matches">Matches</Link>.
        </p>
      )}
    </section>
  );
}

// Matches -------------------------------------------------------------------------------------

function matchSeries(matches: MatchPoint[], label: string, pick: (match: MatchPoint) => number | null) {
  return matches.map((match) => {
    const value = pick(match);
    return { label: formatDay(match.date, "short"), value, readout: `${matchName(match)}: ${value === null ? `${label.toLowerCase()} not recorded` : `${formatNumber(value)} ${label.toLowerCase()}`}` };
  });
}

function MatchMetric({ matches, title, pick }: { matches: MatchPoint[]; title: string; pick: (match: MatchPoint) => number | null }) {
  const points = matchSeries(matches, title, pick);
  const recorded = points.filter((point) => point.value !== null);
  return (
    <div>
      <h3>{title}</h3>
      {recorded.length === 0 ? (
        <MissingNote title={`${title} not recorded`}>
          No match in this period has {title.toLowerCase()} recorded. Add team statistics to a match in <Link href="/matches">Matches</Link>.
        </MissingNote>
      ) : (
        <>
          <p className="muted small">Recorded for {recorded.length} of {plural(matches.length, "match", "matches")}; a short gray line marks a match without the figure.</p>
          <ColumnChart
            label={`${title} per match`} height={170}
            summary={`${recorded.length} of ${matches.length} matches recorded. Highest ${formatNumber(Math.max(...recorded.map((point) => point.value ?? 0)))}.`}
            points={points}
          />
          <DataTable caption={`${title} per match`} headers={["Match", title]} rows={matches.map((match, index) => [matchName(match), cell(points[index].value)])} />
        </>
      )}
    </div>
  );
}

export function MatchSections({ data }: { data: TeamAnalytics }) {
  const matches = items(data.matches);
  if (matches.length === 0) {
    return (
      <section className="card">
        <h2>Matches</h2>
        <MissingNote title="No completed matches in this period">
          A match counts once both scores are recorded and kick-off has passed (cancelled and postponed matches are left out).
          Record results in <Link href="/matches">Matches</Link>, or widen the period above.
        </MissingNote>
      </section>
    );
  }
  const possession = matches.map((match) => match.possession);
  const passing = matches.map((match) => match.pass_completion);
  const hasShare = possession.some((value) => value !== null) || passing.some((value) => value !== null);
  const categories = matches.map((match) => formatDay(match.date, "short"));
  return (
    <>
      <div className="an-card-grid">
        <section className="card">
          <h2>Results</h2>
          <p className="muted small">Oldest to newest, {plural(matches.length, "completed match", "completed matches")}.</p>
          <ol className="an-results" aria-label="Result of each match, oldest first">
            {matches.map((match) => (
              <li key={match.id} className={match.result} title={`${matchName(match)}: ${match.score_for}-${match.score_against}`}>
                <span aria-hidden="true">{match.result}</span>
                <span className="an-sr">{matchName(match)}: {resultWord(match.result)} {match.score_for}-{match.score_against}</span>
              </li>
            ))}
          </ol>
          <DataTable
            caption="Completed matches"
            headers={["Date", "Opponent", "Competition", "Score", "Result"]}
            rows={matches.map((match) => [formatDay(match.date), match.opponent, match.competition || titleCase(match.match_type), `${match.score_for}-${match.score_against}`, resultWord(match.result)])}
          />
        </section>
        <section className="card">
          <h2>Goals for and against</h2>
          <Legend entries={[{ label: "Goals for (above the line)", tone: "primary", shape: "bar" }, { label: "Goals against (below the line)", tone: "muted", shape: "bar" }]} />
          <MirrorChart
            label="Goals for and against per match"
            summary={`${data.record.goals_for} scored and ${data.record.goals_against} conceded in ${matches.length} matches.`}
            points={matches.map((match) => ({ label: formatDay(match.date, "short"), up: match.score_for, down: match.score_against, readout: `${matchName(match)}: scored ${match.score_for}, conceded ${match.score_against}` }))}
          />
          <DataTable caption="Goals per match" headers={["Match", "For", "Against"]} rows={matches.map((match) => [matchName(match), match.score_for, match.score_against])} />
        </section>
      </div>

      <section className="card">
        <h2>Possession and pass completion</h2>
        {!hasShare ? (
          <MissingNote title="Possession and passing not recorded">
            No match in this period has possession or passes recorded. Add team statistics to a match in <Link href="/matches">Matches</Link>.
          </MissingNote>
        ) : (
          <>
            <p className="muted small">
              Both are percentages on one scale. Window averages: possession {formatPct(none(data.averages.possession).value)} (n = {none(data.averages.possession).n}),
              pass completion {formatPct(none(data.averages.pass_completion).value)} (n = {none(data.averages.pass_completion).n}). Gaps are matches without the figure.
            </p>
            <Legend entries={[{ label: "Possession %", tone: "primary", shape: "circle" }, { label: "Pass completion %", tone: "muted", shape: "square" }]} />
            <LineChart
              label="Possession and pass completion per match" domain={[0, 100]} formatTick={(value) => `${value}%`}
              summary={`${possession.filter((value) => value !== null).length} matches with possession and ${passing.filter((value) => value !== null).length} with pass completion recorded.`}
              categories={categories}
              readouts={matches.map((match) => `${matchName(match)}: possession ${cell(match.possession, 1, "%")}, pass completion ${cell(match.pass_completion, 1, "%")}`)}
              series={[
                { name: "Possession", values: possession, tone: "primary", marker: "circle" },
                { name: "Pass completion", values: passing, tone: "muted", marker: "square" },
              ]}
            />
            <DataTable
              caption="Possession and pass completion per match"
              headers={["Match", "Possession", "Passes", "Completed", "Pass completion"]}
              rows={matches.map((match) => [matchName(match), cell(match.possession, 1, "%"), cell(match.passes, 0), cell(match.passes_completed, 0), cell(match.pass_completion, 1, "%")])}
            />
          </>
        )}
      </section>

      <section className="card">
        <h2>Shots, turnovers and final-third entries</h2>
        <p className="muted small">One chart per measure, each on its own scale, so the three are not compared by height.</p>
        <div className="an-multiples" style={{ marginTop: 10 }}>
          <MatchMetric matches={matches} title="Shots" pick={(match) => match.shots} />
          <MatchMetric matches={matches} title="Turnovers" pick={(match) => match.turnovers} />
          <MatchMetric matches={matches} title="Final-third entries" pick={(match) => match.final_third_entries} />
        </div>
      </section>
    </>
  );
}

// Training ------------------------------------------------------------------------------------

const loadLabels: Record<string, string> = { LOW: "Low", MEDIUM: "Medium", HIGH: "High", RECOVERY: "Recovery" };

function ThemeExplanation({ organizationId }: { organizationId: string }) {
  const [open, setOpen] = useState(false);
  const catalog = useResource<ThemeCatalog>(open ? orgPath(organizationId, "/analytics/themes") : null);
  return (
    <details className="an-table" onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary>How is this classified?</summary>
      <div className="stack small" style={{ marginTop: 6 }}>
        {catalog.isLoading && <Loading label="Loading the keyword list…" />}
        <ErrorNotice error={catalog.error} />
        {catalog.data && (
          <>
            <p className="muted">
              Each approved, scheduled or completed session is matched against these English and Indonesian keywords in its {catalog.data.fields.join(" and ").replace("primary_objective", "primary objective")}.
              The longest phrase wins, a trailing * matches any word ending, and a session matching several themes is split between them.
              Phrases ignored: {catalog.data.neutral_phrases.join(", ")}. Sessions that match nothing are counted as unclassified.
            </p>
            <div className="table-wrap">
              <table>
                <thead><tr><th scope="col">Theme</th><th scope="col">Keywords</th></tr></thead>
                <tbody>
                  {catalog.data.items.map((theme) => (
                    <tr key={theme.theme}><td>{theme.label}</td><td>{theme.keywords.length ? theme.keywords.join(", ") : "Used only when no other theme matches"}</td></tr>
                  ))}
                </tbody>
              </table>
            </div>
          </>
        )}
      </div>
    </details>
  );
}

export function TrainingSections({ data, organizationId }: { data: TeamAnalytics; organizationId: string }) {
  const { training } = data;
  const weeks = items(training.weekly_load);
  const recordedWeeks = weeks.filter((week) => week.srpe_load !== null);
  const loads = items(training.load_distribution.items);
  const balance = training.balance;
  const themes = items(balance.themes);
  const recent = items(balance.recent_sessions);
  const recentCounts = balance.recent_counts ?? {};
  const objectives = items(training.top_objectives);
  const attendance = training.attendance;
  const attendancePlayers = items(attendance.players);
  const topRecent = themes.map((theme) => ({ ...theme, recent: recentCounts[theme.theme] ?? 0 })).filter((theme) => theme.recent > 0).sort((a, b) => b.recent - a.recent);

  if (training.sessions === 0) {
    return (
      <section className="card">
        <h2>Training</h2>
        <MissingNote title="No training sessions in this period">
          A session is dated by its calendar event, else its first feedback, else when it was created. Plan sessions in <Link href="/training">Training</Link>,
          schedule them on the calendar and record feedback afterwards, or widen the period above.
        </MissingNote>
      </section>
    );
  }

  return (
    <>
      <div className="an-card-grid">
        <section className="card">
          <h2>Weekly training load</h2>
          <p className="muted small">Session-RPE: perceived exertion (1-10) × minutes, from the latest feedback on each session, by ISO week.</p>
          {recordedWeeks.length === 0 ? (
            <MissingNote title="No session feedback in this period">
              Load needs RPE and actual duration. Open a session in <Link href="/training">Training</Link> and choose Record feedback after it is delivered.
            </MissingNote>
          ) : (
            <>
              <p className="muted small">
                Weekly average {formatNumber(training.weekly_srpe_average.value, 0)} (n = {plural(training.weekly_srpe_average.n, "week")} with feedback).
                A gray line marks a week without feedback, which does not mean there was no training.
              </p>
              <ColumnChart
                label="Weekly session-RPE load"
                summary={`${recordedWeeks.length} of ${weeks.length} weeks have feedback. Highest week ${formatNumber(Math.max(...recordedWeeks.map((week) => week.srpe_load ?? 0)), 0)}.`}
                points={weeks.map((week) => ({
                  label: formatDay(week.week_start, "short"),
                  value: week.srpe_load,
                  readout: `Week of ${formatDay(week.week_start)}: ${week.srpe_load === null ? "no feedback recorded" : `load ${formatNumber(week.srpe_load, 0)} from ${plural(week.feedback_sessions, "session")}, ${week.minutes} minutes, average RPE ${formatNumber(week.average_rpe.value)}`} (${plural(week.programme_sessions, "programme session")})`,
                }))}
              />
              <DataTable
                caption="Weekly training load"
                headers={["Week starting", "Programme sessions", "With feedback", "Minutes", "sRPE load", "Average RPE"]}
                rows={weeks.map((week) => [formatDay(week.week_start), week.programme_sessions, week.feedback_sessions, cell(week.minutes, 0), cell(week.srpe_load, 0), cell(week.average_rpe.value)])}
              />
            </>
          )}
          {training.feedback_missing > 0 && (
            <p className="notice warning" style={{ marginTop: 10 }}>
              {plural(training.feedback_missing, "past session has", "past sessions have")} no feedback, so {training.feedback_missing === 1 ? "its" : "their"} load is unknown.
            </p>
          )}
        </section>

        <section className="card">
          <h2>Training load distribution</h2>
          <p className="muted small">Planned load of approved, scheduled and completed sessions (n = {training.load_distribution.n}).</p>
          {training.load_distribution.n === 0 ? (
            <MissingNote title="No programme sessions">Approve or schedule a plan in <Link href="/training">Training</Link> to see its planned load here.</MissingNote>
          ) : (
            <>
              <HBars
                label="Sessions by planned load" max={100}
                rows={loads.map((load) => ({ key: load.load, label: loadLabels[load.load] ?? titleCase(load.load), value: load.share_pct ?? 0, display: `${formatPct(load.share_pct)} · ${plural(load.sessions, "session")}` }))}
              />
              <DataTable caption="Sessions by planned load" headers={["Load", "Sessions", "Planned minutes", "Share"]} rows={loads.map((load) => [loadLabels[load.load] ?? load.load, load.sessions, load.planned_minutes, formatPct(load.share_pct)])} />
            </>
          )}
        </section>
      </div>

      <section className="card">
        <div className="an-section-head">
          <div>
            <h2>Training balance by theme</h2>
            <p>Classified from session titles and objectives, n = {plural(balance.n, "programme session")} ({balance.classified} classified, {balance.unclassified} unclassified).</p>
          </div>
        </div>
        {balance.n === 0 ? (
          <MissingNote title="No programme sessions to classify">Approve or schedule plans in <Link href="/training">Training</Link>.</MissingNote>
        ) : (
          <div className="an-card-grid">
            <div>
              <h3>Share of classified sessions</h3>
              {balance.classified === 0 ? (
                <MissingNote title="No session matched a theme">Titles and objectives did not contain any theme keyword. Open “How is this classified?” to see the list.</MissingNote>
              ) : (
                <HBars
                  label="Share of classified sessions by theme" max={100}
                  rows={themes.filter((theme) => theme.sessions > 0 || theme.theme !== "OTHER").map((theme) => ({
                    key: theme.theme, label: theme.label, value: theme.share_pct ?? 0,
                    display: theme.sessions ? `${formatPct(theme.share_pct)} · ${theme.sessions}` : "0",
                  }))}
                />
              )}
              <p className="muted small" style={{ marginTop: 6 }}>The number after the share is how many sessions mention the theme; a session with two themes counts half to each share.</p>
              <DataTable caption="Training balance by theme" headers={["Theme", "Sessions", "Weighted sessions", "Share"]} rows={themes.map((theme) => [theme.label, theme.sessions, formatNumber(theme.weighted_sessions, 2), formatPct(theme.share_pct)])} />
            </div>
            <div>
              <h3>Most recent sessions</h3>
              {topRecent.length > 0 && (
                <p className="small" style={{ marginTop: 4 }}>
                  {topRecent.slice(0, 3).map((theme) => `${theme.label} in ${theme.recent} of the last ${recent.length}`).join("; ")}.
                </p>
              )}
              <ul className="an-timeline">
                {recent.map((session) => (
                  <li key={session.training_id}>
                    <Link href={`/training/${session.training_id}`}>{session.title}</Link>
                    <div className="muted small">
                      {formatDay(session.date)}{session.date_basis === "CREATED" ? " (date created, not scheduled)" : session.date_basis === "FEEDBACK" ? " (date of feedback)" : ""}
                      {" · "}{items(session.themes).length ? items(session.themes).map((key) => themes.find((theme) => theme.theme === key)?.label ?? titleCase(key)).join(", ") : "unclassified"}
                    </div>
                  </li>
                ))}
              </ul>
            </div>
          </div>
        )}
        <ThemeExplanation organizationId={organizationId} />
      </section>

      <div className="an-card-grid">
        <section className="card">
          <h2>Top objectives</h2>
          <p className="muted small">Primary objectives of programme sessions, most frequent first.</p>
          {objectives.length === 0 ? (
            <MissingNote title="No objectives yet">Programme sessions in this period have no primary objective. Set one when you edit a plan in <Link href="/training">Training</Link>.</MissingNote>
          ) : (
            <>
              <HBars label="Sessions per objective" rows={objectives.map((objective, index) => ({ key: `${objective.objective}-${index}`, label: objective.objective, value: objective.sessions, display: plural(objective.sessions, "session") }))} />
              <DataTable caption="Top objectives" headers={["Objective", "Sessions"]} rows={objectives.map((objective) => [objective.objective, objective.sessions])} />
            </>
          )}
        </section>

        <section className="card">
          <h2>Attendance</h2>
          {attendance.average_present.n === 0 ? (
            <MissingNote title="No attendance recorded">
              Attendance comes from session feedback (players present). Record feedback on a delivered session in <Link href="/training">Training</Link>.
            </MissingNote>
          ) : attendance.rate_pct.n === 0 ? (
            <p className="small" style={{ marginTop: 4 }}>
              On average {formatNumber(attendance.average_present.value)} players attended (n = {plural(attendance.average_present.n, "session")} with feedback).
              No rate is shown because the squad list has no active players; add them in <Link href="/players">Players</Link>.
            </p>
          ) : (
            <p className="small" style={{ marginTop: 4 }}>
              On average {formatNumber(attendance.average_present.value)} of {attendance.squad_size} registered players attended ({formatPct(attendance.rate_pct.value)}, n = {plural(attendance.rate_pct.n, "session")} with feedback).
            </p>
          )}
          {attendance.sessions_above_squad > 0 && (
            <p className="notice warning" style={{ marginTop: 8 }}>
              {plural(attendance.sessions_above_squad, "session recorded", "sessions recorded")} more players than the {attendance.squad_size} active players on the squad list, so the rate can exceed 100%.
              Check the squad in <Link href="/players">Players</Link>.
            </p>
          )}
          <h3 style={{ marginTop: 12 }}>By player</h3>
          {attendancePlayers.length === 0 ? (
            <p className="muted small">
              No per-player attendance is recorded for sessions in this period; session feedback stores the head count only.
            </p>
          ) : (
            <>
              <p className="muted small">Present or late, out of sessions with a record for the player ({plural(attendance.recorded_sessions, "session")} recorded).</p>
              <HBars
                label="Training attendance by player" max={100}
                rows={attendancePlayers.map((row) => ({
                  key: row.player.id, label: playerName(row.player), value: row.rate.value ?? 0,
                  display: row.rate.value === null ? "no record" : `${formatPct(row.rate.value, 0)} · ${row.rate.numerator}/${row.rate.denominator}`,
                }))}
              />
              <DataTable
                caption="Training attendance by player" headers={["Player", "Recorded", "Present", "Late", "Excused", "Absent", "Rate"]}
                rows={attendancePlayers.map((row) => [playerName(row.player), row.recorded, row.present, row.late, row.excused, row.absent, formatPct(row.rate.value)])}
              />
            </>
          )}
        </section>
      </div>
    </>
  );
}

// Development focus ---------------------------------------------------------------------------

export function DevelopmentSection({ data }: { data: TeamAnalytics }) {
  const focus = data.development_focus;
  const domains = items(focus.domains);
  return (
    <section className="card">
      <h2>Development-domain distribution</h2>
      <p className="muted small">
        Blocks of active or completed curricula overlapping this period, weighted by the days they overlap (n = {plural(focus.n, "block")} from {plural(focus.curricula, "curriculum", "curricula")}). Drafts are not counted.
      </p>
      {focus.n === 0 ? (
        <MissingNote title="No active curriculum blocks in this period">
          Plan and activate a curriculum in <Link href="/curriculum">Curriculum</Link> to see how its focus splits across technical, tactical, physical, psychological and social development.
        </MissingNote>
      ) : (
        <>
          <HBars
            label="Share of curriculum focus by development domain" max={100}
            rows={domains.map((domain) => ({
              key: domain.domain, label: domain.label, value: domain.share_pct ?? 0,
              display: `${formatPct(domain.share_pct)} · ${plural(domain.blocks, "block")}`,
              detail: items(domain.examples).length ? `For example: ${items(domain.examples).join("; ")}` : undefined,
            }))}
          />
          <DataTable caption="Development domains" headers={["Domain", "Blocks", "Overlap days", "Share"]} rows={domains.map((domain) => [domain.label, domain.blocks, domain.overlap_days, formatPct(domain.share_pct)])} />
        </>
      )}
    </section>
  );
}
