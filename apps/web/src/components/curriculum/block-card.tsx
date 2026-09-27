"use client";

import Link from "next/link";
import { useId, useState } from "react";
import type { Training } from "../../lib/types";
import {
  blockPrompt, focusAreas, formatInstant, formatRange, weeksLabel,
  type Block, type CurriculumDetail, type LinkedSession, type SessionDraft,
} from "../../lib/curriculum";
import { AIError, ActionError, LoadBadge, Progress, StatusBadge, Warnings } from "./common";

export type DraftState = { pending: boolean; error?: unknown; result?: SessionDraft };

// A cancelled or archived session no longer fills its outline; the server lets a new one take its place.
export const live = (session: LinkedSession) => session.status !== "CANCELLED" && session.status !== "ARCHIVED";

function SessionLink({ session, timezone, canUnlink, onUnlink, note }: {
  session: LinkedSession; timezone: string; canUnlink: boolean; onUnlink: (session: LinkedSession) => Promise<void>; note?: string;
}) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);
  return (
    <div className="linked-session">
      <div className="row">
        <Link href={`/training/${session.id}`}>{session.title}</Link>
        <StatusBadge status={session.status} />
      </div>
      <p className="muted small">
        {session.duration_minutes} min · {session.training_load.toLowerCase()} load
        {session.scheduled_at ? ` · ${formatInstant(session.scheduled_at, timezone)}` : session.status === "APPROVED" ? " · not on the calendar yet" : ""}
        {note && ` · ${note}`}
      </p>
      {canUnlink && session.status !== "COMPLETED" && (
        <button
          className="button secondary small"
          type="button"
          disabled={pending}
          onClick={async () => {
            setPending(true);
            setError(null);
            try { await onUnlink(session); } catch (failure) { setError(failure); setPending(false); }
          }}
        >
          {pending ? "Unlinking…" : "Unlink"}
        </button>
      )}
      <ActionError error={error} />
    </div>
  );
}

function LinkForm({ block, trainings, linkedIds, onLink }: {
  block: Block; trainings: Training[]; linkedIds: Set<string>;
  onLink: (block: Block, trainingId: string, outlineIndex: number | null) => Promise<void>;
}) {
  const id = useId();
  const [trainingId, setTrainingId] = useState("");
  const [outline, setOutline] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const available = trainings.filter((item) => item.status !== "CANCELLED" && item.status !== "ARCHIVED" && !linkedIds.has(item.id));
  const taken = new Set(block.sessions.filter(live).map((session) => session.outline_index).filter((index) => index !== null));
  return (
    <details className="link-session">
      <summary>Link an existing session</summary>
      {available.length === 0 ? (
        <p className="muted small">
          Every usable session for this team is already linked. <Link href="/training">Create one in the training library</Link>, or draft one from an outline.
        </p>
      ) : (
        <form
          className="form-stack"
          onSubmit={async (event) => {
            event.preventDefault();
            if (!trainingId) { setError(new Error("Choose a training session to link.")); return; }
            setPending(true);
            setError(null);
            try {
              await onLink(block, trainingId, outline === "" ? null : Number(outline));
              setTrainingId("");
              setOutline("");
            } catch (failure) { setError(failure); } finally { setPending(false); }
          }}
        >
          <div className="form-grid">
            <div className="field">
              <label htmlFor={`${id}-training`}>Training session</label>
              <select id={`${id}-training`} value={trainingId} onChange={(event) => setTrainingId(event.target.value)} disabled={pending}>
                <option value="">Select a session</option>
                {available.map((item) => <option key={item.id} value={item.id}>{item.title} ({item.status.toLowerCase()}, {item.duration_minutes} min)</option>)}
              </select>
            </div>
            <div className="field">
              <label htmlFor={`${id}-outline`}>For outline</label>
              <select id={`${id}-outline`} value={outline} onChange={(event) => setOutline(event.target.value)} disabled={pending}>
                <option value="">Not tied to an outline</option>
                {block.session_outlines.map((item, index) => !taken.has(index) && <option key={index} value={index}>{index + 1}. {item.title}</option>)}
              </select>
            </div>
          </div>
          <p className="field-hint">A session can belong to one block in one curriculum.</p>
          <ActionError error={error} />
          <div className="actions"><button className="button secondary small" type="submit" disabled={pending}>{pending ? "Linking…" : "Link session"}</button></div>
        </form>
      )}
    </details>
  );
}

