"use client";

import Link from "next/link";
import { useMutation } from "@tanstack/react-query";
import { APIError, api, dateTime, errorMessage, errorReference, orgPath } from "../../lib/api";
import { formatNumber, insightKinds, items, type Insight, type InsightsResponse, type MetricValue } from "../../lib/analytics";
import { ErrorReference } from "../error-reference";

function evidence(key: string, metric: MetricValue | undefined): string {
  if (!metric) return key;
  const value = metric.value === null ? "no data" : formatNumber(metric.value);
  return `${metric.label}: ${value} (n = ${metric.n})`;
}

function coachPrompt(insight: Insight, teamName: string): string {
  return `${teamName}: ${insight.title}. ${insight.detail} Suggested next step: ${insight.suggested_action} How would you build this into the next training sessions?`.slice(0, 1800);
}

function Failure({ error, retry }: { error: unknown; retry: () => void }) {
  const status = error instanceof APIError ? error.status : 0;
  const message = errorMessage(error);
  if (status === 503) {
    return <div className="notice warning" role="alert"><strong>The AI assistant is not available on this server.</strong> {message} All charts on this page keep working without it.</div>;
  }
  if (status === 429) {
    return <div className="notice warning" role="alert"><strong>Daily AI budget reached.</strong> {message}</div>;
  }
  if (status === 422) {
    return (
      <div className="notice" role="alert">
        <strong>Nothing to analyse in this period.</strong> {message}
        <p className="row" style={{ marginTop: 8 }}>
          <Link className="button secondary small" href="/matches">Record a match</Link>
          <Link className="button secondary small" href="/training">Open training</Link>
        </p>
      </div>
    );
  }
  if (status === 403) {
    return <div className="notice error" role="alert"><strong>You do not have permission to generate insights for this team.</strong> {message}</div>;
  }
  return (
    <div className="notice error" role="alert">
      {message}
      <ErrorReference reference={errorReference(error)} />
      <p style={{ marginTop: 8 }}><button className="button secondary small" type="button" onClick={retry}>Try again</button></p>
    </div>
  );
}

/**
 * Asks the assistant to read the computed metrics for the selected period. Every insight cites the
 * metric keys it relies on, which are shown as evidence chips with their value and sample size.
 */
export function InsightsPanel({ organizationId, teamId, teamName, from, to, gemini, timezone }: {
  organizationId: string; teamId: string; teamName: string; from: string; to: string; gemini: boolean; timezone?: string;
}) {
  const generate = useMutation<InsightsResponse, Error>({
    mutationFn: () => api<InsightsResponse>(orgPath(organizationId, "/analytics/insights"), { method: "POST", body: { team_id: teamId, from, to } }),
  });
  const result = generate.data;
  const insights = items(result?.insights);

  return (
    <section className="card" aria-labelledby="insights-heading">
      <div className="an-section-head">
        <div>
          <h2 id="insights-heading">AI insights</h2>
          <p>Written by the assistant from the figures on this page only. Each card lists the metrics it is based on.</p>
        </div>
        <button className="button" type="button" disabled={!gemini || generate.isPending} onClick={() => generate.mutate()}>
          {generate.isPending ? "Generating…" : result ? "Generate again" : "Generate insights"}
        </button>
      </div>
      {!gemini && (
        <p className="notice warning">
          The AI assistant is not configured on this server (set GEMINI_API_KEY and restart the API), so insights cannot be generated. The charts do not need it.
        </p>
      )}
      <div role="status" aria-live="polite">
        {generate.isPending && <p className="loading">Reading this period&apos;s metrics and writing insights. This can take up to two minutes.</p>}
        {result && !generate.isPending && (
          <p className="muted small">
            {insights.length === 0 ? "The assistant found nothing it could support with the recorded figures for this period." : `${insights.length} insight${insights.length === 1 ? "" : "s"}`}
            {" "}generated {dateTime(result.generated_at, timezone)}.
            {result.dropped > 0 && ` ${result.dropped} suggestion${result.dropped === 1 ? " was" : "s were"} left out because ${result.dropped === 1 ? "it" : "they"} cited figures that were not computed.`}
          </p>
        )}
      </div>
      {generate.error && !generate.isPending && <Failure error={generate.error} retry={() => generate.mutate()} />}
      {insights.length > 0 && (
        <div className="an-insights">
          {insights.map((insight, index) => {
            const kind = insightKinds[insight.kind] ?? { label: insight.kind, tone: "" };
            return (
              <article className="an-insight" key={`${insight.title}-${index}`}>
                <div><span className={`badge ${kind.tone}`}>{kind.label}</span></div>
                <h3>{insight.title}</h3>
                <p className="detail">{insight.detail}</p>
                {insight.metric_keys.length > 0 && (
                  <div>
                    <p className="muted small">Evidence</p>
                    <ul className="an-evidence">
                      {insight.metric_keys.map((key) => <li key={key} title={key}>{evidence(key, result?.metrics[key])}</li>)}
                    </ul>
                  </div>
                )}
                {insight.suggested_action && <p className="an-action"><strong>Suggested action:</strong> {insight.suggested_action}</p>}
                <p><Link className="small" href={`/coach?prompt=${encodeURIComponent(coachPrompt(insight, teamName))}`}>Discuss with the AI coach</Link></p>
              </article>
            );
          })}
        </div>
      )}
    </section>
  );
}
