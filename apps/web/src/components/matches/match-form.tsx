"use client";

import { useId, useState, type FormEvent } from "react";
import { matchTypes, titleCase, venues, zonedInput, zonedToRFC3339, type Match } from "../../lib/matches";
import { ActionError } from "./common";

export type MatchBody = Record<string, unknown>;

function defaultKickOff(timezone: string, played: boolean): string {
  // A new fixture defaults to next week; a played result to earlier today, so it can be completed.
  const date = new Date(Date.now() + (played ? -2 * 3600000 : 7 * 86400000));
  const local = zonedInput(date, timezone);
  return played ? local : `${local.slice(0, 11)}15:00`;
}

/**
 * Header fields of a match. "fixture" creates a scheduled match, "result" creates a played match
 * with its score, and "edit" patches an existing one (the caller adds the version).
 */
export function MatchForm({ mode, match, timezone, pending, error, onReload, onSubmit, submitLabel }: {
  mode: "fixture" | "result" | "edit"; match?: Match; timezone: string; pending: boolean; error: unknown;
  onReload?: () => void; onSubmit: (body: MatchBody) => Promise<void>; submitLabel: string;
}) {
  const id = useId();
  const [values, setValues] = useState({
    opponent: match?.opponent ?? "",
    competition: match?.competition ?? "",
    match_type: match?.match_type ?? "LEAGUE",
    venue: match?.venue ?? "",
    starts_at: match ? zonedInput(match.starts_at, timezone) : defaultKickOff(timezone, mode === "result"),
    location: match?.location ?? "",
    formation: match?.formation ?? "",
    video_url: match?.video_url ?? "",
    score_for: "",
    score_against: "",
  });
  const [problems, setProblems] = useState<Record<string, string>>({});
  const set = (name: keyof typeof values) => (value: string) => setValues((current) => ({ ...current, [name]: value }));

  async function submit(event: FormEvent) {
    event.preventDefault();
    const found: Record<string, string> = {};
    if (!values.opponent.trim()) found.opponent = "Enter the opponent's name.";
    if (!values.starts_at) found.starts_at = "Enter the kick-off date and time.";
    if (mode === "result") {
      for (const name of ["score_for", "score_against"] as const) {
        const score = Number(values[name]);
        if (values[name].trim() === "" || !Number.isInteger(score) || score < 0 || score > 99) found[name] = "Enter a whole number from 0 to 99.";
      }
    }
    setProblems(found);
    if (Object.keys(found).length) return;
    const body: MatchBody = {
      opponent: values.opponent.trim(),
      competition: values.competition.trim(),
      match_type: values.match_type,
      venue: values.venue,
      starts_at: zonedToRFC3339(values.starts_at, timezone),
      location: values.location.trim(),
    };
    if (mode !== "edit") body.formation = values.formation.trim();
    if (mode === "edit") body.video_url = values.video_url.trim();
    if (mode === "result") Object.assign(body, { status: "COMPLETED", score_for: Number(values.score_for), score_against: Number(values.score_against) });
    await onSubmit(body);
  }

  const field = (name: keyof typeof values, label: string, options: { required?: boolean; type?: string; hint?: string; min?: number; max?: number } = {}) => (
    <div className="field">
      <label htmlFor={`${id}-${name}`}>{label}{options.required && <span aria-hidden="true"> *</span>}</label>
      <input id={`${id}-${name}`} type={options.type ?? "text"} value={values[name]} min={options.min} max={options.max}
        onChange={(event) => set(name)(event.target.value)} required={options.required}
        aria-invalid={!!problems[name]} aria-describedby={`${id}-${name}-help`} />
      <div id={`${id}-${name}-help`}>
        {problems[name] ? <p className="field-error">{problems[name]}</p> : options.hint ? <p className="field-hint">{options.hint}</p> : null}
      </div>
    </div>
  );

  return (
    <form className="form-stack" onSubmit={submit} noValidate>
      <div className="form-grid">
        {field("opponent", "Opponent", { required: true })}
        {field("starts_at", "Kick-off", { required: true, type: "datetime-local", hint: `Academy time (${timezone}).` })}
        {mode === "result" && field("score_for", "Our goals", { required: true, type: "number", min: 0, max: 99 })}
        {mode === "result" && field("score_against", "Opponent goals", { required: true, type: "number", min: 0, max: 99 })}
        {field("competition", "Competition")}
        <div className="field">
          <label htmlFor={`${id}-match_type`}>Match type</label>
          <select id={`${id}-match_type`} value={values.match_type} onChange={(event) => set("match_type")(event.target.value)}>
            {matchTypes.map((type) => <option key={type} value={type}>{titleCase(type)}</option>)}
          </select>
        </div>
        <div className="field">
          <label htmlFor={`${id}-venue`}>Home or away</label>
          <select id={`${id}-venue`} value={values.venue} onChange={(event) => set("venue")(event.target.value)}>
            <option value="">Not recorded</option>
            {venues.map((venue) => <option key={venue.value} value={venue.value}>{venue.label}</option>)}
          </select>
        </div>
        {field("location", "Ground or location")}
        {mode !== "edit" && field("formation", "Our formation", { hint: "For example 1-4-3-3." })}
        {mode === "edit" && field("video_url", "Video link", { type: "url", hint: "Optional. Must start with https://." })}
      </div>
      <ActionError error={error} onReload={onReload} />
      <div className="actions"><button className="button" type="submit" disabled={pending}>{pending ? "Saving…" : submitLabel}</button></div>
    </form>
  );
}

/** Records the final score of an existing fixture, which completes it. */
export function ResultForm({ match, pending, error, onReload, onSubmit }: {
  match: Match; pending: boolean; error: unknown; onReload?: () => void;
  onSubmit: (scores: { score_for: number; score_against: number }) => Promise<void>;
}) {
  const id = useId();
  const [scoreFor, setScoreFor] = useState(match.score_for === null ? "" : String(match.score_for));
  const [scoreAgainst, setScoreAgainst] = useState(match.score_against === null ? "" : String(match.score_against));
  const [problem, setProblem] = useState("");
  const valid = (value: string) => value.trim() !== "" && Number.isInteger(Number(value)) && Number(value) >= 0 && Number(value) <= 99;

  return (
    <form className="form-stack" noValidate onSubmit={async (event) => {
      event.preventDefault();
      if (!valid(scoreFor) || !valid(scoreAgainst)) { setProblem("Enter both scores as whole numbers from 0 to 99."); return; }
      setProblem("");
      await onSubmit({ score_for: Number(scoreFor), score_against: Number(scoreAgainst) });
    }}>
      <div className="form-grid">
        <div className="field">
          <label htmlFor={`${id}-for`}>Our goals</label>
          <input id={`${id}-for`} type="number" min={0} max={99} value={scoreFor} onChange={(event) => setScoreFor(event.target.value)} aria-invalid={!!problem && !valid(scoreFor)} />
        </div>
        <div className="field">
          <label htmlFor={`${id}-against`}>{match.opponent} goals</label>
          <input id={`${id}-against`} type="number" min={0} max={99} value={scoreAgainst} onChange={(event) => setScoreAgainst(event.target.value)} aria-invalid={!!problem && !valid(scoreAgainst)} />
        </div>
      </div>
      {problem && <p className="field-error" role="alert">{problem}</p>}
      <ActionError error={error} onReload={onReload} />
      <div className="actions"><button className="button" type="submit" disabled={pending}>{pending ? "Saving…" : "Save result"}</button></div>
    </form>
  );
}
