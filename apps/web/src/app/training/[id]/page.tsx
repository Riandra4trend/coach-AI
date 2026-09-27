"use client";

import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { useState } from "react";
import { api, dateTime, errorMessage, localDateTime, orgPath, useAction, useResource } from "../../../lib/api";
import type { CalendarEvent, Citation, Facility, Items, Training, TrainingPlan } from "../../../lib/types";
import { useWorkspace } from "../../../components/session";
import { PlanEditor, PlanView } from "../../../components/plan";
import { Badge, DataForm, ErrorNotice, Loading, Modal, PageHeading, type FormValues } from "../../../components/ui";

type TrainingDetail = Training & { citations: Citation[] };

export default function TrainingDetailPage() {
  const params = useParams<{ id: string }>();
  const router = useRouter();
  const { organizationId, organization } = useWorkspace();
  const path = organizationId ? orgPath(organizationId, `/training/${params.id}`) : null;
  const session = useResource<TrainingDetail>(path);
  const facilities = useResource<Items<Facility>>(organizationId ? orgPath(organizationId, "/facilities") : null);
  const [editing, setEditing] = useState(false);
  const [scheduling, setScheduling] = useState(false);
  const [feedbackOpen, setFeedbackOpen] = useState(false);
  const [actionError, setActionError] = useState<unknown>(null);
  const [equipmentWarnings, setEquipmentWarnings] = useState<NonNullable<CalendarEvent["warnings"]>>([]);

  const update = useAction(async (plan: TrainingPlan) =>
    api<Training>(path!, { method: "PATCH", body: { plan, version: session.data!.version } }));
  const approve = useAction(async () =>
    api<Training>(`${path}/approve`, { method: "POST", body: { version: session.data!.version } }));
  const schedule = useAction(async (values: FormValues) =>
    api<CalendarEvent>(orgPath(organizationId, "/calendar/events"), {
      method: "POST",
      body: {
        team_id: session.data!.team_id,
        training_id: session.data!.id,
        facility_id: values.facility_id || "",
        title: `[${session.data!.title}]`.slice(0, 200),
        event_type: "TRAINING",
        starts_at: new Date(values.starts_at).toISOString(),
        ends_at: new Date(new Date(values.starts_at).getTime() + session.data!.duration_minutes * 60000).toISOString(),
        timezone: organization?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone,
        location: values.location || "",
        description: session.data!.primary_objective,
      },
    }));
  const feedback = useAction(async (values: FormValues) =>
    api(`${path}/feedback`, {
      method: "POST",
      body: {
        attendance: Number(values.attendance),
        actual_duration: Number(values.actual_duration),
        rpe: Number(values.rpe),
        objective_achieved: values.objective_achieved === "yes",
        notes: values.notes || "",
      },
    }));

  if (session.isLoading) return <Loading label="Loading session…" />;
  if (session.error) return (
    <>
      <PageHeading title="Training session" />
      <ErrorNotice error={session.error} />
      <p><Link className="button secondary" href="/training">Back to training library</Link></p>
    </>
  );
  if (!session.data) return null;
  const plan = session.data.plan;
  const editable = session.data.status === "DRAFT" || session.data.status === "APPROVED";

  return (
    <>
      <PageHeading
        title={session.data.title}
        description={session.data.primary_objective}
        actions={
          <>
            <Badge>{session.data.status}</Badge>
            <button className="button secondary" type="button" onClick={() => setEditing(true)} disabled={!editable}>Edit</button>
            {session.data.status === "DRAFT" && (
              <button
                className="button"
                type="button"
                disabled={approve.isPending}
                onClick={async () => {
                  setActionError(null);
                  try { await approve.mutateAsync(); } catch (failure) { setActionError(failure); }
                }}
              >
                {approve.isPending ? "Approving…" : "Approve session"}
              </button>
            )}
            {session.data.status === "APPROVED" && (
              <button className="button" type="button" onClick={() => setScheduling(true)}>Add to calendar</button>
            )}
            {(session.data.status === "SCHEDULED" || session.data.status === "APPROVED" || session.data.status === "COMPLETED") && (
              <button className="button secondary" type="button" onClick={() => setFeedbackOpen(true)}>Record feedback</button>
            )}
          </>
        }
      />
      <ErrorNotice error={actionError} />
      {equipmentWarnings.length > 0 && (
        <div className="notice warning">
          <strong>Scheduled, with an equipment shortfall.</strong>
          <ul style={{ margin: "6px 0 0", paddingLeft: 18 }}>
            {equipmentWarnings.map((warning) => (
              <li key={warning.name}>
                {warning.name}: the plan needs {warning.required}, the inventory records {warning.available}.
              </li>
            ))}
          </ul>
          <p style={{ marginTop: 8 }}>
            <Link className="button secondary small" href="/calendar">Open calendar</Link>{" "}
            <Link className="button secondary small" href="/settings">Update inventory</Link>
          </p>
        </div>
      )}
      {!editable && session.data.status === "SCHEDULED" && (
        <p className="notice">This session is scheduled. Cancel its calendar event first if you need to change the plan.</p>
      )}

      <section className="grid metrics">
        <div className="metric"><div className="value">{session.data.duration_minutes}</div><div className="label">Minutes</div></div>
        <div className="metric"><div className="value">{session.data.player_count}</div><div className="label">Players</div></div>
        <div className="metric"><div className="value">{session.data.training_load}</div><div className="label">Training load</div></div>
        <div className="metric"><div className="value">{session.data.origin === "AI_GENERATED" ? "AI" : "Coach"}</div><div className="label">Drafted by</div></div>
      </section>

      <PlanView plan={plan} />

      <section className="card">
        <h2>Sources</h2>
        {session.data.citations.length === 0 ? (
          <p className="muted small">
            No knowledge-base sources are attached to this plan. Sources appear when the plan was built from documents in your library.
          </p>
        ) : (
          <div className="stack" style={{ marginTop: 8 }}>
            {session.data.citations.map((citation) => (
              <div className="source" key={citation.id}>
                <h4>{citation.title}{citation.section && ` · ${citation.section}`} (page {citation.page})</h4>
                <p className="excerpt">{citation.excerpt}</p>
                <Link className="small" href={`/knowledge/${citation.document_id}`}>Open document</Link>
              </div>
            ))}
          </div>
        )}
      </section>

      {session.data.feedback && session.data.feedback.length > 0 && (
        <section className="card">
          <h2>Session feedback</h2>
          <div className="table-wrap" style={{ marginTop: 8 }}>
            <table>
              <thead><tr><th>Recorded</th><th>Attendance</th><th>Duration</th><th>RPE</th><th>Objective met</th><th>Notes</th></tr></thead>
              <tbody>
                {session.data.feedback.map((item) => (
                  <tr key={item.id}>
                    <td className="small">{dateTime(item.created_at)}</td>
                    <td className="small">{item.attendance}</td>
                    <td className="small">{item.actual_duration} min</td>
                    <td className="small">{item.rpe}/10</td>
                    <td className="small">{item.objective_achieved ? "Yes" : "No"}</td>
                    <td className="small">{item.notes}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}

      <Modal
        title="Edit session"
        description="Editing returns the session to draft, so it must be approved again before scheduling."
        open={editing}
        onOpenChange={setEditing}
      >
        <PlanEditor
          plan={plan}
          submitLabel="Save changes"
          pending={update.isPending}
          error={update.error}
          onSubmit={async (next) => { await update.mutateAsync(next); setEditing(false); }}
        />
      </Modal>

      <Modal
        title="Add to calendar"
        description={`Creates a ${session.data.duration_minutes} minute training event for this team. Times use your device time zone.`}
        open={scheduling}
        onOpenChange={setScheduling}
      >
        <DataForm
          submitLabel="Schedule session"
          pending={schedule.isPending}
          error={schedule.error}
          initial={{ starts_at: localDateTime(new Date(Date.now() + 86400000).toISOString()) }}
          fields={[
            { name: "starts_at", label: "Start", type: "datetime-local", required: true },
            { name: "location", label: "Location" },
            {
              name: "facility_id", label: "Facility", type: "select",
              options: (facilities.data?.items ?? []).map((facility) => ({ value: facility.id, label: facility.name })),
              hint: "Optional. A facility cannot be double-booked.",
            },
          ]}
          onSubmit={async (values) => {
            const event = await schedule.mutateAsync(values);
            setScheduling(false);
            // A shortfall does not block scheduling, but the coach must see it before the session.
            if (event.warnings?.length) {
              setEquipmentWarnings(event.warnings);
              return;
            }
            router.push(`/calendar?focus=${event.id}`);
          }}
        />
      </Modal>

      <Modal
        title="How did the session go?"
        description="What actually happened becomes context for the next recommendation."
        open={feedbackOpen}
        onOpenChange={setFeedbackOpen}
      >
        <DataForm
          submitLabel="Save feedback"
          pending={feedback.isPending}
          error={feedback.error}
          initial={{
            attendance: String(session.data.player_count),
            actual_duration: String(session.data.duration_minutes),
            rpe: "5", objective_achieved: "yes",
          }}
          fields={[
            { name: "attendance", label: "Players present", type: "number", required: true, min: 0, max: 100 },
            { name: "actual_duration", label: "Actual duration (minutes)", type: "number", required: true, min: 1, max: 600 },
            { name: "rpe", label: "Perceived exertion (1-10)", type: "number", required: true, min: 1, max: 10 },
            {
              name: "objective_achieved", label: "Objective achieved", type: "select", required: true,
              options: [{ value: "yes", label: "Yes" }, { value: "no", label: "Not yet" }],
            },
            { name: "notes", label: "What worked, what did not", type: "textarea" },
          ]}
          onSubmit={async (values) => { await feedback.mutateAsync(values); setFeedbackOpen(false); }}
        />
      </Modal>
      {(update.error || schedule.error || feedback.error) && (
        <p className="muted small">{errorMessage(update.error || schedule.error || feedback.error)}</p>
      )}
    </>
  );
}
