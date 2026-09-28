"use client";

import Link from "next/link";
import { useEffect, useId, useRef, useState } from "react";
import { api, errorMessage } from "../../lib/api";
import type { Training } from "../../lib/types";
import {
  hasStatus, sessionCount, type Block, type LinkedSession, type OutlineTarget, type SessionDraft,
} from "../../lib/curriculum";
import { Modal } from "../ui";
import { AIError, ActionError, LoadBadge, Progress } from "./common";
import type { DraftState } from "./block-card";

/* Approving every draft session at once ----------------------------------------- */

export type ReviewedSession = { block: Block; session: LinkedSession };

/** Approves the sessions at the versions on screen, all or nothing. No model is called. */
export function approveSessions(curriculumPath: string, items: ReviewedSession[]) {
  return api<{ items: Training[] }>(`${curriculumPath}/sessions/approve`, {
    method: "POST",
    body: { sessions: items.map(({ session }) => ({ id: session.id, version: session.version })) },
  });
}

export function ApproveAllDialog({ open, onOpenChange, curriculumPath, items, onApproved, onReload }: {
  open: boolean; onOpenChange: (open: boolean) => void; curriculumPath: string; items: ReviewedSession[];
  onApproved: (approved: Training[]) => void; onReload: () => void;
}) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);

  async function submit() {
    setPending(true);
    setError(null);
    try {
      const result = await approveSessions(curriculumPath, items);
      onApproved(result.items);
    } catch (failure) {
      setError(failure);
    } finally {
      setPending(false);
    }
  }

  return (
    <Modal
      title={`Approve ${sessionCount(items.length)}?`}
      description="Each session is approved exactly as it is now and becomes ready to schedule. Open any of them first if you want to review or change it."
      open={open}
      onOpenChange={(value) => { if (pending) return; setError(null); onOpenChange(value); }}
    >
      <ol className="bulk-list">
        {items.map(({ block, session }) => (
          <li key={session.id}>
            <div className="bulk-item-main">
              <Link href={`/training/${session.id}`}>{session.title}</Link>
              <span className="muted small">Block {block.sequence}: {block.title} · {session.duration_minutes} min</span>
            </div>
            <LoadBadge load={session.training_load} />
          </li>
        ))}
      </ol>
      <p className="muted small">If any of them changed since this page loaded, nothing is approved and you can reload the list.</p>
      <ActionError error={error} onReload={() => { setError(null); onReload(); }} reloadLabel="Reload the sessions" />
      <div className="actions">
        <button className="button" type="button" disabled={pending || !items.length} onClick={submit}>
          {pending ? "Approving…" : `Approve ${sessionCount(items.length)}`}
        </button>
        <button className="button secondary" type="button" disabled={pending} onClick={() => onOpenChange(false)}>Cancel</button>
      </div>
    </Modal>
  );
}

/* Drafting every empty outline with the assistant -------------------------------- */

export type DraftOutcome = "waiting" | "drafting" | "drafted" | "skipped" | "failed";
export type DraftRun = {
  targets: OutlineTarget[];
  outcomes: DraftOutcome[];
  state: "running" | "stopping" | "done" | "stopped" | "failed";
  error: unknown;
};

export const outlineKey = (target: Pick<OutlineTarget, "block" | "index">) => `${target.block.id}:${target.index}`;

/**
 * Drafts outlines one after another. Every draft is its own model request against the Gemini
 * quota, so the run stops at the first failure (a spent quota would fail every later draft too),
 * and it never starts another draft once the coach asks it to stop or leaves the page.
 */
export function useDraftAll(curriculumPath: string | null, onOutline: (key: string, state: DraftState) => void, onDrafted: () => void) {
  const [run, setRun] = useState<DraftRun | null>(null);
  const stop = useRef(false);
  useEffect(() => () => { stop.current = true; }, []);

  const mark = (position: number, outcome: DraftOutcome, patch: Partial<DraftRun> = {}) =>
    setRun((current) => current && { ...current, ...patch, outcomes: current.outcomes.map((item, index) => (index === position ? outcome : item)) });

  async function start(targets: OutlineTarget[], notes: string) {
    if (!curriculumPath || !targets.length) return;
    stop.current = false;
    setRun({ targets, outcomes: targets.map(() => "waiting"), state: "running", error: null });
    for (let position = 0; position < targets.length; position++) {
      if (stop.current) {
        setRun((current) => current && { ...current, state: "stopped" });
        return;
      }
      const { block, index } = targets[position];
      const key = outlineKey(targets[position]);
      mark(position, "drafting");
      onOutline(key, { pending: true });
      try {
        const result = await api<SessionDraft>(`${curriculumPath}/blocks/${block.id}/outlines/${index}/draft`, { method: "POST", body: { notes } });
        mark(position, "drafted");
        onOutline(key, { pending: false, result });
        onDrafted();
      } catch (failure) {
        // Someone filled the outline meanwhile. The server checks that before asking the model,
        // so nothing was spent: move on to the next outline.
        if (hasStatus(failure, 409) && /already has a session/i.test(errorMessage(failure))) {
          mark(position, "skipped");
          onOutline(key, { pending: false });
          onDrafted();
          continue;
        }
        mark(position, "failed", { state: "failed", error: failure });
        onOutline(key, { pending: false, error: failure });
        return;
      }
    }
    setRun((current) => current && { ...current, state: current.state === "stopping" ? "stopped" : "done" });
  }

  function requestStop() {
    stop.current = true;
    setRun((current) => (current?.state === "running" ? { ...current, state: "stopping" } : current));
  }

  return { run, start, requestStop, clear: () => setRun(null), running: run?.state === "running" || run?.state === "stopping" };
}

