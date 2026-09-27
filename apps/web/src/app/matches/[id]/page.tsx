"use client";

import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { useState, type ReactNode } from "react";
import { APIError, api, orgPath, useAction, useResource } from "../../../lib/api";
import {
  canUseAI, canWriteMatches, matchDate, scoreline, statusLabel, titleCase, venueLabel,
  type Match, type MatchDetail,
} from "../../../lib/matches";
import { useWorkspace } from "../../../components/session";
import { Badge, Confirm, ErrorNotice, Loading, Modal, PageHeading } from "../../../components/ui";
import { ActionError, ResultBadge, useReload } from "../../../components/matches/common";
import { MatchForm, ResultForm, type MatchBody } from "../../../components/matches/match-form";
import { TeamStats } from "../../../components/matches/team-stats";
import { PlayerSheet } from "../../../components/matches/player-sheet";
import { EventLog, ZoneSummary } from "../../../components/matches/events";
import { Observations } from "../../../components/matches/observations";
import { ReviewPanel } from "../../../components/matches/review";
import "../matches.css";

const sections = [
  { id: "team-stats", label: "Team statistics" },
  { id: "player-sheet", label: "Player sheet" },
  { id: "events", label: "Events" },
  { id: "zones", label: "Zones" },
  { id: "observations", label: "Observations" },
  { id: "ai-review", label: "AI review" },
];