export function BlockCard({ block, curriculum, current, timezone, teamName, canChange, canDraft, trainings, linkedIds, drafts, onDraft, onLink, onUnlink }: {
  block: Block; curriculum: CurriculumDetail; current: boolean; timezone: string; teamName: string;
  canChange: boolean; canDraft: boolean; trainings: Training[] | null; linkedIds: Set<string>;
  drafts: Record<string, DraftState>;
  onDraft: (block: Block, index: number) => void;
  onLink: (block: Block, trainingId: string, outlineIndex: number | null) => Promise<void>;
  onUnlink: (session: LinkedSession) => Promise<void>;
}) {
  const focuses = focusAreas.filter((area) => block[area.key]);
  const byOutline = new Map<number, LinkedSession>();
  for (const session of block.sessions) if (session.outline_index !== null && live(session) && !byOutline.has(session.outline_index)) byOutline.set(session.outline_index, session);
  const loose = block.sessions.filter((session) => session.outline_index === null || byOutline.get(session.outline_index) !== session);
  const headingId = `block-${block.id}`;

  return (
    <li className={`block-card${current ? " current" : ""}`}>
      <header className="block-head">
        <div>
          <p className="block-meta">Block {block.sequence} · {formatRange(block.start_date, block.end_date)} · {weeksLabel(block.start_date, block.end_date)}</p>
          <h3 id={headingId}>{block.title}</h3>
        </div>
        {current && <span className="badge green">Current block</span>}
      </header>

      {focuses.length > 0 ? (
        <dl className="focus-grid">
          {focuses.map((area) => (
            <div key={area.key}><dt>{area.label}</dt><dd>{block[area.key]}</dd></div>
          ))}
        </dl>
      ) : (
        <p className="muted small">No development focus recorded for this block yet.{canChange && " Use Edit to add the technical, tactical, physical, psychological and social focus."}</p>
      )}

      <div className="block-section">
        <h4>Planned sessions</h4>
        {block.session_outlines.length === 0 ? (
          <p className="muted small">No session outlines yet.{canChange && " Add outlines with Edit, or link an existing session below."}</p>
        ) : (
          <ol className="outline-list">
            {block.session_outlines.map((outline, index) => {
              const linked = byOutline.get(index);
              const draft = drafts[`${block.id}:${index}`];
              return (
                <li className="outline-row" key={`${index}-${outline.title}`}>
                  <div className="outline-body">
                    <div className="row"><strong>{outline.title}</strong><LoadBadge load={outline.training_load} /></div>
                    {outline.objective && <p className="small">{outline.objective}</p>}
                  </div>
                  <div className="outline-action">
                    {linked ? (
                      <SessionLink session={linked} timezone={timezone} canUnlink={canChange} onUnlink={onUnlink} />
                    ) : canDraft ? (
                      <button className="button secondary small" type="button" disabled={draft?.pending} onClick={() => onDraft(block, index)}>
                        {draft?.pending ? "Drafting…" : "Draft session"}
                      </button>
                    ) : (
                      <span className="muted small">No session yet</span>
                    )}
                  </div>
                  {draft?.pending && <Progress>Drafting “{outline.title}” from the team data and the knowledge library… this can take a few minutes.</Progress>}
                  {draft?.error ? <div className="outline-note"><AIError error={draft.error} /></div> : null}
                  {draft?.result && (
                    <div className="outline-note">
                      <p className="notice info" role="status">
                        Drafted “{draft.result.training.title}”. <Link href={`/training/${draft.result.training.id}`}>Review and approve it on the Training page</Link>.
                      </p>
                      <Warnings title="Check before approving" items={draft.result.warnings} />
                    </div>
                  )}
                </li>
              );
            })}
          </ol>
        )}
        {loose.length > 0 && (
          <>
            <h4>Other linked sessions</h4>
            <ul className="outline-list">
              {loose.map((session) => (
                <li className="outline-row" key={session.id}>
                  <SessionLink session={session} timezone={timezone} canUnlink={canChange} onUnlink={onUnlink}
                    note={session.outline_index !== null ? `planned for outline ${session.outline_index + 1}` : undefined} />
                </li>
              ))}
            </ul>
          </>
        )}
      </div>

      {(block.assessment || block.success_indicators.length > 0) && (
        <div className="block-section">
          <h4>Checking progress</h4>
          {block.assessment && <p className="small">{block.assessment}</p>}
          {block.success_indicators.length > 0 && (
            <ul className="curriculum-list small">{block.success_indicators.map((item, index) => <li key={`${index}-${item}`}>{item}</li>)}</ul>
          )}
        </div>
      )}

      <div className="block-foot">
        {canChange && trainings && <LinkForm block={block} trainings={trainings} linkedIds={linkedIds} onLink={onLink} />}
        <Link className="small" href={`/coach?prompt=${encodeURIComponent(blockPrompt(curriculum, block, teamName))}`}>Ask the AI coach about this block</Link>
      </div>
    </li>
  );
}