const outcomeLabels: Record<DraftOutcome, string> = {
  waiting: "Waiting", drafting: "Drafting…", drafted: "Drafted", skipped: "Already filled", failed: "Failed",
};

export function DraftAllDialog({ open, onOpenChange, targets, run, running, onStart, onStop, onReload }: {
  open: boolean; onOpenChange: (open: boolean) => void; targets: OutlineTarget[]; run: DraftRun | null; running: boolean;
  onStart: (notes: string) => void; onStop: () => void; onReload: () => void;
}) {
  const id = useId();
  const [notes, setNotes] = useState("");
  const tooLong = notes.trim().length > 1000;
  const count = targets.length;

  if (!run) {
    return (
      <Modal
        title={`Draft ${sessionCount(count)} with the assistant?`}
        description="The assistant drafts one session for every outline that has none yet, one after another, from the team's data and the knowledge library. Every draft is saved for you to review and approve."
        open={open}
        onOpenChange={onOpenChange}
      >
        <form
          className="form-stack"
          onSubmit={(event) => {
            event.preventDefault();
            if (!tooLong && count) onStart(notes.trim());
          }}
        >
          <p className="notice warning">
            Each draft asks Gemini for a plan (a second time if the first one fails validation), so {sessionCount(count)} use about{" "}
            {count === 1 ? "1 or 2" : `${count} to ${count * 2}`} of your daily Gemini requests. Drafting stops at the first error, so a used-up
            quota does not waste more requests; the outlines not reached stay empty.
          </p>
          <ol className="bulk-list">
            {targets.map((target) => (
              <li key={outlineKey(target)}>
                <div className="bulk-item-main">
                  <strong>{target.outline.title}</strong>
                  <span className="muted small">Block {target.block.sequence}: {target.block.title}</span>
                </div>
                <LoadBadge load={target.outline.training_load} />
              </li>
            ))}
          </ol>
          <div className="field">
            <label htmlFor={`${id}-notes`}>Notes for the assistant</label>
            <textarea id={`${id}-notes`} rows={3} value={notes} aria-invalid={tooLong} aria-describedby={`${id}-notes-hint`}
              onChange={(event) => setNotes(event.target.value)} />
            <p className={tooLong ? "field-error" : "field-hint"} id={`${id}-notes-hint`}>
              {tooLong ? "Keep the notes under 1000 characters." : "Optional, and sent with every session. For example: only half the pitch is available."}
            </p>
          </div>
          <div className="actions">
            <button className="button" type="submit" disabled={!count || tooLong}>Draft {sessionCount(count)}</button>
            <button className="button secondary" type="button" onClick={() => onOpenChange(false)}>Cancel</button>
          </div>
        </form>
      </Modal>
    );
  }

  const total = run.targets.length;
  const drafted = run.outcomes.filter((item) => item === "drafted").length;
  const finished = run.outcomes.filter((item) => item === "drafted" || item === "skipped" || item === "failed").length;
  const current = run.outcomes.indexOf("drafting");
  const summary = {
    running: current >= 0 ? `Drafting ${current + 1} of ${total}: “${run.targets[current].outline.title}”…` : "Starting…",
    stopping: "Stopping after the session being drafted…",
    done: `Done: ${sessionCount(drafted)} drafted. Review them in the block timeline, then approve them.`,
    stopped: `Stopped: ${sessionCount(drafted)} drafted. The outlines not reached are still empty.`,
    failed: `Stopped at an error: ${sessionCount(drafted)} drafted. The outlines not reached are still empty.`,
  }[run.state];

  return (
    <Modal
      title={running ? "Drafting sessions…" : "Drafting finished"}
      description={running
        ? "You can close this dialog; drafting continues on this page and each outline shows its result. Leaving the page stops it after the current session."
        : "Each drafted session is saved as a draft and linked to its outline. Nothing is approved or scheduled yet."}
      open={open}
      onOpenChange={onOpenChange}
    >
      <progress className="bulk-progress" max={total} value={finished} aria-label="Drafting progress" />
      {running ? <Progress>{summary}</Progress> : <p className={`notice ${run.state === "done" ? "info" : "warning"}`} role="status">{summary}</p>}
      {run.state === "failed" && <AIError error={run.error} onReload={onReload} fallback="Try again later, or link existing sessions to the outlines." />}
      <ol className="bulk-list">
        {run.targets.map((target, position) => {
          const outcome = run.outcomes[position];
          return (
            <li key={outlineKey(target)} className={`bulk-${outcome}`}>
              <div className="bulk-item-main">
                <strong>{target.outline.title}</strong>
                <span className="muted small">Block {target.block.sequence}: {target.block.title}</span>
              </div>
              <span className="badge">{outcome === "waiting" && !running ? "Not drafted" : outcomeLabels[outcome]}</span>
            </li>
          );
        })}
      </ol>
      <div className="actions">
        {running ? (
          <button className="button secondary" type="button" disabled={run.state === "stopping"} onClick={onStop}>
            {run.state === "stopping" ? "Stopping…" : "Stop after this session"}
          </button>
        ) : (
          <button className="button" type="button" onClick={() => onOpenChange(false)}>Close</button>
        )}
      </div>
    </Modal>
  );
}
