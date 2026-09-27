"use client";

import Link from "next/link";
import { useMemo, useState } from "react";
import { api, dateTime, orgPath, useAction, useResource } from "../../lib/api";
import type { Items, Training, TrainingPlan } from "../../lib/types";
import { useWorkspace } from "../../components/session";
import { RequireTeam } from "../../components/shell";
import { PlanEditor } from "../../components/plan";
import { Badge, Empty, ErrorNotice, Loading, Modal, PageHeading } from "../../components/ui";

const statuses = ["DRAFT", "APPROVED", "SCHEDULED", "COMPLETED", "CANCELLED", "ARCHIVED"];

export default function TrainingPage() {
  const { organizationId, teamId, team } = useWorkspace();
  const sessions = useResource<Items<Training>>(organizationId && teamId ? orgPath(organizationId, `/training?team_id=${teamId}`) : null);
  const [creating, setCreating] = useState(false);
  const [status, setStatus] = useState("");
  const [origin, setOrigin] = useState("");
  const [search, setSearch] = useState("");

  const create = useAction(async (plan: TrainingPlan) =>
    api<Training>(orgPath(organizationId, "/training/drafts"), { method: "POST", body: { team_id: teamId, plan } }));

  const filtered = useMemo(() => {
    const items = sessions.data?.items ?? [];
    const term = search.trim().toLowerCase();
    return items.filter((session) =>
      (!status || session.status === status)
      && (!origin || session.origin === origin)
      && (!term || session.title.toLowerCase().includes(term) || session.primary_objective.toLowerCase().includes(term)));
  }, [sessions.data, status, origin, search]);

  return (
    <>
      <PageHeading
        title="Training library"
        description={team ? `Plans for ${team.name}. Drafts stay editable until you approve them.` : "Training plans for the active team."}
        actions={<button className="button" type="button" onClick={() => setCreating(true)} disabled={!teamId}>New plan</button>}
      />
      <RequireTeam>
        <section className="card">
          <div className="form-grid">
            <div className="field">
              <label htmlFor="filter-search">Search</label>
              <input id="filter-search" value={search} onChange={(event) => setSearch(event.target.value)} placeholder="Title or objective" />
            </div>
            <div className="field">
              <label htmlFor="filter-status">Status</label>
              <select id="filter-status" value={status} onChange={(event) => setStatus(event.target.value)}>
                <option value="">All statuses</option>
                {statuses.map((item) => <option key={item} value={item}>{item}</option>)}
              </select>
            </div>
            <div className="field">
              <label htmlFor="filter-origin">Created by</label>
              <select id="filter-origin" value={origin} onChange={(event) => setOrigin(event.target.value)}>
                <option value="">Anyone</option>
                <option value="COACH_CREATED">Coach</option>
                <option value="AI_GENERATED">AI draft</option>
              </select>
            </div>
          </div>
        </section>

        {sessions.isLoading && <Loading label="Loading training plans…" />}
        <ErrorNotice error={sessions.error} />
        {sessions.data && (filtered.length === 0 ? (
          <Empty title={sessions.data.items.length ? "No plans match these filters" : "No training plans yet"}>
            <p>{sessions.data.items.length
              ? "Clear the filters to see the full library."
              : "Create a plan yourself, or ask the AI coach to draft one from this team's data."}</p>
          </Empty>
        ) : (
          <div className="table-wrap">
            <table>
              <thead><tr><th>Session</th><th>Status</th><th>Load</th><th>Duration</th><th>Players</th><th>Updated</th></tr></thead>
              <tbody>
                {filtered.map((session) => (
                  <tr key={session.id}>
                    <td>
                      <Link href={`/training/${session.id}`}>{session.title}</Link>
                      <div className="muted small">{session.primary_objective}</div>
                    </td>
                    <td><Badge>{session.status}</Badge>{session.origin === "AI_GENERATED" && <div className="muted small">AI draft</div>}</td>
                    <td className="small">{session.training_load}</td>
                    <td className="small">{session.duration_minutes} min</td>
                    <td className="small">{session.player_count}</td>
                    <td className="small">{dateTime(session.updated_at)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ))}
      </RequireTeam>

      <Modal
        title="New training plan"
        description="Build the session activity by activity. The session length and equipment totals are calculated for you."
        open={creating}
        onOpenChange={setCreating}
      >
        <PlanEditor
          submitLabel="Save as draft"
          pending={create.isPending}
          error={create.error}
          onSubmit={async (plan) => { await create.mutateAsync(plan); setCreating(false); }}
        />
      </Modal>
    </>
  );
}
