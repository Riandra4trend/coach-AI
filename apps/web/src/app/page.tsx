"use client";

import Link from "next/link";
import { dateTime, orgPath, useResource } from "../lib/api";
import type { CalendarEvent, Dashboard, Items, Notification, Training } from "../lib/types";
import { useWorkspace } from "../components/session";
import { RequireTeam } from "../components/shell";
import { Badge, Empty, ErrorNotice, Loading, PageHeading } from "../components/ui";

function loadTone(load: string): "green" | "amber" | "red" | "" {
  if (load === "HIGH") return "red";
  if (load === "MEDIUM") return "amber";
  if (load === "RECOVERY" || load === "LOW") return "green";
  return "";
}

function TrainingRow({ session }: { session: Training }) {
  return (
    <tr>
      <td><Link href={`/training/${session.id}`}>{session.title}</Link><div className="muted small">{session.primary_objective}</div></td>
      <td><Badge>{session.status}</Badge></td>
      <td><span className={`badge ${loadTone(session.training_load)}`}>{session.training_load}</span></td>
      <td>{session.duration_minutes} min</td>
      <td className="muted small">{session.origin === "AI_GENERATED" ? "AI draft" : "Coach"}</td>
    </tr>
  );
}

export default function DashboardPage() {
  const { organizationId, teamId, team } = useWorkspace();
  const dashboard = useResource<Dashboard & { pending_approval: number; training_focus: { objective: string; sessions: number }[] }>(
    organizationId && teamId ? orgPath(organizationId, `/dashboard?team_id=${teamId}`) : null,
  );
  const notifications = useResource<Items<Notification>>(organizationId ? orgPath(organizationId, "/notifications") : null);

  return (
    <>
      <PageHeading
        title={team ? `${team.name} dashboard` : "Dashboard"}
        description="Current squad, schedule and training history for the active team. Every number below comes from your own records."
        actions={<Link className="button" href="/coach">Ask the AI coach</Link>}
      />
      <RequireTeam>
        {dashboard.isLoading && <Loading label="Loading team overview…" />}
        <ErrorNotice error={dashboard.error} />
        {dashboard.data && (
          <>
            <section className="grid metrics">
              <div className="metric"><div className="value">{dashboard.data.players}</div><div className="label">Players in squad</div></div>
              <div className="metric"><div className="value">{dashboard.data.training_sessions}</div><div className="label">Training plans</div></div>
              <div className="metric"><div className="value">{dashboard.data.pending_approval}</div><div className="label">Drafts awaiting approval</div></div>
              <div className="metric"><div className="value">{dashboard.data.upcoming_events.length}</div><div className="label">Upcoming events</div></div>
            </section>

            <section className="grid two">
              <div className="card">
                <div className="between"><h2>Next on the schedule</h2><Link className="button secondary small" href="/calendar">Open calendar</Link></div>
                {dashboard.data.upcoming_events.length === 0 ? (
                  <Empty title="Nothing scheduled">
                    <p>Schedule an approved session or add a match to see it here.</p>
                  </Empty>
                ) : (
                  <ul className="stack" style={{ listStyle: "none", padding: 0, marginTop: 10 }}>
                    {dashboard.data.upcoming_events.map((event: CalendarEvent) => (
                      <li key={event.id} className="event" style={{ border: "1px solid var(--line)", borderRadius: 8 }}>
                        <div>
                          <strong>{event.title}</strong>
                          <div className="muted small">{dateTime(event.starts_at, event.timezone)} · {event.event_type}</div>
                        </div>
                        {event.training_id && <Link className="button secondary small" href={`/training/${event.training_id}`}>View plan</Link>}
                      </li>
                    ))}
                  </ul>
                )}
              </div>

              <div className="card">
                <h2>Training focus, last 30 days</h2>
                <p className="muted small">What this team actually trained, counted from saved sessions.</p>
                {dashboard.data.training_focus.length === 0 ? (
                  <Empty title="No sessions in the last 30 days"><p>Plans you create appear here so you can see the balance of your programme.</p></Empty>
                ) : (
                  <ul className="stack" style={{ listStyle: "none", padding: 0, marginTop: 10 }}>
                    {dashboard.data.training_focus.map((item) => (
                      <li key={item.objective} className="between">
                        <span>{item.objective}</span>
                        <Badge>{item.sessions} {item.sessions === 1 ? "session" : "sessions"}</Badge>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            </section>

            <section className="card">
              <div className="between"><h2>Recent training plans</h2><Link className="button secondary small" href="/training">All training</Link></div>
              {dashboard.data.recent_training.length === 0 ? (
                <Empty title="No training plans yet">
                  <p>Create a plan yourself, or ask the AI coach to draft one from this team&apos;s data.</p>
                </Empty>
              ) : (
                <div className="table-wrap" style={{ marginTop: 10 }}>
                  <table>
                    <thead><tr><th>Session</th><th>Status</th><th>Load</th><th>Duration</th><th>Origin</th></tr></thead>
                    <tbody>{dashboard.data.recent_training.map((session) => <TrainingRow key={session.id} session={session} />)}</tbody>
                  </table>
                </div>
              )}
            </section>
          </>
        )}

        {notifications.data && notifications.data.items.length > 0 && (
          <section className="card">
            <h2>Recent activity</h2>
            <ul className="stack" style={{ listStyle: "none", padding: 0, marginTop: 10 }}>
              {notifications.data.items.slice(0, 5).map((item) => (
                <li key={item.id} className="between">
                  <div><strong>{item.title}</strong><div className="muted small">{item.body}</div></div>
                  <Link className="button secondary small" href={item.href}>Open</Link>
                </li>
              ))}
            </ul>
          </section>
        )}
      </RequireTeam>
    </>
  );
}
