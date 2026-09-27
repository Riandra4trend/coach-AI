"use client";

import Link from "next/link";
import { useId, useState, type FormEvent } from "react";
import { APIError, api, dateTime, errorMessage, useAction, useResource } from "../../lib/api";
import type { Items } from "../../lib/types";
import { coachPrompt, type MatchDetail, type MatchReview } from "../../lib/matches";
import { Badge, ErrorNotice, Loading } from "../ui";

function reviewFailure(error: unknown): { tone: "error" | "warning"; text: string } {
  const text = errorMessage(error);
  if (!(error instanceof APIError)) return { tone: "error", text };
  if (error.status === 503) return { tone: "warning", text: `${text} Ask an administrator to configure the AI assistant.` };
  if (error.status === 429) return { tone: "warning", text };
  if (error.status === 502) return { tone: "error", text: `${text} No review was saved.` };
  return { tone: "error", text };
}

const confidenceLabel: Record<string, string> = { HIGH: "High confidence", MEDIUM: "Medium confidence", LOW: "Low confidence" };

export function ReviewPanel({ match, path, timezone, teamName, canRequest, aiConfigured }: {
  match: MatchDetail; path: string; timezone: string; teamName: string; canRequest: boolean; aiConfigured: boolean;
}) {
  const id = useId();
  const [language, setLanguage] = useState("en");
  const [question, setQuestion] = useState("");
  const [selected, setSelected] = useState<string | null>(null);
  const generate = useAction(async (body: { language: string; question: string }) => api<MatchReview>(`${path}/review`, { method: "POST", body }));
  const history = useResource<Items<MatchReview>>(match.review_count > 0 ? `${path}/reviews?limit=20` : null);
  const completed = match.status === "COMPLETED";

  // A just-generated review shows immediately, before the refreshed match detail arrives.
  const fresh = generate.data;
  const latest = fresh && (!match.latest_review || new Date(fresh.created_at) > new Date(match.latest_review.created_at)) ? fresh : match.latest_review;
  const shown = (selected && history.data?.items.find((item) => item.id === selected)) || latest;

  async function submit(event: FormEvent) {
    event.preventDefault();
    setSelected(null);
    try { await generate.mutateAsync({ language, question: question.trim() }); } catch { /* Shown below. */ }
  }

  const blocked = !completed
    ? "Record the result and mark the match completed before requesting a review."
    : !canRequest ? "Your role can read AI reviews but cannot request new ones."
      : !aiConfigured ? "AI match reviews are unavailable: the AI assistant is not configured on this server." : "";
  const failure = generate.error ? reviewFailure(generate.error) : null;

  return (
    <div className="stack">
      <form className="form-stack card" onSubmit={submit} noValidate style={{ background: "var(--surface-2)" }}>
        <h3>Request an AI review</h3>
        <p className="muted small">
          The review uses only what is recorded for this team: the score, team and player statistics, tagged events,
          coach observations, recent matches and training, plus excerpts from your knowledge library. Each request uses one
          or two AI requests from the academy&apos;s daily budget.
        </p>
        {blocked ? <p className="notice">{blocked}</p> : (
          <div className="form-grid">
            <div className="field">
              <label htmlFor={`${id}-language`}>Language</label>
              <select id={`${id}-language`} value={language} onChange={(event) => setLanguage(event.target.value)}>
                <option value="en">English</option>
                <option value="id">Bahasa Indonesia</option>
              </select>
            </div>
            <div className="field span-full">
              <label htmlFor={`${id}-question`}>Focus question</label>
              <input id={`${id}-question`} value={question} maxLength={300} onChange={(event) => setQuestion(event.target.value)} aria-describedby={`${id}-question-help`} />
              <p className="field-hint" id={`${id}-question-help`}>Optional, up to 300 characters. For example: why do we keep losing the ball in midfield?</p>
            </div>
          </div>
        )}
        <div role="status" aria-live="polite" className="small">
          {generate.isPending ? "Generating the review from this match's data. This can take up to two minutes; keep this page open." : ""}
        </div>
        {failure && <div className={`notice ${failure.tone}`} role="alert">{failure.text}</div>}
        {!blocked && (
          <div className="actions">
            <button className="button" type="submit" disabled={generate.isPending}>
              {generate.isPending ? "Generating review…" : match.review_count > 0 ? "Generate a new AI review" : "Generate AI review"}
            </button>
          </div>
        )}
      </form>

      {shown ? (
        <ReviewView review={shown} match={match} timezone={timezone} teamName={teamName} isLatest={shown.id === latest?.id} />
      ) : (
        <p className="muted small">No AI review has been generated for this match yet.</p>
      )}

      {match.review_count > 1 && (
        <section aria-labelledby={`${id}-history`} className="stack">
          <h3 id={`${id}-history`}>Review history</h3>
          {history.isLoading && <Loading label="Loading earlier reviews…" />}
          <ErrorNotice error={history.error} />
          {history.data && (
            <div className="table-wrap">
              <table>
                <thead><tr><th scope="col">Generated</th><th scope="col">By</th><th scope="col">Question</th><th scope="col">State</th><th scope="col">Actions</th></tr></thead>
                <tbody>
                  {history.data.items.map((item) => (
                    <tr key={item.id}>
                      <td className="small">{dateTime(item.created_at, timezone)}</td>
                      <td className="small">{item.author_name}</td>
                      <td className="small">{item.inputs.question || <span className="muted">None</span>}</td>
                      <td className="small">{item.stale ? <span className="badge amber">Data changed since</span> : <span className="badge green">Current data</span>}</td>
                      <td>
                        <button className="button secondary small" type="button" onClick={() => setSelected(item.id)} aria-pressed={shown?.id === item.id}>
                          {shown?.id === item.id ? "Showing" : "Show"}
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}
    </div>
  );
}

function ReviewView({ review, match, timezone, teamName, isLatest }: { review: MatchReview; match: MatchDetail; timezone: string; teamName: string; isLatest: boolean }) {
  const { content, inputs } = review;
  const basis = [
    `${inputs.team_stats_recorded} team statistics`, `${inputs.player_stat_lines} player lines`, `${inputs.events} events (${inputs.zoned_events} with a zone)`,
    `${inputs.match_observations + inputs.team_observations} coach observations`, `${inputs.previous_matches} earlier matches`,
    `${inputs.training_sessions} training sessions`, `${inputs.knowledge_excerpts} knowledge excerpts`,
  ];
  return (
    <article className="review card" aria-label="AI match review">
      <div className="between">
        <div>
          <p className="ai-label">AI-generated review. Check it against what you saw.</p>
          <p className="muted small">
            {isLatest ? "Latest review" : "Earlier review"}, {dateTime(review.created_at, timezone)} by {review.author_name}
            {review.inputs.language === "id" ? " · Bahasa Indonesia" : ""}{review.model ? ` · ${review.model}` : ""}
          </p>
        </div>
        {review.stale && <span className="badge amber">Match data changed since</span>}
      </div>
      {review.stale && (
        <p className="notice warning">Statistics, events or observations changed after this review was generated. Generate a new review to include them.</p>
      )}
      {inputs.question && <p className="small"><strong>Focus question:</strong> {inputs.question}</p>}
      <p>{content.summary}</p>

      {content.strengths.length > 0 && (
        <section><h3>Strengths</h3><ul>{content.strengths.map((item, index) => <li key={index}>{item}</li>)}</ul></section>
      )}

      <section className="stack">
        <h3>Patterns</h3>
        {content.patterns.length === 0 ? (
          <p className="muted small">{inputs.sparse ? "Only the result is recorded, so no patterns can be identified. Add statistics, events or observations." : "No patterns were identified from the recorded data."}</p>
        ) : content.patterns.map((pattern, index) => (
          <div className="pattern" key={index}>
            <div className="between"><strong className="small">{pattern.finding}</strong><Badge>{confidenceLabel[pattern.confidence] ?? pattern.confidence}</Badge></div>
            <ul aria-label="Evidence">{pattern.evidence.map((item, line) => <li key={line}>{item}</li>)}</ul>
          </div>
        ))}
      </section>

      {content.development_areas.length > 0 && (
        <section><h3>Development areas</h3><ul>{content.development_areas.map((item, index) => <li key={index}>{item}</li>)}</ul></section>
      )}

      {content.recommended_training_focus.length > 0 && (
        <section>
          <h3>Recommended training focus</h3>
          {content.recommended_training_focus.map((focus, index) => (
            <div className="focus" key={index}>
              <div>
                <p className="small"><strong>{focus.objective}</strong></p>
                {focus.why && <p className="muted small">{focus.why}</p>}
              </div>
              <Link className="button secondary small" href={`/coach?prompt=${encodeURIComponent(coachPrompt(focus.objective, focus.why, match, teamName, timezone))}`}>
                Plan this in AI Coach
              </Link>
            </div>
          ))}
        </section>
      )}

      {content.data_gaps.length > 0 && (
        <section><h3>Data gaps</h3><ul className="muted">{content.data_gaps.map((item, index) => <li key={index}>{item}</li>)}</ul></section>
      )}

      <section className="stack">
        <h3>Sources</h3>
        {review.citations.length === 0 ? (
          <p className="muted small">No knowledge-library excerpts support this review. Upload coaching documents to ground future reviews.</p>
        ) : review.citations.map((citation) => (
          <div className="source" key={citation.id}>
            <h4>{citation.title}{citation.section && ` · ${citation.section}`}{citation.page ? ` (page ${citation.page})` : ""}</h4>
            <p className="excerpt">{citation.excerpt}</p>
            <Link className="small" href={`/knowledge/${citation.document_id}`}>Open document</Link>
          </div>
        ))}
      </section>
      <p className="muted small">Based on {basis.join(", ")}.</p>
    </article>
  );
}
