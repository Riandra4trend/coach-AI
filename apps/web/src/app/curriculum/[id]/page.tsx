"use client";

import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { useId, useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { CalendarDays, CheckCheck, Sparkles } from "lucide-react";
import { api, orgPath, queryString, useAction, useResource } from "../../../lib/api";
import type { Items, Training } from "../../../lib/types";
import {
  daysBetween, emptyOutlines, formatInstant, formatRange, liveSession, originLabel, permissionsFor, sessionCount, todayIn, weeksLabel,
  type Block, type CurriculumDetail, type LinkedSession, type SessionDraft,
} from "../../../lib/curriculum";
import { useWorkspace } from "../../../components/session";
import { Confirm, Loading, Modal, PageHeading } from "../../../components/ui";
import { AIError, ActionError, LoadBadge, Progress, Sources, StatusBadge, Warnings } from "../../../components/curriculum/common";
import { BlockCard, type DraftState } from "../../../components/curriculum/block-card";
import { ApproveAllDialog, DraftAllDialog, useDraftAll } from "../../../components/curriculum/bulk-actions";
import { EditForm, type PatchBody } from "../../../components/curriculum/edit-form";
import "../curriculum.css";

export default function CurriculumDetailPage() {
  const params = useParams<{ id: string }>();
  const router = useRouter();
  const cache = useQueryClient();
  const { organizationId, organization, teams, capabilities } = useWorkspace();
  const timezone = organization?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone;
  const can = permissionsFor(organization?.role);
  const path = organizationId ? orgPath(organizationId, `/curricula/${encodeURIComponent(params.id)}`) : null;
  const detail = useResource<CurriculumDetail>(path);
  const curriculum = detail.data;
  const open = curriculum?.status === "DRAFT" || curriculum?.status === "ACTIVE";
  const trainings = useResource<Items<Training>>(
    organizationId && curriculum && open && can.write ? orgPath(organizationId, `/training${queryString({ team_id: curriculum.team_id })}`) : null);
  const [now] = useState(() => Date.now());
  const today = todayIn(timezone, now);

  const [editing, setEditing] = useState(false);
  const [editKey, setEditKey] = useState(0);
  const [completing, setCompleting] = useState(false);
  const [actionError, setActionError] = useState<unknown>(null);
  const [drafts, setDrafts] = useState<Record<string, DraftState>>({});
  const [draftTarget, setDraftTarget] = useState<{ block: Block; index: number } | null>(null);
  const [draftNotes, setDraftNotes] = useState("");
  const [draftingAll, setDraftingAll] = useState(false);
  const [approvingAll, setApprovingAll] = useState(false);
  const [approvedCount, setApprovedCount] = useState(0);
  const notesId = useId();

  const update = useAction(async (body: PatchBody) => api<CurriculumDetail>(path!, { method: "PATCH", body }));
  const approve = useAction(async (version: number) => api<CurriculumDetail>(`${path}/approve`, { method: "POST", body: { version } }));
  const complete = useAction(async (version: number) => api<CurriculumDetail>(`${path}/complete`, { method: "POST", body: { version } }));
  const archive = useAction(async (version: number) => api<CurriculumDetail>(`${path}/archive`, { method: "POST", body: { version, confirmed: true } }));

  const refresh = () => { void cache.invalidateQueries(); };
  const reloadEditor = async () => {
    await detail.refetch();
    update.reset();
    setEditKey((key) => key + 1);
  };

  async function lifecycle(run: () => Promise<unknown>) {
    setActionError(null);
    try { await run(); } catch (failure) { setActionError(failure); }
  }
  async function link(block: Block, trainingId: string, outlineIndex: number | null) {
    await api<LinkedSession>(`${path}/blocks/${block.id}/sessions`, { method: "POST", body: { training_id: trainingId, outline_index: outlineIndex } });
    refresh();
  }
  async function unlink(session: LinkedSession) {
    await api(`${path}/blocks/${session.block_id}/sessions/${session.id}`, { method: "DELETE" });
    refresh();
  }
  async function draft(block: Block, index: number, notes: string) {
    const key = `${block.id}:${index}`;
    setDrafts((current) => ({ ...current, [key]: { pending: true } }));
    try {
      const result = await api<SessionDraft>(`${path}/blocks/${block.id}/outlines/${index}/draft`, { method: "POST", body: { notes } });
      setDrafts((current) => ({ ...current, [key]: { pending: false, result } }));
      refresh();
    } catch (failure) {
      setDrafts((current) => ({ ...current, [key]: { pending: false, error: failure } }));
    }
  }

  const bulk = useDraftAll(path, (key, state) => setDrafts((current) => ({ ...current, [key]: state })), refresh);

  const linkedIds = useMemo(() => new Set((curriculum?.blocks ?? []).flatMap((block) => block.sessions.map((session) => session.id))), [curriculum]);
  const sessions = useMemo(() => (curriculum?.blocks ?? []).flatMap((block) => block.sessions.map((session) => ({ block, session }))), [curriculum]);
  // An outline being drafted on its own is left to that request, so it is never drafted twice.
  const toDraft = useMemo(() => emptyOutlines(curriculum?.blocks ?? []).filter((target) => !drafts[`${target.block.id}:${target.index}`]?.pending), [curriculum, drafts]);
  const toApprove = useMemo(() => sessions.filter(({ session }) => session.status === "DRAFT"), [sessions]);

  if (detail.isPending) return <Loading label="Loading curriculum…" />;
  if (detail.error || !curriculum) return (
    <>
      <PageHeading title="Curriculum" />
      <ActionError error={detail.error ?? new Error("This curriculum could not be loaded.")} />
      <p><Link className="button secondary" href="/curriculum">Back to curricula</Link></p>
    </>
  );

  const team = teams.find((item) => item.id === curriculum.team_id);
  const status = curriculum.status;
  const canChange = open && can.write;
  const canDraft = canChange && can.ai;
  const canArchive = status !== "ARCHIVED" && (status === "DRAFT" ? can.write : can.approve);
  const draftKey = draftTarget ? `${draftTarget.block.id}:${draftTarget.index}` : "";
  const targetState = draftKey ? drafts[draftKey] : undefined;
  const targetOutline = draftTarget ? draftTarget.block.session_outlines[draftTarget.index] : undefined;
  const busy = approve.isPending || complete.isPending || archive.isPending;
  const outlineCount = curriculum.blocks.reduce((total, block) => total + block.session_outlines.length, 0);
  const live = sessions.filter(({ session }) => liveSession(session));
  const readyToSchedule = live.filter(({ session }) => session.status === "APPROVED" && !session.event_id).length;
  const onCalendar = live.filter(({ session }) => !!session.event_id).length;
  const showDraftAll = canDraft && capabilities.gemini && outlineCount > 0;
  const showApproveAll = open && can.approve && live.length > 0;
  const canPlan = status === "ACTIVE" && can.schedule;

  return (
    <>
      <PageHeading
        title={curriculum.title}
        description={`${team ? `${team.name} · ` : ""}${formatRange(curriculum.start_date, curriculum.end_date)} · ${weeksLabel(curriculum.start_date, curriculum.end_date)}`}
        actions={
          <>
            <StatusBadge status={status} />
            <span className="badge">{originLabel(curriculum.origin)}</span>
            {canChange && !editing && (
              <button className="button secondary" type="button" onClick={() => { update.reset(); setEditKey((key) => key + 1); setEditing(true); }}>Edit</button>
            )}
            {status === "DRAFT" && can.approve && !editing && (
              <button
                className="button"
                type="button"
                disabled={busy || curriculum.blocks.length === 0}
                onClick={() => lifecycle(() => approve.mutateAsync(curriculum.version))}
              >
                {approve.isPending ? "Approving…" : "Approve curriculum"}
              </button>
            )}
            {open && can.schedule && !editing && (
              <Link className="button secondary" href={`/curriculum/${curriculum.id}/schedule`}>Schedule curriculum</Link>
            )}
            {status === "ACTIVE" && can.approve && !editing && (
              <button className="button secondary" type="button" disabled={busy} onClick={() => setCompleting(true)}>Mark completed</button>
            )}
            {canArchive && !editing && (
              <Confirm label="Archive" title={`Archive “${curriculum.title}”?`} disabled={busy} onConfirm={() => lifecycle(() => archive.mutateAsync(curriculum.version))}>
                The curriculum becomes read-only history and stops counting as the team&apos;s plan. Its linked training sessions stay in
                the training library and on the calendar.
              </Confirm>
            )}
          </>
        }
      />
      <p><Link className="small" href="/curriculum">← All curricula</Link></p>

      <ActionError error={actionError} onReload={() => { setActionError(null); refresh(); }} />

      {status === "DRAFT" && !editing && (
        <p className="notice warning">
          Draft. {curriculum.blocks.length === 0
            ? "Add at least one block with Edit before approving it."
            : can.approve
              ? `Review the blocks below, then approve version ${curriculum.version} to make it the team's plan and schedule its sessions.`
              : "A head coach or director approves it before its sessions can be scheduled."}
          {curriculum.origin === "AI_GENERATED" && " It was drafted by the AI assistant: check every block against what you know about your players."}
        </p>
      )}
      {status === "ACTIVE" && curriculum.approved_at && (
        <p className="notice info">Active since {formatInstant(curriculum.approved_at, timezone)} (approved version {curriculum.approved_version}).</p>
      )}
      {(status === "COMPLETED" || status === "ARCHIVED") && (
        <p className="notice">This curriculum is kept as history and can no longer be changed. Create a new curriculum to plan further.</p>
      )}

      {editing ? (
        <EditForm
          key={editKey}
          detail={curriculum}
          canApprove={can.approve}
          pending={update.isPending}
          error={update.error}
          onSave={(body) => update.mutate(body, { onSuccess: () => setEditing(false) })}
          onCancel={() => { update.reset(); setEditing(false); }}
          onReload={() => { void reloadEditor(); }}
        />
      ) : (
        <>
          <section className="grid metrics">
            <div className="metric"><div className="value">{curriculum.blocks.length}</div><div className="label">Blocks</div></div>
            <div className="metric"><div className="value">{Math.round((daysBetween(curriculum.start_date, curriculum.end_date) + 1) / 7)}</div><div className="label">Weeks</div></div>
            <div className="metric"><div className="value">{curriculum.sessions_per_week}</div><div className="label">Sessions per week</div></div>
            <div className="metric"><div className="value">{curriculum.session_count}</div><div className="label">Linked sessions</div></div>
          </section>

          <section className="card stack">
            <h2>Overview</h2>
            {curriculum.focus && <p><strong>Focus:</strong> {curriculum.focus}</p>}
            {curriculum.description ? <p className="prose">{curriculum.description}</p> : <p className="muted small">No description yet.</p>}
            <div>
              <h3>Development objectives</h3>
              {curriculum.development_objectives.length ? (
                <ul className="curriculum-list">{curriculum.development_objectives.map((item, index) => <li key={`${index}-${item}`}>{item}</li>)}</ul>
              ) : <p className="muted small">None recorded.{canChange && " Add them with Edit."}</p>}
            </div>
            {curriculum.rationale && <div><h3>Why this progression</h3><p className="prose">{curriculum.rationale}</p></div>}
            {curriculum.notes && <div><h3>Notes</h3><p className="prose">{curriculum.notes}</p></div>}
          </section>

          <section className="card">
            <h2>Sources</h2>
            <Sources
              citations={curriculum.citations}
              empty={curriculum.origin === "AI_GENERATED"
                ? "The assistant did not cite any document from your knowledge library for this draft."
                : "No knowledge-library sources are attached. AI drafts list the documents they drew on here."}
            />
          </section>

          <section className="stack" aria-labelledby="timeline-heading">
            <div className="between">
              <h2 id="timeline-heading">Block timeline</h2>
              {!can.write && <span className="muted small">Your role can view this curriculum but not change it.</span>}
              {(showDraftAll || showApproveAll) && (
                <div className="actions">
                  {showDraftAll && (
                    <button className="button secondary small" type="button" disabled={!toDraft.length && !bulk.run} onClick={() => setDraftingAll(true)}>
                      <Sparkles size={15} aria-hidden="true" />
                      {bulk.running
                        ? `Drafting ${Math.min(bulk.run!.outcomes.filter((item) => item !== "waiting").length, bulk.run!.targets.length)} of ${bulk.run!.targets.length}…`
                        : `Draft all sessions${toDraft.length ? ` (${toDraft.length})` : ""}`}
                    </button>
                  )}
                  {showApproveAll && (
                    <button className="button small" type="button" disabled={!toApprove.length || bulk.running} onClick={() => setApprovingAll(true)}>
                      <CheckCheck size={15} aria-hidden="true" />
                      Approve all sessions{toApprove.length ? ` (${toApprove.length})` : ""}
                    </button>
                  )}
                  {canPlan && readyToSchedule > 0 && (
                    <Link className="button secondary small" href={`/curriculum/${curriculum.id}/schedule`}>
                      <CalendarDays size={15} aria-hidden="true" />Plan on the calendar
                    </Link>
                  )}
                </div>
              )}
            </div>
            {outlineCount > 0 && (
              <p className="muted small" aria-live="polite">
                {outlineCount - emptyOutlines(curriculum.blocks).length} of {outlineCount} outlines have a session
                {" · "}{toApprove.length} waiting for approval · {readyToSchedule} ready to schedule · {onCalendar} on the calendar
                {showDraftAll && !toDraft.length && !bulk.running && ". Every outline has a session, so there is nothing to draft"}
                {showApproveAll && !toApprove.length && ". No draft sessions to approve"}.
              </p>
            )}
            {approvedCount > 0 && (
              <p className="notice info" role="status">
                {sessionCount(approvedCount)} approved.{" "}
                {canPlan ? <Link href={`/curriculum/${curriculum.id}/schedule`}>Plan them on the calendar</Link> : status === "DRAFT" ? "Approve the curriculum to schedule them." : ""}
              </p>
            )}
            {canDraft && !capabilities.gemini && (
              <p className="notice warning">The AI assistant is not configured on this server, so sessions cannot be drafted from outlines. Link existing sessions instead.</p>
            )}
            {trainings.error ? <ActionError error={trainings.error} /> : null}
            {curriculum.blocks.length === 0 ? (
              <div className="empty">
                <h3>No blocks yet</h3>
                <p>{canChange ? "Use Edit to add the first block: its dates, development focus and planned sessions." : "Blocks appear here once a coach adds them."}</p>
              </div>
            ) : (
              <ol className="block-timeline">
                {curriculum.blocks.map((block) => (
                  <BlockCard
                    key={block.id}
                    block={block}
                    curriculum={curriculum}
                    current={daysBetween(block.start_date, today) >= 0 && daysBetween(today, block.end_date) >= 0}
                    timezone={timezone}
                    teamName={team?.name ?? ""}
                    canChange={canChange}
                    canDraft={canDraft && capabilities.gemini && !bulk.running}
                    trainings={trainings.data?.items ?? null}
                    linkedIds={linkedIds}
                    drafts={drafts}
                    onDraft={(target, index) => { setDraftNotes(""); setDraftTarget({ block: target, index }); }}
                    onLink={link}
                    onUnlink={unlink}
                  />
                ))}
              </ol>
            )}
          </section>

          {sessions.length > 0 && (
            <section className="stack" aria-labelledby="sessions-heading">
              <h2 id="sessions-heading">Linked sessions</h2>
              <div className="table-wrap">
                <table>
                  <thead><tr><th scope="col">Session</th><th scope="col">Block</th><th scope="col">Status</th><th scope="col">Load</th><th scope="col">On the calendar</th></tr></thead>
                  <tbody>
                    {sessions.map(({ block, session }) => (
                      <tr key={session.id}>
                        <td><Link href={`/training/${session.id}`}>{session.title}</Link><div className="muted small">{session.duration_minutes} min</div></td>
                        <td className="small">{block.sequence}. {block.title}</td>
                        <td><StatusBadge status={session.status} /></td>
                        <td><LoadBadge load={session.training_load} /></td>
                        <td className="small">{session.scheduled_at ? formatInstant(session.scheduled_at, timezone) : <span className="muted">Not scheduled</span>}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
          )}
        </>
      )}

      <Modal
        title={targetOutline ? `Draft “${targetOutline.title}”` : "Draft a session"}
        description="The assistant drafts one full session for this outline from the team's data and the knowledge library. It is saved as a draft for you to review and approve on the Training page."
        open={!!draftTarget}
        onOpenChange={(value) => { if (!value) setDraftTarget(null); }}
      >
        {draftTarget && targetOutline && (
          <div className="form-stack">
            <div className="source">
              <h4>Block {draftTarget.block.sequence}: {draftTarget.block.title}</h4>
              {targetOutline.objective && <p className="small">{targetOutline.objective}</p>}
              <LoadBadge load={targetOutline.training_load} />
            </div>
            {targetState?.result ? (
              <>
                <p className="notice info" role="status">
                  Drafted “{targetState.result.training.title}” ({targetState.result.training.duration_minutes} min, {targetState.result.training.player_count} players).
                </p>
                <Warnings title="Check before approving" items={targetState.result.warnings} />
                <div className="actions">
                  <Link className="button" href={`/training/${targetState.result.training.id}`}>Open the drafted session</Link>
                  <button className="button secondary" type="button" onClick={() => setDraftTarget(null)}>Back to the curriculum</button>
                </div>
              </>
            ) : (
              <form
                className="form-stack"
                onSubmit={(event) => {
                  event.preventDefault();
                  if (draftNotes.trim().length > 1000) return;
                  void draft(draftTarget.block, draftTarget.index, draftNotes.trim());
                }}
              >
                <div className="field">
                  <label htmlFor={notesId}>Notes for the assistant</label>
                  <textarea id={notesId} rows={3} value={draftNotes} disabled={targetState?.pending} aria-describedby={`${notesId}-hint`}
                    aria-invalid={draftNotes.trim().length > 1000} onChange={(event) => setDraftNotes(event.target.value)} />
                  <p className={draftNotes.trim().length > 1000 ? "field-error" : "field-hint"} id={`${notesId}-hint`}>
                    {draftNotes.trim().length > 1000 ? "Keep the notes under 1000 characters." : "Optional. For example: keep the groups small, only half the pitch is available."}
                  </p>
                </div>
                {targetState?.pending && (
                  <Progress>Drafting the session… this can take a few minutes. You can close this dialog; the outline shows the result.</Progress>
                )}
                <AIError error={targetState?.error} onReload={refresh} fallback="Link an existing session to this outline instead." />
                <div className="actions">
                  <button className="button" type="submit" disabled={targetState?.pending}>{targetState?.pending ? "Drafting…" : "Draft session"}</button>
                </div>
              </form>
            )}
          </div>
        )}
      </Modal>

      {showDraftAll && (
        <DraftAllDialog
          open={draftingAll}
          onOpenChange={(value) => {
            setDraftingAll(value);
            if (!value && !bulk.running) bulk.clear();
          }}
          targets={toDraft}
          run={bulk.run}
          running={bulk.running}
          onStart={(notes) => { void bulk.start(toDraft, notes); }}
          onStop={bulk.requestStop}
          onReload={refresh}
        />
      )}
      {showApproveAll && path && (
        <ApproveAllDialog
          open={approvingAll}
          onOpenChange={setApprovingAll}
          curriculumPath={path}
          items={toApprove}
          onReload={refresh}
          onApproved={(approved) => {
            refresh();
            setApprovingAll(false);
            // Approved sessions are ready to schedule: go straight to placing them on the calendar.
            if (canPlan) router.push(`/curriculum/${curriculum.id}/schedule?approved=${approved.length}`);
            else setApprovedCount(approved.length);
          }}
        />
      )}

      <Modal
        title="Mark this curriculum completed?"
        description="The curriculum becomes read-only history. Its sessions stay in the training library and on the calendar."
        open={completing}
        onOpenChange={(value) => { complete.reset(); setCompleting(value); }}
      >
        <div className="actions">
          <button
            className="button"
            type="button"
            disabled={complete.isPending}
            onClick={() => complete.mutate(curriculum.version, { onSuccess: () => setCompleting(false) })}
          >
            {complete.isPending ? "Saving…" : "Mark completed"}
          </button>
          <button className="button secondary" type="button" onClick={() => setCompleting(false)}>Keep it active</button>
        </div>
        <ActionError error={complete.error} onReload={refresh} />
      </Modal>
    </>
  );
}
