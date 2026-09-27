"use client";

import { Check } from "lucide-react";
import type { ReactNode } from "react";
import styles from "./chat.module.css";

/** Where a live answer is: the question is being read, the model is working, or a session is being drafted. */
export type AnswerStage = "reading" | "thinking" | "drafting";

/** "get_match_detail" → "match detail". */
export function toolLabel(tool: string): string {
  return tool.replace(/^get_/, "").replace(/_/g, " ");
}

function Step({ done, children }: { done: boolean; children: ReactNode }) {
  return (
    <li className={done ? styles.stepDone : styles.stepCurrent}>
      {done ? <Check size={13} aria-hidden="true" className={styles.stepIcon} /> : <span className={styles.spinner} aria-hidden="true" />}
      <span>{children}</span>
    </li>
  );
}

/**
 * What the assistant is doing, inside the answer bubble. Before the first words arrive it lists the
 * steps so far with the current one spinning; once the answer streams it becomes one line naming
 * the team data that was read, and it stays on the stored answer.
 */
export function AnswerProgress({ stage, tools = [], sourceCount = 0, answering, hasText }: {
  stage?: AnswerStage; tools?: string[]; sourceCount?: number; answering: boolean; hasText: boolean;
}) {
  if (answering && !hasText) {
    const read = stage !== undefined && stage !== "reading";
    return (
      <ol className={styles.steps} role="status" aria-live="polite">
        <Step done={read}>{read ? "Read your question" : "Reading your question…"}</Step>
        {sourceCount > 0 && (
          <Step done>Found {sourceCount} {sourceCount === 1 ? "passage" : "passages"} in the knowledge library</Step>
        )}
        {tools.length > 0 && <Step done>Checked {tools.map(toolLabel).join(", ")}</Step>}
        {read && <Step done={false}>{tools.length ? "Thinking about what the data shows…" : "Checking team data and thinking…"}</Step>}
      </ol>
    );
  }
  if (!tools.length) return null;
  return (
    <p className={styles.dataUsed}>
      <span className={styles.dataUsedLabel}>Checked</span>
      {tools.map((tool) => <span className="badge" key={tool}>{toolLabel(tool)}</span>)}
    </p>
  );
}

/** Shown under a streamed answer while the server drafts the training session it asked for. */
export function DraftingNote() {
  return (
    <p className={styles.drafting} role="status">
      <span className={styles.spinner} aria-hidden="true" />
      Drafting the training session from this answer… this can take a minute.
    </p>
  );
}
