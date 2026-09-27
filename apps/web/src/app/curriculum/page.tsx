"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useState } from "react";
import { api, orgPath, queryString, useAction, useResource } from "../../lib/api";
import type { Items } from "../../lib/types";
import {
  curriculumStatuses, formatRange, isDate, lengthOptions, limits, nextMonday, originLabel, permissionsFor, statusLabel, todayIn,
  trainingDayCount, weeksLabel, type Curriculum, type CurriculumDetail, type GeneratedCurriculum,
} from "../../lib/curriculum";
import { useWorkspace } from "../../components/session";
import { RequireTeam } from "../../components/shell";
import { Empty, Loading, Modal, PageHeading } from "../../components/ui";
import { AIError, ActionError, Progress, StatusBadge, Warnings } from "../../components/curriculum/common";
import { GenerateForm, focusFits, type GenerateBody } from "../../components/curriculum/generate-form";
import { linkCurriculum, type AnswerRef } from "../../components/chat/curriculum-draft";
import { CreateForm, type CreateBody } from "../../components/curriculum/create-form";
import "./curriculum.css";

type Defaults = { start_date: string; sessions_per_week: number; length?: string; focus?: string; notes?: string };
type Prefill = Partial<Defaults> & { answer?: AnswerRef };

const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/**
 * The AI coach links here with ?generate=1, a suggestion and the answer that made it; values that
 * do not fit the form are ignored.
 */
function generatePrefill(params: URLSearchParams): Prefill | null {
  if (params.get("generate") !== "1") return null;
  const prefill: Prefill = {};
  const length = params.get("length") ?? "";
  if (lengthOptions.some((option) => option.value === length)) prefill.length = length;
  const start = params.get("start_date") ?? "";
  if (isDate(start)) prefill.start_date = start;
  const perWeek = Number(params.get("sessions_per_week") ?? "");
  if (Number.isInteger(perWeek) && perWeek >= 1 && perWeek <= 7) prefill.sessions_per_week = perWeek;
  const focus = (params.get("focus") ?? "").trim().slice(0, 500);
  if (focusFits(focus)) prefill.focus = focus;
  const notes = (params.get("notes") ?? "").trim().slice(0, limits.notes);
  if (notes) prefill.notes = notes;
  const conversationId = params.get("conversation") ?? "", messageId = params.get("message") ?? "";
  if (uuid.test(conversationId) && uuid.test(messageId)) prefill.answer = { conversationId, messageId };
  return prefill;
}

