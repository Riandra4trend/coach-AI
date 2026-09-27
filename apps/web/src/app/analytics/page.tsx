"use client";

import "./analytics.css";
import Link from "next/link";
import { dateTime, orgPath, queryString } from "../../lib/api";
import { items, type PlayerTable, type TeamAnalytics } from "../../lib/analytics";
import { useWorkspace } from "../../components/session";
import { RequireTeam } from "../../components/shell";
import { Empty, Loading, PageHeading } from "../../components/ui";
import { AccessError, useTeamScoped } from "../../components/analytics/data";
import { RangeFilter, useAnalyticsRange } from "../../components/analytics/range";
import { InsightsPanel } from "../../components/analytics/insights";
import { PlayersTable } from "../../components/analytics/players-table";
import { DevelopmentSection, Kpis, MatchSections, TrainingSections, TrendCard } from "../../components/analytics/team-sections";

export default function AnalyticsPage() {
  const { organizationId, teamId, team, organization, capabilities } = useWorkspace();
  const timezone = organization?.timezone;
  const rangeState = useAnalyticsRange(team?.season ?? "", timezone);
  const { range, ready, linkQuery } = rangeState;
  const query = queryString({ team_id: teamId, from: range.from, to: range.to });
  const enabled = !!organizationId && !!teamId && ready;
  const analytics = useTeamScoped<TeamAnalytics>(enabled ? orgPath(organizationId, `/analytics/team${query}`) : null, teamId);
  const players = useTeamScoped<PlayerTable>(enabled ? orgPath(organizationId, `/analytics/players${query}`) : null, teamId);
  const data = analytics.data;
  const squad = items(players.data?.items);

  return (
    <>
      <PageHeading
        title="Analytics"
        description={team
          ? `How ${team.name} is doing, computed from recorded matches, training sessions, feedback and curriculum plans. Every average shows how many records it is based on.`
          : "Team and player trends from recorded matches and training."}
      />
      <RequireTeam>
        <RangeFilter key={teamId} state={rangeState} window={data?.window} pending={analytics.isFetching && !analytics.isLoading} />

        {analytics.isLoading && <Loading label="Computing team analytics…" />}
        {analytics.error && <AccessError error={analytics.error} subject="analytics for this team" />}
        {data && (
          <div className="stack" style={{ gap: 18, opacity: analytics.isPlaceholderData ? 0.6 : 1 }} aria-busy={analytics.isPlaceholderData}>
            <Kpis data={data} />
            <TrendCard data={data} />
            <MatchSections data={data} />
            <TrainingSections data={data} organizationId={organizationId} />
            <DevelopmentSection data={data} />
          </div>
        )}

        {/* A team the user cannot read fails both requests the same way; one message is enough. */}
        {ready && !analytics.error && <section className="card" aria-labelledby="players-heading" style={{ opacity: players.isPlaceholderData ? 0.6 : 1 }}>
          <div className="an-section-head">
            <div>
              <h2 id="players-heading">Players</h2>
              <p>
                Match figures from this team&apos;s completed matches in the period; training attendance from per-player records
                {players.data ? ` (${players.data.recorded_sessions} session${players.data.recorded_sessions === 1 ? "" : "s"} recorded)` : ""}. Select a player for their match-by-match record.
              </p>
            </div>
          </div>
          {players.isLoading && <Loading label="Loading squad figures…" />}
          {players.error && <AccessError error={players.error} subject="this team's players" />}
          {players.data && (squad.length === 0 ? (
            <Empty title="No players on this team">
              <p>Add the squad in Players to see individual figures here.</p>
              <p style={{ marginTop: 12 }}><Link className="button" href="/players">Add players</Link></p>
            </Empty>
          ) : (
            <PlayersTable rows={squad} linkQuery={linkQuery} timezone={timezone} />
          ))}
        </section>}

        {data && ready && (
          <InsightsPanel
            key={`${teamId}:${range.from}:${range.to}`}
            organizationId={organizationId} teamId={teamId} teamName={data.team.name}
            from={range.from} to={range.to} gemini={capabilities.gemini} timezone={timezone}
          />
        )}
        {data && <p className="muted small">Computed {dateTime(data.generated_at, timezone)}.</p>}
      </RequireTeam>
    </>
  );
}
