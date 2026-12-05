"use client";

import Link from "next/link";
import type { ReactNode } from "react";
import { errorMessage, errorReference } from "../../lib/api";
import { hasStatus, loadLabel, statusLabel, statusTone } from "../../lib/curriculum";
import { ErrorReference } from "../error-reference";

export function StatusBadge({ status }: { status: string }) {
  return <span className={`badge ${statusTone(status)}`}>{statusLabel(status)}</span>;
}

export function LoadBadge({ load }: { load: string }) {
  if (!load) return null;
  return <span className={`badge load-${load.toLowerCase()}`}>{loadLabel(load)} load</span>;
}

/** An async step in progress, announced to screen readers. */
export function Progress({ children }: { children: ReactNode }) {
  return <p className="notice info" role="status" aria-live="polite">{children}</p>;
}

export function Warnings({ title, items }: { title: string; items: string[] }) {
  if (!items.length) return null;
  return (
    <div className="notice warning" role="status">
      <strong>{title}</strong>
      <ul className="curriculum-list">{items.map((item, index) => <li key={`${index}-${item}`}>{item}</li>)}</ul>
    </div>
  );
}

/** Shows an API failure; a version conflict also offers to reload the latest record. */
export function ActionError({ error, onReload, reloadLabel = "Reload latest version" }: { error: unknown; onReload?: () => void; reloadLabel?: string }) {
  if (!error) return null;
  const forbidden = hasStatus(error, 403);
  return (
    <div className="notice error" role="alert">
      {forbidden && <strong>Not permitted. </strong>}
      {errorMessage(error)}
      <ErrorReference reference={errorReference(error)} />
      {hasStatus(error, 409) && onReload && (
        <div style={{ marginTop: 8 }}>
          <button className="button secondary small" type="button" onClick={onReload}>{reloadLabel}</button>
        </div>
      )}
    </div>
  );
}

/** Failures of a model call: an unconfigured server and a spent budget are not the coach's fault. */
export function AIError({ error, onReload, fallback }: { error: unknown; onReload?: () => void; fallback?: ReactNode }) {
  if (!error) return null;
  if (hasStatus(error, 503)) {
    return (
      <div className="notice warning" role="alert">
        <strong>The AI assistant is not available on this server.</strong> {errorMessage(error)} {fallback}
      </div>
    );
  }
  if (hasStatus(error, 429)) {
    return <div className="notice warning" role="alert"><strong>Daily AI budget reached.</strong> {errorMessage(error)} {fallback}</div>;
  }
  // A 502 carries the server's own plain-language explanation (nothing was saved), shown as is.
  return <ActionError error={error} onReload={onReload} />;
}

export function Sources({ citations, empty }: { citations: { id: string; document_id: string; title: string; section: string; page: number; excerpt: string }[]; empty: string }) {
  if (!citations.length) return <p className="muted small">{empty}</p>;
  return (
    <div className="stack" style={{ marginTop: 8 }}>
      {citations.map((citation) => (
        <div className="source" key={citation.id}>
          <h4>
            {citation.title}
            {citation.section && ` · ${citation.section}`}
            {citation.page > 0 && ` (page ${citation.page})`}
          </h4>
          <p className="excerpt">{citation.excerpt}</p>
          <Link className="small" href={`/knowledge/${citation.document_id}`}>Open document</Link>
        </div>
      ))}
    </div>
  );
}