export default function CurriculumPage() {
  const router = useRouter();
  const { organizationId, teamId, team, organization, capabilities } = useWorkspace();
  const timezone = organization?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone;
  const can = permissionsFor(organization?.role);
  const [status, setStatus] = useState("");
  const [dialog, setDialog] = useState<"generate" | "create" | null>(null);
  const [defaults, setDefaults] = useState<Defaults>({ start_date: "", sessions_per_week: 2 });
  const [generated, setGenerated] = useState<GeneratedCurriculum | null>(null);
  // The AI coach answer that a draft from the prefilled dialog is linked back to, and whether that failed.
  const [answer, setAnswer] = useState<AnswerRef | null>(null);
  const [linkFailed, setLinkFailed] = useState(false);
  const canGenerate = can.write && can.ai;
  const params = useSearchParams();
  const [prefill] = useState(() => generatePrefill(params));
  const [openedAt] = useState(() => Date.now());
  const [prefilled, setPrefilled] = useState(false);

  const list = useResource<Items<Curriculum>>(
    organizationId && teamId ? orgPath(organizationId, `/curricula${queryString({ team_id: teamId, status })}`) : null);
  const generate = useAction(async (body: GenerateBody & { team_id: string }) =>
    api<GeneratedCurriculum>(orgPath(organizationId, "/curricula/generate"), { method: "POST", body }));
  const create = useAction(async (body: CreateBody) =>
    api<CurriculumDetail>(orgPath(organizationId, "/curricula"), { method: "POST", body: { team_id: teamId, ...body } }));

  // Plans usually start on the coming Monday of the academy's own calendar.
  const teamDefaults = (now: number): Defaults => ({
    start_date: nextMonday(todayIn(timezone, now)), sessions_per_week: trainingDayCount(team?.training_days ?? []),
  });
  function openDialog(kind: "generate" | "create") {
    setDefaults(teamDefaults(Date.now()));
    setAnswer(null);
    if (kind === "create") create.reset();
    else if (!generate.isPending) generate.reset();
    setDialog(kind);
  }
  // Opened once the team is known, from the link's values over the team's defaults.
  if (prefill && !prefilled && teamId && canGenerate) {
    setPrefilled(true);
    const { answer: from, start_date: start, ...values } = prefill;
    // An older answer's start date that has passed gives way to the coming Monday.
    const current = start && start >= todayIn(timezone, openedAt) ? { start_date: start } : {};
    setDefaults({ ...teamDefaults(openedAt), ...values, ...current });
    setAnswer(from ?? null);
    setDialog("generate");
  }
  const items = list.data?.items ?? [];

  return (
    <>
      <PageHeading
        title="Curriculum"
        description={team
          ? `Multi-week development plans for ${team.name}. A draft becomes the team's plan once a head coach approves it; then its sessions can be scheduled.`
          : "Multi-week development plans for the active team."}
        actions={can.write ? (
          <>
            {canGenerate && (
              <button className="button" type="button" onClick={() => openDialog("generate")} disabled={!teamId}>
                {generate.isPending ? "Drafting with AI…" : "Generate with AI"}
              </button>
            )}
            <button className="button secondary" type="button" onClick={() => openDialog("create")} disabled={!teamId}>Create manually</button>
          </>
        ) : undefined}
      />
      <RequireTeam>
        {generate.isPending && dialog !== "generate" && (
          <Progress>Drafting a curriculum from your team data and the knowledge library… This can take up to four minutes; it appears below when it is ready.</Progress>
        )}
        {generate.error && dialog !== "generate" ? <AIError error={generate.error} fallback="You can still create a curriculum manually." /> : null}
        {generated && (
          <section className="card stack curriculum-result" aria-live="polite">
            <div className="between">
              <div>
                <h2>Draft ready: {generated.title}</h2>
                <p className="muted small">
                  {formatRange(generated.start_date, generated.end_date)} · {generated.blocks.length} blocks · {generated.citations.length} cited
                  {generated.citations.length === 1 ? " source" : " sources"}. Review every block and edit what does not fit your players before approving it.
                </p>
              </div>
              <div className="actions">
                <Link className="button" href={`/curriculum/${generated.id}`}>Review the draft</Link>
                <button className="button secondary" type="button" onClick={() => setGenerated(null)}>Dismiss</button>
              </div>
            </div>
            {linkFailed && (
              <p className="muted small">It could not be attached to the AI coach answer it was drafted from, so that answer still offers a draft.</p>
            )}
            <Warnings title="Notes from drafting" items={generated.warnings} />
          </section>
        )}

        <section className="card">
          <div className="form-grid">
            <div className="field">
              <label htmlFor="curriculum-status">Status</label>
              <select id="curriculum-status" value={status} onChange={(event) => setStatus(event.target.value)}>
                <option value="">All statuses</option>
                {curriculumStatuses.map((item) => <option key={item} value={item}>{statusLabel(item)}</option>)}
              </select>
            </div>
          </div>
        </section>

        {list.isLoading && <Loading label="Loading curricula…" />}
        <ActionError error={list.error} />
        {list.data && (items.length === 0 ? (
          <Empty title={status ? `No ${statusLabel(status).toLowerCase()} curricula` : "No curriculum for this team yet"}>
            <p>
              {status
                ? "Choose another status to see the rest."
                : can.write
                  ? canGenerate
                    ? "Generate a draft with AI from this team's data and your knowledge library, or create one manually and fill in the weeks yourself."
                    : "Create one manually and fill in each week's focus and sessions."
                  : "A coach creates the curriculum; your role can view it once it exists."}
            </p>
          </Empty>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr><th scope="col">Curriculum</th><th scope="col">Dates</th><th scope="col">Status</th><th scope="col">Created by</th><th scope="col">Blocks</th><th scope="col">Sessions</th></tr>
              </thead>
              <tbody>
                {items.map((item) => (
                  <tr key={item.id}>
                    <td>
                      <Link href={`/curriculum/${item.id}`}>{item.title}</Link>
                      {item.focus && <div className="muted small">{item.focus}</div>}
                    </td>
                    <td className="small">{formatRange(item.start_date, item.end_date)}<div className="muted">{weeksLabel(item.start_date, item.end_date)}</div></td>
                    <td><StatusBadge status={item.status} /></td>
                    <td className="small">{originLabel(item.origin)}</td>
                    <td className="small">{item.block_count}</td>
                    <td className="small">{item.session_count}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ))}
        {list.data && items.length >= 100 && <p className="muted small">Showing the first 100 curricula. Filter by status to narrow the list.</p>}
      </RequireTeam>

      <Modal
        title="Generate a curriculum with AI"
        description={`The assistant reads ${team?.name ?? "the team"}'s profile, squad, recent training, results, fixtures and your knowledge library, then drafts the blocks. You review and approve it; nothing is scheduled automatically.`}
        open={dialog === "generate"}
        onOpenChange={(value) => setDialog(value ? "generate" : null)}
      >
        <GenerateForm
          initial={defaults}
          pending={generate.isPending}
          error={generate.error}
          gemini={capabilities.gemini}
          onSubmit={(body) => {
            setGenerated(null);
            setLinkFailed(false);
            generate.mutate({ ...body, team_id: teamId }, {
              onSuccess: (result) => {
                setGenerated(result);
                setDialog((current) => current === "generate" ? null : current);
                // The answer then shows this draft instead of offering another one.
                if (answer) {
                  linkCurriculum(organizationId, answer, result.id).then(() => setAnswer(null), () => setLinkFailed(true));
                }
              },
            });
          }}
        />
      </Modal>

      <Modal
        title="Create a curriculum"
        description="Saved as a draft. Add each block's focus, session outlines and success indicators on the next page."
        open={dialog === "create"}
        onOpenChange={(value) => setDialog(value ? "create" : null)}
      >
        <CreateForm
          initial={defaults}
          pending={create.isPending}
          error={create.error}
          onSubmit={(body) => create.mutate(body, { onSuccess: (detail) => router.push(`/curriculum/${detail.id}`) })}
        />
      </Modal>
    </>
  );
}
