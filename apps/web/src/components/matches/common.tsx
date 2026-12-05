"use client";

import { useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { errorMessage, errorReference } from "../../lib/api";
import { isConflict, type MatchResult } from "../../lib/matches";
import { ErrorReference } from "../error-reference";

const results: Record<MatchResult, { letter: string; label: string; className: string }> = {
  WIN: { letter: "W", label: "Win", className: "win" },
  DRAW: { letter: "D", label: "Draw", className: "draw" },
  LOSS: { letter: "L", label: "Loss", className: "loss" },
};

export function ResultBadge({ result }: { result: MatchResult | null }) {
  if (!result) return null;
  const item = results[result];
  return <span className={`result-badge ${item.className}`} role="img" aria-label={item.label} title={item.label}>{item.letter}</span>;
}

/** Refetches every cached request, so a conflicting form reopens on the latest version. */
export function useReload() {
  const cache = useQueryClient();
  return useCallback(() => { void cache.invalidateQueries(); }, [cache]);
}

/** Shows an API failure; a version conflict also offers to reload the latest record. */
export function ActionError({ error, onReload }: { error: unknown; onReload?: () => void }) {
  if (!error) return null;
  return (
    <div className="notice error" role="alert">
      {errorMessage(error)}
      <ErrorReference reference={errorReference(error)} />
      {isConflict(error) && onReload && (
        <div style={{ marginTop: 8 }}>
          <button className="button secondary small" type="button" onClick={onReload}>Reload latest version</button>
        </div>
      )}
    </div>
  );
}

/** Numeric input where blank means "not recorded". */
export function NumberField({ id, label, value, onChange, min = 0, max, step = 1, hint }: {
  id: string; label: string; value: string; onChange: (value: string) => void; min?: number; max?: number; step?: number | "any"; hint?: string;
}) {
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <input id={id} type="number" inputMode={step === 1 ? "numeric" : "decimal"} min={min} max={max} step={step} value={value}
        onChange={(event) => onChange(event.target.value)} aria-describedby={hint ? `${id}-hint` : undefined} />
      {hint && <p className="field-hint" id={`${id}-hint`}>{hint}</p>}
    </div>
  );
}