export default function MatchDetailPage() {
  const params = useParams<{ id: string }>();
  const router = useRouter();
  const reload = useReload();
  const { organizationId, organization, teams, capabilities } = useWorkspace();
  const timezone = organization?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone;
  const canWrite = canWriteMatches(organization?.role);
  const path = organizationId ? orgPath(organizationId, `/matches/${encodeURIComponent(params.id)}`) : null;
  const match = useResource<MatchDetail>(path);
  const [editing, setEditing] = useState(false);
  const [recording, setRecording] = useState(false);
  const [notice, setNotice] = useState<{ section: string; text: string } | null>(null);

  const patch = useAction(async (body: MatchBody) => api<Match>(path!, { method: "PATCH", body: { version: match.data!.version, ...body } }));
  const remove = useAction(async () => api(path!, { method: "DELETE", body: { version: match.data!.version } }));
  const saved = (section: string) => (text: string) => setNotice({ section, text });
  // Live regions stay mounted so screen readers announce the message when it appears.
  const status = (section: string) => (
    <div role="status" aria-live="polite">{notice?.section === section && <p className="notice info">{notice.text}</p>}</div>
  );

  if (!organizationId || match.isLoading) return <Loading label="Loading match…" />;
  if (match.error) {
    const missing = match.error instanceof APIError && match.error.status === 404;
    return (
      <>
        <PageHeading title="Match" />
        {missing
          ? <div className="notice error" role="alert">This match does not exist in {organization?.name ?? "this academy"}. It may have been deleted, or the link belongs to another academy.</div>
          : <ErrorNotice error={match.error} />}
        <p><Link className="button secondary" href="/matches">Back to matches</Link></p>
      </>
    );
  }
  if (!match.data) return null;
  const data = match.data;
  const teamName = teams.find((team) => team.id === data.team_id)?.name ?? "";
  const recorded = data.player_stat_count + data.event_count + data.observation_count + data.review_count;
  // "Now" is when the match was fetched, which keeps rendering pure; the API allows 15 minutes of clock drift.
  const kickedOff = new Date(data.starts_at).getTime() <= match.dataUpdatedAt + 15 * 60000;
  // The API refuses to leave COMPLETED while a player sheet exists, so those actions wait for the sheet to be cleared.
  const sheetLocksStatus = data.status === "COMPLETED" && data.player_stat_count > 0;

  async function changeStatus(body: MatchBody, message: string) {
    try { await patch.mutateAsync(body); setNotice({ section: "header", text: message }); } catch { /* Shown under the header. */ }
  }

  const facts: [string, ReactNode][] = [
    ["Kick-off", matchDate(data.starts_at, timezone)],
    ["Home or away", data.venue ? venueLabel(data.venue) : ""],
    ["Competition", data.competition],
    ["Match type", titleCase(data.match_type)],
    ["Location", data.location],
    ["Formation", data.formation],
    ["Video", data.video_url ? <a href={data.video_url} target="_blank" rel="noopener noreferrer">Open video</a> : ""],
  ];

  return (
    <>
      <p className="small"><Link href="/matches">← All matches</Link></p>
      <PageHeading
        title={`${teamName ? `${teamName} vs ` : "vs "}${data.opponent}`}
        description={`${matchDate(data.starts_at, timezone)}${data.competition ? ` · ${data.competition}` : ""}. Times in academy time (${timezone}).`}
        actions={canWrite ? <button className="button secondary" type="button" onClick={() => { patch.reset(); setEditing(true); }}>Edit details</button> : undefined}
      />

      <section className="card stack" aria-label="Match summary">
        <div className="scoreboard">
          <ResultBadge result={data.result} />
          {data.status === "COMPLETED" || (data.score_for !== null && data.score_against !== null)
            ? <span className="big-score">{scoreline(data)}</span>
            : <span className="muted">No score recorded</span>}
          <Badge>{statusLabel(data.status)}</Badge>
        </div>
        <dl className="facts">
          {facts.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value || <span className="muted">Not recorded</span>}</dd></div>)}
        </dl>
        {canWrite && (
          <div className="actions">
            {data.status === "SCHEDULED" && (
              <>
                <button className="button" type="button" onClick={() => { patch.reset(); setRecording(true); }}>Record result</button>
                <button className="button secondary" type="button" disabled={patch.isPending} onClick={() => changeStatus({ status: "POSTPONED" }, "Match postponed.")}>Postpone</button>
              </>
            )}
            {data.status === "COMPLETED" && (
              <button className="button secondary" type="button" onClick={() => { patch.reset(); setRecording(true); }}>Correct score</button>
            )}
            {(data.status === "POSTPONED" || data.status === "CANCELLED") && (
              <button className="button secondary" type="button" disabled={patch.isPending}
                onClick={() => changeStatus({ status: "SCHEDULED", score_for: null, score_against: null }, "Match is scheduled again. Check the kick-off time.")}>
                Mark as scheduled
              </button>
            )}
            {data.status === "COMPLETED" && !sheetLocksStatus && (
              <Confirm label="Mark as not played" title="Mark this match as not played?" disabled={patch.isPending}
                onConfirm={() => changeStatus({ status: "SCHEDULED", score_for: null, score_against: null }, "Result removed; the match is scheduled again.")}>
                The score is removed and the match returns to the fixture list.
              </Confirm>
            )}
            {data.status !== "CANCELLED" && !sheetLocksStatus && (
              <Confirm label="Cancel match" title="Cancel this match?" disabled={patch.isPending}
                onConfirm={() => changeStatus({ status: "CANCELLED" }, "Match cancelled. Anything recorded against it is kept.")}>
                The match moves to the cancelled list. Statistics, events, observations and reviews are kept.
              </Confirm>
            )}
            {recorded === 0 && (
              <Confirm label="Delete match" title="Delete this match?" disabled={remove.isPending}
                onConfirm={async () => { try { await remove.mutateAsync(); router.push("/matches"); } catch { /* Shown below. */ } }}>
                Use this only for a fixture entered by mistake. It is removed permanently.
              </Confirm>
            )}
          </div>
        )}
        {canWrite && sheetLocksStatus && (
          <p className="muted small">To cancel this match or mark it as not played, clear the player sheet first: only completed matches hold player statistics.</p>
        )}
        {patch.isPending && <p className="muted small" role="status">Saving…</p>}
        {!editing && !recording && <ActionError error={patch.error} onReload={reload} />}
        <ActionError error={remove.error} onReload={reload} />
        {status("header")}
      </section>

      <nav className="section-nav" aria-label="Match sections">
        {sections.map((section) => <a key={section.id} className="chip" href={`#${section.id}`}>{section.label}</a>)}
      </nav>

      <section className="card stack" id="team-stats" aria-labelledby="team-stats-title">
        <h2 id="team-stats-title">Team statistics</h2>
        <TeamStats key={`stats-${data.version}`} match={data} path={path!} canWrite={canWrite} onSaved={saved("team-stats")} />
        {status("team-stats")}
      </section>

      <section className="card stack" id="player-sheet" aria-labelledby="player-sheet-title">
        <h2 id="player-sheet-title">Player sheet</h2>
        <PlayerSheet match={data} path={path!} organizationId={organizationId} canWrite={canWrite} onSaved={saved("player-sheet")} />
        {status("player-sheet")}
      </section>

      <section className="card stack" id="events" aria-labelledby="events-title">
        <h2 id="events-title">Events log</h2>
        {status("events")}
        <EventLog match={data} path={path!} organizationId={organizationId} canWrite={canWrite} kickedOff={kickedOff} onSaved={saved("events")} />
      </section>

      <section className="card stack" id="zones" aria-labelledby="zones-title">
        <h2 id="zones-title">Where it happened</h2>
        <p className="muted small">Counts of tagged events per pitch zone. Choose an event type, for example turnovers, to see where the ball was lost.</p>
        <ZoneSummary summary={data.event_summary} />
      </section>

      <section className="card stack" id="observations" aria-labelledby="observations-title">
        <h2 id="observations-title">Coach observations</h2>
        {status("observations")}
        <Observations match={data} organizationId={organizationId} timezone={timezone} canWrite={canWrite} onSaved={saved("observations")} />
      </section>

      <section className="card stack" id="ai-review" aria-labelledby="ai-review-title">
        <h2 id="ai-review-title">AI match review</h2>
        <ReviewPanel match={data} path={path!} timezone={timezone} teamName={teamName}
          canRequest={canWrite && canUseAI(organization?.role)} aiConfigured={capabilities.gemini} />
      </section>

      <Modal title="Edit match details" description={`Changes apply to the match against ${data.opponent}. Times are in academy time (${timezone}).`} open={editing} onOpenChange={setEditing}>
        {editing && (
          <MatchForm key={data.version} mode="edit" match={data} timezone={timezone} pending={patch.isPending} error={patch.error}
            onReload={() => { setEditing(false); patch.reset(); reload(); }} submitLabel="Save details"
            onSubmit={async (body) => {
              try { await patch.mutateAsync(body); setEditing(false); setNotice({ section: "header", text: "Match details saved." }); } catch { /* Shown in the form. */ }
            }} />
        )}
      </Modal>

      <Modal title={data.status === "COMPLETED" ? "Correct the score" : "Record result"}
        description={data.status === "COMPLETED" ? "Update the final score." : "Saving the score marks the match completed. You can then add player statistics and request a review."}
        open={recording} onOpenChange={setRecording}>
        {recording && (
          <ResultForm key={data.version} match={data} pending={patch.isPending} error={patch.error}
            onReload={() => { setRecording(false); patch.reset(); reload(); }}
            onSubmit={async (scores) => {
              try {
                await patch.mutateAsync({ status: "COMPLETED", ...scores });
                setRecording(false);
                setNotice({ section: "header", text: "Result saved." });
              } catch { /* Shown in the form. */ }
            }} />
        )}
      </Modal>
    </>
  );
}
