"use client";

import { useId, useState, type FormEvent } from "react";
import { api, useAction } from "../../lib/api";
import { inputValue, numberOrNull, type Match, type PressingMetrics } from "../../lib/matches";
import { ActionError, NumberField, useReload } from "./common";

type StatKey = "possession" | "shots" | "shots_on_target" | "xg" | "passes" | "passes_completed" | "progressive_passes"
  | "final_third_entries" | "turnovers" | "recoveries" | "duels_won";
type PressKey = keyof PressingMetrics;
type Spec = { key: string; label: string; max: number; step: number; hint?: string };

const statFields: (Spec & { key: StatKey })[] = [
  { key: "possession", label: "Possession (%)", max: 100, step: 0.1 },
  { key: "shots", label: "Shots", max: 10000, step: 1 },
  { key: "shots_on_target", label: "Shots on target", max: 10000, step: 1 },
  { key: "xg", label: "Expected goals (xG)", max: 20, step: 0.01 },
  { key: "passes", label: "Passes attempted", max: 10000, step: 1 },
  { key: "passes_completed", label: "Passes completed", max: 10000, step: 1 },
  { key: "progressive_passes", label: "Progressive passes", max: 10000, step: 1 },
  { key: "final_third_entries", label: "Final-third entries", max: 10000, step: 1 },
  { key: "turnovers", label: "Turnovers", max: 10000, step: 1, hint: "Times we lost the ball." },
  { key: "recoveries", label: "Recoveries", max: 10000, step: 1, hint: "Times we won the ball back." },
  { key: "duels_won", label: "Duels won", max: 10000, step: 1 },
];
const pressFields: (Spec & { key: PressKey })[] = [
  { key: "high_regains", label: "High regains", max: 10000, step: 1, hint: "Ball won in the attacking third." },
  { key: "counterpress_regains", label: "Counter-press regains", max: 10000, step: 1, hint: "Won back within seconds of losing it." },
  { key: "ppda", label: "PPDA", max: 100, step: 0.01, hint: "Opponent passes per defensive action." },
];

function percent(done: number | null, attempted: number | null): string {
  if (done === null || attempted === null || !Number.isFinite(done) || !Number.isFinite(attempted) || attempted <= 0) return "";
  return `${((done / attempted) * 100).toFixed(1)}%`;
}

function check(spec: Spec, raw: string): string {
  const value = numberOrNull(raw);
  if (value === null) return "";
  if (Number.isNaN(value) || value < 0 || value > spec.max) return `${spec.label}: enter a number from 0 to ${spec.max}.`;
  if (spec.step === 1 && !Number.isInteger(value)) return `${spec.label}: enter a whole number.`;
  return "";
}

/**
 * Team statistics. Blank fields are sent as null, so "not recorded" never becomes zero. The caller
 * keys this form by match version, so a saved or reloaded match reopens with the stored values.
 */
