"use client";

import { useId, useState, type FormEvent } from "react";
import { api, dateTime, orgPath, useAction, useResource } from "../../lib/api";
import type { Items, Player } from "../../lib/types";
import { observationCategories, playerName, severities, titleCase, type MatchDetail, type Observation } from "../../lib/matches";
import { Badge, Confirm, Empty } from "../ui";
import { ActionError } from "./common";

/** Coach observations are the coach's own words; they stay visually separate from AI output. */
export function Observations({ match, organizationId, timezone, canWrite, onSaved }: {
  match: MatchDetail; organizationId: string; timezone: string; canWrite: boolean; onSaved: (message: string) => void;
}) {
  const id = useId();
  const squad = useResource<Items<Player>>(canWrite ? orgPath(organizationId, `/teams/${match.team_id}/players`) : null);
  const [form, setForm] = useState({ category: "TACTICAL", severity: "NORMAL", player_id: "", observation: "", tags: "" });
  const [problem, setProblem] = useState("");
  const add = useAction(async (body: unknown) => api<Observation>(orgPath(organizationId, "/observations"), { method: "POST", body }));
  const remove = useAction(async (observationID: string) => api(orgPath(organizationId, `/observations/${observationID}`), { method: "DELETE" }));
  const set = (name: keyof typeof form) => (value: string) => setForm((current) => ({ ...current, [name]: value }));

  async function submit(event: FormEvent) {
    event.preventDefault();
    const text = form.observation.trim();
    const tags = form.tags.split(",").map((tag) => tag.trim()).filter(Boolean);
    if (text.length < 3 || text.length > 2000) { setProblem("Write the observation in 3 to 2000 characters."); return; }
    if (tags.length > 12) { setProblem("Use at most 12 tags."); return; }
    if (tags.some((tag) => tag.length > 40)) { setProblem("Each tag must be at most 40 characters."); return; }
    setProblem("");
    try {
      await add.mutateAsync({
        team_id: match.team_id, match_id: match.id, player_id: form.player_id,
        category: form.category, severity: form.severity, observation: text, tags,
      });
      setForm((current) => ({ ...current, player_id: "", observation: "", tags: "" }));
      onSaved("Observation added.");
    } catch { /* Shown below the form. */ }
  }

  return (
    <div className="stack">
      {canWrite && (
        <form className="form-stack card" onSubmit={submit} noValidate style={{ background: "var(--surface-2)" }}>
          <h3>Add an observation</h3>
          <div className="form-grid">
            <div className="field">
              <label htmlFor={`${id}-category`}>Category</label>
              <select id={`${id}-category`} value={form.category} onChange={(event) => set("category")(event.target.value)}>
                {observationCategories.map((category) => <option key={category} value={category}>{titleCase(category)}</option>)}
              </select>
            </div>
            <div className="field">
              <label htmlFor={`${id}-severity`}>Priority</label>
              <select id={`${id}-severity`} value={form.severity} onChange={(event) => set("severity")(event.target.value)}>
                {severities.map((item) => <option key={item.value} value={item.value}>{item.label}</option>)}
              </select>
            </div>
            <div className="field">
              <label htmlFor={`${id}-player`}>Player</label>
              <select id={`${id}-player`} value={form.player_id} onChange={(event) => set("player_id")(event.target.value)}>
                <option value="">Whole team</option>
                {(squad.data?.items ?? []).map((player) => <option key={player.id} value={player.id}>{playerName(player)}</option>)}
              </select>
            </div>
            <div className="field">
              <label htmlFor={`${id}-tags`}>Tags</label>
              <input id={`${id}-tags`} value={form.tags} onChange={(event) => set("tags")(event.target.value)} aria-describedby={`${id}-tags-help`} />
              <p className="field-hint" id={`${id}-tags-help`}>Separate with commas, for example: scanning, build up.</p>
            </div>
            <div className="field span-full">
              <label htmlFor={`${id}-text`}>What did you see? <span aria-hidden="true">*</span></label>
              <textarea id={`${id}-text`} maxLength={2000} value={form.observation} required onChange={(event) => set("observation")(event.target.value)}
                aria-describedby={`${id}-text-help`} aria-invalid={!!problem && problem.startsWith("Write")} />
              <p className="field-hint" id={`${id}-text-help`}>Describe the behaviour and the situation, as a development area rather than a label for a player.</p>
            </div>
          </div>
          {problem && <p className="field-error" role="alert">{problem}</p>}
          <ActionError error={add.error} />
          <div className="actions"><button className="button" type="submit" disabled={add.isPending}>{add.isPending ? "Adding…" : "Add observation"}</button></div>
        </form>
      )}
      <ActionError error={remove.error} />
      {match.observations.length === 0 ? (
        <Empty title="No coach observations yet">
          <p>{canWrite ? "Observations are the most valuable input for an AI review: add what you saw from the touchline." : "Observations from the coaching staff appear here."}</p>
        </Empty>
      ) : (
        <ul className="stack" style={{ listStyle: "none", padding: 0, margin: 0 }}>
          {match.observations.map((item) => (
            <li key={item.id} className={`observation${item.severity === "HIGH" ? " high" : ""}`}>
              <div className="between">
                <div className="row" style={{ gap: 6 }}>
                  <Badge>{titleCase(item.category)}</Badge>
                  {item.severity !== "NORMAL" && <span className={`badge${item.severity === "HIGH" ? " amber" : ""}`}>{titleCase(item.severity)} priority</span>}
                  <span className="small"><strong>{item.player_name ?? "Whole team"}</strong></span>
                </div>
                {item.can_delete && (
                  <Confirm label="Delete" title="Delete this observation?" disabled={remove.isPending}
                    onConfirm={async () => { try { await remove.mutateAsync(item.id); onSaved("Observation deleted."); } catch { /* Shown above the list. */ } }}>
                    The observation is removed from this match and from future AI reviews.
                  </Confirm>
                )}
              </div>
              <p style={{ marginTop: 6 }}>{item.observation}</p>
              <p className="muted small" style={{ marginTop: 4 }}>
                {[item.author_name, dateTime(item.created_at, timezone), item.tags.length ? item.tags.map((tag) => `#${tag}`).join(" ") : ""].filter(Boolean).join(" · ")}
              </p>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
