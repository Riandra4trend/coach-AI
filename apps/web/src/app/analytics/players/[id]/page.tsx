"use client";

import "../../analytics.css";
import Link from "next/link";
import { useParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { api, dateTime, orgPath, queryString } from "../../../../lib/api";
import {
  formatDay, formatInstant, formatNumber, formatPct, items, playerName, resultWord, titleCase,
  type Assessment, type DevelopmentGoal, type PlayerDetail, type PlayerMatch,
} from "../../../../lib/analytics";
import { NOT_SET } from "../../../../lib/format";
import { useWorkspace } from "../../../../components/session";
import { Loading, PageHeading } from "../../../../components/ui";
import { AccessError } from "../../../../components/analytics/data";
import { RangeFilter, useAnalyticsRange } from "../../../../components/analytics/range";
import { ColumnChart, DataTable, HBars, LineChart } from "../../../../components/analytics/charts";
import { MissingNote } from "../../../../components/analytics/team-sections";

const domains: { key: keyof Pick<Assessment, "technical" | "tactical" | "physical" | "psychological" | "social">; label: string }[] = [
  { key: "technical", label: "Technical" },
  { key: "tactical", label: "Tactical" },
  { key: "physical", label: "Physical" },
  { key: "psychological", label: "Psychological" },
  { key: "social", label: "Social" },
];

function plural(count: number, one: string, many = `${one}s`): string { return `${count} ${count === 1 ? one : many}`; }
function cell(value: number | null, digits = 1, suffix = ""): string { return value === null ? NOT_SET : `${formatNumber(value, digits)}${suffix}`; }
function matchName(match: PlayerMatch): string { return `${formatDay(match.date)} vs ${match.opponent || "opponent not named"}`; }

/** Assessment domains are stored as free JSON; show scalar entries as "key: value" and anything else compactly. */
function entries(value: unknown): [string, string][] {
  if (!value || typeof value !== "object" || Array.isArray(value)) {
    return value === null || value === undefined || value === "" ? [] : [["", Array.isArray(value) ? value.join(", ") : String(value)]];
  }
  return Object.entries(value as Record<string, unknown>)
    .filter(([, item]) => item !== null && item !== undefined && item !== "")
    .map(([key, item]) => [titleCase(key), typeof item === "object" ? JSON.stringify(item) : String(item)]);
}
function metrics(value: unknown): string[] {
  if (Array.isArray(value)) return value.map((item) => (typeof item === "string" ? item : JSON.stringify(item))).filter(Boolean);
  return typeof value === "string" && value ? [value] : [];
}

function GoalItem({ goal, timezone }: { goal: DevelopmentGoal; timezone?: string }) {
  const measures = metrics(goal.success_metrics);
  return (
    <li>
      <div className="row"><strong>{goal.title}</strong><span className={`badge ${goal.status === "ACTIVE" ? "green" : ""}`}>{titleCase(goal.status)}</span></div>
      <div className="muted small">
        Set {formatInstant(goal.created_at, timezone)}{goal.target_date && ` · target ${formatDay(goal.target_date.slice(0, 10))}`}
      </div>
      {measures.length > 0 && <ul className="small" style={{ margin: "4px 0 0", paddingLeft: 18 }}>{measures.map((measure, index) => <li key={index}>{measure}</li>)}</ul>}
    </li>
  );
}

export default function PlayerAnalyticsPage() {
  const params = useParams<{ id: string }>();
  const { organizationId, organization, team, teams } = useWorkspace();
  const timezone = organization?.timezone;
  // The season preset uses the active team's season: players are reached from that team's table.
  const rangeState = useAnalyticsRange(team?.season ?? "", timezone);
  const { range, ready, linkQuery } = rangeState;
  const path = organizationId && ready ? orgPath(organizationId, `/analytics/players/${encodeURIComponent(params.id)}${queryString({ from: range.from, to: range.to })}`) : null;
  const detail = useQuery<PlayerDetail, Error>({
    queryKey: [path],
    queryFn: ({ signal }) => api<PlayerDetail>(path!, { signal }),
    enabled: !!path,
    retry: false,
    placeholderData: (previous) => (previous && previous.player.id === params.id ? previous : undefined),
  });
  const data = detail.data;
  const back = <Link className="button secondary" href={`/analytics${linkQuery}`}>Back to analytics</Link>;

  if (!data) {
    return (
      <>
        <PageHeading title="Player analytics" actions={back} />
        {!ready && <RangeFilter state={rangeState} />}
        {detail.isLoading && <Loading label="Loading player figures…" />}
        {detail.error && <AccessError error={detail.error} subject="this player's analytics" />}
      </>
    );
  }

  const { player, summary } = data;
  const matches = items(data.matches);
  const assessments = items(data.assessments);
  const goals = items(data.development_goals);
  const current = goals.filter((goal) => goal.status === "ACTIVE");
  const other = goals.filter((goal) => goal.status !== "ACTIVE");
  const categories = items(data.observations.by_category);
  const attendance = data.training_attendance;
  const playerTeam = teams.find((item) => item.id === player.team_id);
  const passed = matches.filter((match) => match.pass_completion !== null);

  const tiles = [
    { label: "Appearances", value: String(summary.appearances), n: `${summary.starts} started · n = ${plural(summary.matches_recorded, "match", "matches")} in the squad` },
    { label: "Minutes", value: String(summary.minutes), n: summary.appearances ? `${formatNumber(summary.minutes / summary.appearances, 0)} per appearance` : "no appearances" },
    { label: "Goals / assists", value: `${summary.goals} / ${summary.assists}`, n: `n = ${plural(summary.matches_recorded, "match", "matches")}` },
    { label: "Pass completion", value: formatPct(summary.pass_completion.value), n: summary.pass_completion.n ? `${summary.pass_completion.numerator}/${summary.pass_completion.denominator} passes · n = ${plural(summary.pass_completion.n, "match", "matches")}` : "passes not recorded" },
    { label: "Duels won", value: formatPct(summary.duels_won_pct.value), n: summary.duels_won_pct.n ? `${summary.duels_won_pct.numerator}/${summary.duels_won_pct.denominator} duels · n = ${plural(summary.duels_won_pct.n, "match", "matches")}` : "duels not recorded" },
    { label: "Training attendance", value: formatPct(attendance.rate.value), n: attendance.recorded ? `${attendance.present + attendance.late}/${attendance.recorded} present or late · n = ${plural(attendance.recorded, "session")}` : "no per-player records" },
  ];

  return (
    <>
      <PageHeading
        title={`${player.shirt_number !== null ? `${player.shirt_number}. ` : ""}${playerName(player)}`}
        description={[player.position, titleCase(player.status), playerTeam?.name].filter(Boolean).join(" · ")}
        actions={back}
      />
      <RangeFilter state={rangeState} window={data.window} pending={detail.isFetching} />
      <p className="notice info">
        These figures describe what was recorded in this period, not a ceiling. Use them to agree a current development area with the player, and read a small n as a prompt to keep observing.
      </p>

      <div className="stack" style={{ gap: 18, opacity: detail.isPlaceholderData ? 0.6 : 1 }} aria-busy={detail.isPlaceholderData}>
        <section className="an-kpis" aria-label="Player figures for the selected period">
          {tiles.map((tile) => (
            <div className="metric" key={tile.label}>
              <div className="value">{tile.value}</div>
              <div className="label">{tile.label}</div>
              <div className="n">{tile.n}</div>
            </div>
          ))}
        </section>

        <section className="card">
          <h2>Match by match</h2>
          {matches.length === 0 ? (
            <MissingNote title="No match statistics for this player in this period">
              A match appears once it is completed and the player&apos;s minutes, goals or other figures are recorded. Add player statistics to a match in <Link href="/matches">Matches</Link>.
            </MissingNote>
          ) : (
            <>
              <div className="an-card-grid" style={{ marginTop: 8 }}>
                <div>
                  <h3>Minutes played</h3>
                  <ColumnChart
                    label="Minutes played per match" height={180}
                    summary={`${summary.minutes} minutes across ${matches.length} matches.`}
                    points={matches.map((match) => ({
                      label: formatDay(match.date, "short"), value: match.minutes,
                      readout: `${matchName(match)} (${resultWord(match.result)} ${match.score_for}-${match.score_against}): ${match.minutes} minutes${match.started ? ", started" : match.minutes ? ", from the bench" : ", unused"}, ${plural(match.goals, "goal")}, ${plural(match.assists, "assist")}`,
                    }))}
                  />
                  <DataTable caption="Minutes per match" headers={["Match", "Started", "Minutes"]} rows={matches.map((match) => [matchName(match), match.started ? "Yes" : "No", match.minutes])} />
                </div>
                <div>
                  <h3>Pass completion</h3>
                  {passed.length === 0 ? (
                    <MissingNote title="Passes not recorded">No match in this period has this player&apos;s passes recorded. Add them with player statistics in <Link href="/matches">Matches</Link>.</MissingNote>
                  ) : (
                    <>
                      <p className="muted small">Recorded in {passed.length} of {plural(matches.length, "match", "matches")}; a gap is a match without passes recorded.</p>
                      <LineChart
                        label="Pass completion per match" domain={[0, 100]} formatTick={(value) => `${value}%`}
                        summary={`Recorded in ${passed.length} of ${matches.length} matches; pooled ${formatPct(summary.pass_completion.value)}.`}
                        categories={matches.map((match) => formatDay(match.date, "short"))}
                        readouts={matches.map((match) => `${matchName(match)}: ${match.pass_completion === null ? "passes not recorded" : `${formatPct(match.pass_completion)} (${match.passes_completed}/${match.passes})`}`)}
                        series={[{ name: "Pass completion", values: matches.map((match) => match.pass_completion), tone: "primary", marker: "circle" }]}
                      />
                      <DataTable caption="Pass completion per match" headers={["Match", "Passes", "Completed", "Completion"]} rows={matches.map((match) => [matchName(match), cell(match.passes, 0), cell(match.passes_completed, 0), cell(match.pass_completion, 1, "%")])} />
                    </>
                  )}
                </div>
              </div>
              <h3 style={{ marginTop: 14 }}>All recorded matches</h3>
              <div className="table-wrap" style={{ marginTop: 6 }}>
                <table>
                  <caption className="an-sr">Match-by-match figures, oldest first. A dash means the figure was not recorded.</caption>
                  <thead>
                    <tr>
                      <th scope="col">Match</th><th scope="col">Result</th><th scope="col" className="an-num">Minutes</th><th scope="col" className="an-num">Goals</th>
                      <th scope="col" className="an-num">Assists</th><th scope="col" className="an-num">Shots</th><th scope="col" className="an-num">Pass %</th>
                      <th scope="col" className="an-num">Duels won %</th><th scope="col" className="an-num">Recoveries</th><th scope="col" className="an-num">Turnovers</th>
                    </tr>
                  </thead>
                  <tbody>
                    {matches.map((match) => (
                      <tr key={match.match_id}>
                        <td>{matchName(match)}{match.team_id !== player.team_id && <div className="muted small">{teams.find((item) => item.id === match.team_id)?.name ?? "Another team"}</div>}</td>
                        <td>{resultWord(match.result)} {match.score_for}-{match.score_against}</td>
                        <td className="an-num">{match.minutes}{match.started ? "" : " (sub)"}</td>
                        <td className="an-num">{match.goals}</td>
                        <td className="an-num">{match.assists}</td>
                        <td className="an-num">{cell(match.shots, 0)}</td>
                        <td className="an-num">{cell(match.pass_completion, 1, "%")}</td>
                        <td className="an-num">{cell(match.duels_won_pct, 1, "%")}</td>
                        <td className="an-num">{cell(match.recoveries, 0)}</td>
                        <td className="an-num">{cell(match.turnovers, 0)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </>
          )}
        </section>

        <div className="an-card-grid">
          <section className="card">
            <h2>Current development areas</h2>
            <p className="muted small">Active development goals, followed by earlier ones. Goals are not limited to the selected period.</p>
            {goals.length === 0 ? (
              <MissingNote title="No development goals recorded">
                This player has no development goals yet. Agree one current development area with the player and record how you will know it is improving.
              </MissingNote>
            ) : (
              <>
                {current.length === 0 && <p className="muted small" style={{ marginTop: 8 }}>No goal is active right now.</p>}
                <ul className="an-timeline">{current.map((goal) => <GoalItem key={goal.id} goal={goal} timezone={timezone} />)}</ul>
                {other.length > 0 && (
                  <>
                    <h3 style={{ marginTop: 12 }}>Earlier goals</h3>
                    <ul className="an-timeline">{other.map((goal) => <GoalItem key={goal.id} goal={goal} timezone={timezone} />)}</ul>
                  </>
                )}
              </>
            )}
          </section>

          <section className="card">
            <h2>Training attendance</h2>
            {attendance.recorded === 0 ? (
              <MissingNote title="No per-player attendance in this period">
                Session feedback in this workspace records how many players attended, not who, so there are no individual records for this period.
              </MissingNote>
            ) : (
              <>
                <p className="small" style={{ marginTop: 4 }}>{formatPct(attendance.rate.value)} present or late, n = {plural(attendance.recorded, "recorded session")}.</p>
                <HBars
                  label="Training attendance records" max={attendance.recorded}
                  rows={[
                    { key: "present", label: "Present", value: attendance.present, display: String(attendance.present) },
                    { key: "late", label: "Late", value: attendance.late, display: String(attendance.late) },
                    { key: "excused", label: "Excused", value: attendance.excused, display: String(attendance.excused) },
                    { key: "absent", label: "Absent", value: attendance.absent, display: String(attendance.absent) },
                  ]}
                />
              </>
            )}
            <h2 style={{ marginTop: 16 }}>Coach observations</h2>
            {data.observations.n === 0 ? (
              <MissingNote title="No observations in this period">
                Notes about this player from matches and training appear here by category. Add them from a match in <Link href="/matches">Matches</Link>.
              </MissingNote>
            ) : (
              <>
                <p className="muted small">n = {plural(data.observations.n, "observation")} in this period.</p>
                <HBars label="Observations by category" rows={categories.map((item) => ({ key: item.category, label: titleCase(item.category), value: item.count, display: String(item.count) }))} />
              </>
            )}
          </section>
        </div>

        <section className="card">
          <h2>Assessments</h2>
          <p className="muted small">Newest first, all time (up to 50). Scores are shown exactly as the assessor recorded them.</p>
          {assessments.length === 0 ? (
            <MissingNote title="No assessments recorded">This player has not been assessed yet, so there is no assessment history to show.</MissingNote>
          ) : (
            <ol className="an-timeline">
              {assessments.map((assessment) => {
                const recorded = domains.map((domain) => ({ ...domain, values: entries(assessment[domain.key]) })).filter((domain) => domain.values.length);
                return (
                  <li key={assessment.id}>
                    <strong>{formatInstant(assessment.assessed_at, timezone)}</strong>
                    <span className="muted small">{assessment.assessor_name && ` · ${assessment.assessor_name}`}</span>
                    {recorded.length > 0 ? (
                      <dl className="an-domains">
                        {recorded.map((domain) => (
                          <div key={domain.key}>
                            <dt>{domain.label}</dt>
                            <dd>{domain.values.map(([key, value]) => (key ? `${key}: ${value}` : value)).join(" · ")}</dd>
                          </div>
                        ))}
                      </dl>
                    ) : <p className="muted small">No domain scores were recorded.</p>}
                    {assessment.notes && <p className="small" style={{ marginTop: 4 }}>{assessment.notes}</p>}
                  </li>
                );
              })}
            </ol>
          )}
        </section>
        <p className="muted small">Computed {dateTime(data.generated_at, timezone)}.</p>
      </div>
    </>
  );
}