export function TeamStats({ match, path, canWrite, onSaved }: { match: Match; path: string; canWrite: boolean; onSaved: (message: string) => void }) {
  const id = useId();
  const reload = useReload();
  const [values, setValues] = useState<Record<string, string>>(() => ({
    ...Object.fromEntries(statFields.map((spec) => [spec.key, inputValue(match[spec.key])])),
    ...Object.fromEntries(pressFields.map((spec) => [spec.key, inputValue(match.pressing_metrics[spec.key])])),
    formation: match.formation,
    notes: match.notes,
  }));
  const [problems, setProblems] = useState<string[]>([]);
  const save = useAction(async (body: Record<string, unknown>) => api<Match>(path, { method: "PATCH", body }));
  const set = (key: string) => (value: string) => setValues((current) => ({ ...current, [key]: value }));

  if (!canWrite) return <TeamStatsView match={match} />;
  const shotAccuracy = percent(numberOrNull(values.shots_on_target), numberOrNull(values.shots));
  const passCompletion = percent(numberOrNull(values.passes_completed), numberOrNull(values.passes));

  async function submit(event: FormEvent) {
    event.preventDefault();
    const found = [...statFields, ...pressFields].map((spec) => check(spec, values[spec.key])).filter(Boolean);
    const n = (key: string) => numberOrNull(values[key]);
    const onTarget = n("shots_on_target"), shots = n("shots"), completed = n("passes_completed"), passes = n("passes");
    if (onTarget !== null && (shots === null || onTarget > shots)) found.push("Shots on target cannot exceed shots (record shots too).");
    if (completed !== null && (passes === null || completed > passes)) found.push("Passes completed cannot exceed passes attempted (record passes too).");
    setProblems(found);
    if (found.length) return;
    try {
      await save.mutateAsync({
        version: match.version,
        ...Object.fromEntries(statFields.map((spec) => [spec.key, n(spec.key)])),
        pressing_metrics: Object.fromEntries(pressFields.map((spec) => [spec.key, n(spec.key)])),
        formation: values.formation.trim(),
        notes: values.notes.trim(),
      });
      onSaved("Team statistics saved.");
    } catch { /* Shown below the form. */ }
  }

  return (
    <form className="form-stack" onSubmit={submit} noValidate aria-describedby={`${id}-about`}>
      <p className="muted small" id={`${id}-about`}>Leave a box empty when it was not recorded. Empty is never treated as zero.</p>
      <div className="form-grid">
        {statFields.map((spec) => (
          <NumberField key={spec.key} id={`${id}-${spec.key}`} label={spec.label} value={values[spec.key]} onChange={set(spec.key)}
            max={spec.max} step={spec.step} hint={spec.hint} />
        ))}
      </div>
      {(shotAccuracy || passCompletion) && (
        <p className="muted small">{[shotAccuracy && `Shot accuracy ${shotAccuracy}`, passCompletion && `Pass completion ${passCompletion}`].filter(Boolean).join(" · ")}</p>
      )}
      <fieldset className="form-grid" style={{ border: "none", padding: 0, margin: 0 }}>
        <legend className="small" style={{ fontWeight: 600, marginBottom: 6 }}>Pressing</legend>
        {pressFields.map((spec) => (
          <NumberField key={spec.key} id={`${id}-${spec.key}`} label={spec.label} value={values[spec.key]} onChange={set(spec.key)}
            max={spec.max} step={spec.step} hint={spec.hint} />
        ))}
      </fieldset>
      <div className="form-grid">
        <div className="field">
          <label htmlFor={`${id}-formation`}>Formation</label>
          <input id={`${id}-formation`} value={values.formation} maxLength={40} onChange={(event) => set("formation")(event.target.value)} />
        </div>
        <div className="field span-full">
          <label htmlFor={`${id}-notes`}>Match notes</label>
          <textarea id={`${id}-notes`} value={values.notes} maxLength={4000} onChange={(event) => set("notes")(event.target.value)} />
        </div>
      </div>
      {problems.length > 0 && (
        <div className="notice error" role="alert"><ul className="bullets" style={{ margin: 0 }}>{problems.map((problem) => <li key={problem}>{problem}</li>)}</ul></div>
      )}
      <ActionError error={save.error} onReload={reload} />
      <div className="actions">
        <button className="button" type="submit" disabled={save.isPending}>{save.isPending ? "Saving…" : "Save team statistics"}</button>
      </div>
    </form>
  );
}

function TeamStatsView({ match }: { match: Match }) {
  const rows: [string, string][] = [
    ...statFields.map((spec): [string, string] => [spec.label, inputValue(match[spec.key])]),
    ...pressFields.map((spec): [string, string] => [spec.label, inputValue(match.pressing_metrics[spec.key])]),
    ["Pass completion", percent(match.passes_completed, match.passes)],
    ["Formation", match.formation],
  ];
  return (
    <div className="stack">
      <dl className="facts">
        {rows.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value || <span className="muted">Not recorded</span>}</dd></div>)}
      </dl>
      {match.notes && <p className="small" style={{ whiteSpace: "pre-wrap" }}>{match.notes}</p>}
    </div>
  );
}
