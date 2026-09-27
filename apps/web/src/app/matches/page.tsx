"use client";

import Link from "next/link";
import { useMemo, useState, type KeyboardEvent, type ReactNode } from "react";
import { api, orgPath, queryString, useAction, useResource } from "../../lib/api";
import type { Items } from "../../lib/types";
import { canWriteMatches, matchDate, scoreline, statusLabel, titleCase, venueLabel, type Match } from "../../lib/matches";
import { useWorkspace } from "../../components/session";
import { RequireTeam } from "../../components/shell";
import { Badge, Empty, ErrorNotice, Loading, Modal, PageHeading } from "../../components/ui";
import { ResultBadge } from "../../components/matches/common";
import { MatchForm, ResultForm, type MatchBody } from "../../components/matches/match-form";
import "./matches.css";

const tabs = [
  { key: "fixtures", label: "Fixtures" },
  { key: "results", label: "Results" },
  { key: "cancelled", label: "Cancelled" },
] as const;
type TabKey = (typeof tabs)[number]["key"];
const LIMIT = 200;

export default function MatchesPage() {
  const { organizationId, teamId, team, organization } = useWorkspace();
  const timezone = organization?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone;
  const canWrite = canWriteMatches(organization?.role);
  const [tab, setTab] = useState<TabKey>("fixtures");
  const [dialog, setDialog] = useState<"fixture" | "result" | null>(null);
  const [recording, setRecording] = useState<Match | null>(null);

  const list = (status: string, enabled: boolean) => enabled && organizationId && teamId
    ? orgPath(organizationId, `/matches${queryString({ team_id: teamId, status, limit: String(LIMIT) })}`)
    : null;
  const scheduled = useResource<Items<Match>>(list("SCHEDULED", tab === "fixtures"));
  const postponed = useResource<Items<Match>>(list("POSTPONED", tab === "fixtures"));
  const completed = useResource<Items<Match>>(list("COMPLETED", tab === "results"));
  const cancelled = useResource<Items<Match>>(list("CANCELLED", tab === "cancelled"));

  const create = useAction(async (body: MatchBody) =>
    api<Match>(orgPath(organizationId, "/matches"), { method: "POST", body: { team_id: teamId, ...body } }));
  const record = useAction(async (input: { match: Match; score_for: number; score_against: number }) =>
    api<Match>(orgPath(organizationId, `/matches/${input.match.id}`), {
      method: "PATCH",
      body: { version: input.match.version, status: "COMPLETED", score_for: input.score_for, score_against: input.score_against },
    }));

  // Fixtures read soonest first; the API returns newest first.
  const fixtures = useMemo(() => [...(scheduled.data?.items ?? []), ...(postponed.data?.items ?? [])]
    .sort((a, b) => new Date(a.starts_at).getTime() - new Date(b.starts_at).getTime()), [scheduled.data, postponed.data]);
  // "Now" is when the list was fetched, which keeps rendering pure; a refetch moves fixtures along.
  const now = Math.max(scheduled.dataUpdatedAt, postponed.dataUpdatedAt);
  const awaiting = fixtures.filter((match) => match.status === "SCHEDULED" && new Date(match.starts_at).getTime() < now);
  const upcoming = fixtures.filter((match) => !awaiting.includes(match));

  const results = useMemo(() => completed.data?.items ?? [], [completed.data]);
  const tally = useMemo(() => {
    const count = { WIN: 0, DRAW: 0, LOSS: 0, for: 0, against: 0 };
    for (const match of results) {
      if (match.result) count[match.result] += 1;
      count.for += match.score_for ?? 0;
      count.against += match.score_against ?? 0;
    }
    return count;
  }, [results]);

  function onTabKey(event: KeyboardEvent<HTMLDivElement>) {
    const index = tabs.findIndex((item) => item.key === tab);
    const next = event.key === "ArrowRight" ? index + 1 : event.key === "ArrowLeft" ? index - 1 : null;
    if (next === null) return;
    event.preventDefault();
    const key = tabs[(next + tabs.length) % tabs.length].key;
    setTab(key);
    document.getElementById(`match-tab-${key}`)?.focus();
  }

  const row = (match: Match, actions?: ReactNode) => (
    <div className="match-row" key={match.id}>
      <div className="when">{matchDate(match.starts_at, timezone)}</div>
      <div className="who">
        <div className="row" style={{ gap: 8 }}>
          <ResultBadge result={match.result} />
          <Link href={`/matches/${match.id}`}><strong>{match.opponent}</strong></Link>
          {match.status === "COMPLETED" && <span className="score">{scoreline(match)}</span>}
          {match.status !== "SCHEDULED" && match.status !== "COMPLETED" && <Badge>{statusLabel(match.status)}</Badge>}
        </div>
        <div className="muted small">
          {[match.competition || titleCase(match.match_type), match.venue ? venueLabel(match.venue) : "", match.location].filter(Boolean).join(" · ")}
        </div>
        {match.status === "COMPLETED" && (
          <div className="muted small">
            {[match.player_stat_count ? `${match.player_stat_count} player lines` : "No player sheet",
              `${match.event_count} events`, `${match.observation_count} observations`,
              match.review_count ? `${match.review_count} AI reviews` : ""].filter(Boolean).join(" · ")}
          </div>
        )}
      </div>
      <div className="row-actions">{actions}<Link className="button secondary small" href={`/matches/${match.id}`}>Open</Link></div>
    </div>
  );

  const truncated = (data?: Items<Match>) => data && data.items.length >= LIMIT
    ? <p className="muted small">Showing the {LIMIT} most recent. Older matches are not listed here.</p> : null;

  return (
    <>
      <PageHeading
        title="Matches"
        description={team ? `Fixtures and results for ${team.name}. Dates and times are in academy time (${timezone}).` : "Fixtures and results for the active team."}
        actions={canWrite ? (
          <>
            <button className="button secondary" type="button" onClick={() => setDialog("fixture")} disabled={!teamId}>Add fixture</button>
            <button className="button" type="button" onClick={() => setDialog("result")} disabled={!teamId}>Record result</button>
          </>
        ) : undefined}
      />
      <RequireTeam>
        {!canWrite && organization && (
          <p className="notice">Your role can view matches. Recording fixtures, results and statistics needs a coaching or analyst role.</p>
        )}
        <div className="match-tabs" role="tablist" aria-label="Match lists" onKeyDown={onTabKey}>
          {tabs.map((item) => (
            <button key={item.key} id={`match-tab-${item.key}`} type="button" role="tab" aria-selected={tab === item.key}
              aria-controls={`match-panel-${item.key}`} tabIndex={tab === item.key ? 0 : -1} onClick={() => setTab(item.key)}>
              {item.label}
            </button>
          ))}
        </div>

        {tab === "fixtures" && (
          <section id="match-panel-fixtures" role="tabpanel" aria-labelledby="match-tab-fixtures" className="stack">
            {(scheduled.isLoading || postponed.isLoading) && <Loading label="Loading fixtures…" />}
            <ErrorNotice error={scheduled.error || postponed.error} />
            {scheduled.data && postponed.data && (fixtures.length === 0 ? (
              <Empty title="No fixtures yet">
                <p>{canWrite ? "Add the next fixture, or record a match that has already been played." : "Fixtures appear here once a coach adds them."}</p>
              </Empty>
            ) : (
              <>
                {awaiting.length > 0 && (
                  <div className="stack">
                    <h2>Result not recorded yet</h2>
                    <p className="muted small">These fixtures have kicked off. Record the score to review them.</p>
                    <div className="match-list">
                      {awaiting.map((match) => row(match, canWrite && (
                        <button className="button small" type="button" onClick={() => { record.reset(); setRecording(match); }}>Record result</button>
                      )))}
                    </div>
                  </div>
                )}
                <div className="stack">
                  <h2>Upcoming</h2>
                  {upcoming.length === 0 ? <p className="muted small">No upcoming fixtures are scheduled.</p> : (
                    <div className="match-list">{upcoming.map((match) => row(match))}</div>
                  )}
                </div>
                {truncated(scheduled.data)}
              </>
            ))}
          </section>
        )}

        {tab === "results" && (
          <section id="match-panel-results" role="tabpanel" aria-labelledby="match-tab-results" className="stack">
            {completed.isLoading && <Loading label="Loading results…" />}
            <ErrorNotice error={completed.error} />
            {completed.data && (results.length === 0 ? (
              <Empty title="No results recorded">
                <p>{canWrite ? "Record a result to add statistics, events and observations, then request an AI match review." : "Results appear here once a coach records them."}</p>
              </Empty>
            ) : (
              <>
                <div className="grid metrics">
                  <div className="metric"><div className="value">{results.length}</div><div className="label">Played</div></div>
                  <div className="metric"><div className="value">{tally.WIN}-{tally.DRAW}-{tally.LOSS}</div><div className="label">Won, drawn, lost</div></div>
                  <div className="metric"><div className="value">{tally.for}:{tally.against}</div><div className="label">Goals for and against</div></div>
                </div>
                <div className="match-list">{results.map((match) => row(match))}</div>
                {truncated(completed.data)}
              </>
            ))}
          </section>
        )}

        {tab === "cancelled" && (
          <section id="match-panel-cancelled" role="tabpanel" aria-labelledby="match-tab-cancelled" className="stack">
            {cancelled.isLoading && <Loading label="Loading cancelled matches…" />}
            <ErrorNotice error={cancelled.error} />
            {cancelled.data && (cancelled.data.items.length === 0
              ? <Empty title="No cancelled matches"><p>Matches you cancel stay here with anything recorded against them.</p></Empty>
              : <div className="match-list">{cancelled.data.items.map((match) => row(match))}</div>)}
          </section>
        )}
      </RequireTeam>

      <Modal
        title={dialog === "result" ? "Record a played match" : "Add fixture"}
        description={dialog === "result"
          ? "Enter a match that has already been played. You can add statistics, events and observations on the next page."
          : "Schedule an upcoming match. You can record the result once it has been played."}
        open={dialog !== null}
        onOpenChange={(open) => { if (!open) { setDialog(null); create.reset(); } }}
      >
        {dialog && (
          <MatchForm
            key={dialog}
            mode={dialog}
            timezone={timezone}
            pending={create.isPending}
            error={create.error}
            submitLabel={dialog === "result" ? "Save result" : "Add fixture"}
            onSubmit={async (body) => {
              try {
                await create.mutateAsync(body);
                setTab(dialog === "result" ? "results" : "fixtures");
                setDialog(null);
              } catch { /* The error is shown in the form. */ }
            }}
          />
        )}
      </Modal>

      <Modal
        title={recording ? `Result against ${recording.opponent}` : "Record result"}
        description={recording ? `Kick-off ${matchDate(recording.starts_at, timezone)}. Saving the score marks the match completed.` : ""}
        open={recording !== null}
        onOpenChange={(open) => { if (!open) setRecording(null); }}
      >
        {recording && (
          <ResultForm
            match={recording}
            pending={record.isPending}
            error={record.error}
            onReload={() => { setRecording(null); void scheduled.refetch(); }}
            onSubmit={async (scores) => {
              try {
                await record.mutateAsync({ match: recording, ...scores });
                setRecording(null);
              } catch { /* The error is shown in the form. */ }
            }}
          />
        )}
      </Modal>
    </>
  );
}
