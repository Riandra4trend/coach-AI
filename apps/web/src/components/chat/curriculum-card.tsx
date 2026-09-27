"use client";

import Link from "next/link";
import { Route } from "lucide-react";
import { formatDay } from "../../lib/curriculum";
import type { CurriculumSuggestion } from "../../lib/types";
import { AIError, Progress } from "../curriculum/common";
import { curriculumHref, lengthPhrase, type AnswerRef, type DraftState } from "./curriculum-draft";
import styles from "./chat.module.css";

/**
 * The multi-week plan an answer proposed. The page drafts it automatically when the answer
 * arrives; an answer from history offers the same draft, or links to the curriculum it produced.
 */
export function CurriculumCard({ suggestion, suggestedStart, answer, curriculumId, draft, answering, saved, canDraft, aiReady, teamDefault, onDraft }: {
  suggestion: CurriculumSuggestion;
  /** The start date the answer suggested, when it has passed and `suggestion` starts later instead. */
  suggestedStart?: string;
  /** The stored answer, so a draft made from the Curriculum page is linked back to it. */
  answer?: AnswerRef;
  /** The curriculum already linked to this answer, from its metadata. */
  curriculumId?: string;
  draft?: DraftState;
  /** The answer is still streaming. */
  answering: boolean;
  /** The answer is stored, so a draft can be linked to it. */
  saved: boolean;
  /** The coach's role may write and use AI (the curriculum page's rule). */
  canDraft: boolean;
  aiReady: boolean;
  teamDefault: number;
  onDraft: () => void;
}) {
  const readyId = curriculumId || (draft?.status === "ready" ? draft.curriculumId : "");
  const settings = curriculumHref(suggestion, answer);
  const movedFrom = suggestedStart && suggestedStart !== suggestion.start_date ? suggestedStart : "";
  const perWeek = suggestion.sessions_per_week > 0
    ? String(suggestion.sessions_per_week)
    : `${teamDefault} (training days)`;

  let body;
  if (readyId) {
    body = (
      <>
        <div className={styles.planActions}>
          <Link className="button small" href={`/curriculum/${encodeURIComponent(readyId)}`}>Open the drafted curriculum</Link>
        </div>
        <p className={styles.planNote}>
          It is a <strong>draft</strong>: review it, approve it, then schedule its sessions on
          its <Link href={`/curriculum/${encodeURIComponent(readyId)}/schedule`}>Schedule page</Link>.
        </p>
        {draft?.status === "ready" && draft.warnings.length > 0 && (
          <div className={styles.planWarnings}>
            <strong>Notes from drafting</strong>
            <ul>{draft.warnings.map((warning, index) => <li key={`${index}-${warning}`}>{warning}</li>)}</ul>
          </div>
        )}
        {draft?.status === "ready" && draft.linkError != null && (
          <p className="muted small">
            The draft is saved, but it could not be attached to this answer; after a reload find it on
            the <Link href="/curriculum">Curriculum page</Link>.
          </p>
        )}
      </>
    );
  } else if (draft?.status === "pending") {
    body = (
      <Progress>
        <span className={styles.spinner} aria-hidden="true" />
        Drafting {lengthPhrase(suggestion)} curriculum from this analysis… This can take up to four minutes; keep this page open.
      </Progress>
    );
  } else if (answering) {
    body = canDraft && aiReady ? <p className={styles.planNote}>The draft starts as soon as this answer is complete.</p> : null;
  } else if (!canDraft) {
    body = (
      <p className={styles.planNote}>
        Your role cannot draft curricula; a coach can draft this plan from
        the <Link href="/curriculum">Curriculum page</Link>.
      </p>
    );
  } else {
    body = (
      <>
        {draft?.status === "failed" && (
          <AIError error={draft.error} fallback="You can still draft the curriculum from the Curriculum page." />
        )}
        {!saved && <p className={styles.planNote}>This answer was not saved, so a draft cannot be linked to it. Draft it from the Curriculum page instead.</p>}
        {!aiReady && <p className={styles.planNote}>The AI assistant is not configured on this server, so the draft cannot be generated here.</p>}
        <div className={styles.planActions}>
          {saved && aiReady && (
            <button className="button small" type="button" onClick={onDraft}>
              {draft?.status === "failed" ? "Try again" : "Generate draft"}
            </button>
          )}
          <Link className="button secondary small" href={settings}>Adjust settings</Link>
          {draft?.status === "failed" && <Link className="small" href="/curriculum">Open the Curriculum page</Link>}
        </div>
      </>
    );
  }

  return (
    <section className={`${styles.plan}${readyId ? ` ${styles.planReady}` : ""}`} aria-label="Multi-week plan">
      <div className={styles.planHead}>
        <span className={styles.planIcon} aria-hidden="true"><Route size={16} /></span>
        <div className={styles.planHeading}>
          <h3>{readyId ? "Curriculum drafted" : "Multi-week plan"}</h3>
          <p className="muted small">
            {readyId ? "Drafted from this analysis." : "A plan this long is drafted as a curriculum rather than written out in chat."}
          </p>
        </div>
      </div>
      <dl className={styles.planFacts}>
        <div><dt>Length</dt><dd>{suggestion.label}</dd></div>
        <div>
          <dt>Starts</dt>
          <dd>
            {formatDay(suggestion.start_date)}
            {movedFrom && <span className="muted small"> (the suggested {formatDay(movedFrom)} has passed)</span>}
          </dd>
        </div>
        <div><dt>Sessions a week</dt><dd>{perWeek}</dd></div>
        <div className={styles.planFocus}><dt>Focus</dt><dd>{suggestion.focus}</dd></div>
      </dl>
      {suggestion.notes && !readyId && (
        <details className={styles.planNotes}>
          <summary>Notes for the planner</summary>
          <p>{suggestion.notes}</p>
        </details>
      )}
      {body}
    </section>
  );
}
