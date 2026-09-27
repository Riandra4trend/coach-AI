"use client";

import { useFieldArray, useForm } from "react-hook-form";
import { useId } from "react";
import { Plus, Trash2 } from "lucide-react";
import { lines } from "../lib/api";
import type { Activity, Equipment, TrainingPlan } from "../lib/types";
import { ErrorNotice } from "./ui";

export function PlanView({ plan }: { plan: TrainingPlan }) {
  return (
    <div className="stack">
      <div className="timeline">
        {plan.activities.map((activity, index) => (
          <span key={`${activity.title}-${index}`}>{index + 1}. {activity.title} · {activity.duration_minutes} min</span>
        ))}
      </div>
      <div className="card">
        <h3>Why this session</h3>
        <p className="muted" style={{ marginTop: 4 }}>{plan.why_this_session}</p>
      </div>
      {plan.activities.map((activity, index) => (
        <article className="activity" key={`${activity.title}-${index}`}>
          <header>
            <h3>{index + 1}. {activity.title}</h3>
            <span className="badge">{activity.duration_minutes} min</span>
          </header>
          <p className="small"><strong>Objective:</strong> {activity.objective}</p>
          <p className="small"><strong>Setup:</strong> {activity.setup}</p>
          {activity.rules.length > 0 && <><p className="small" style={{ marginTop: 6 }}><strong>Rules</strong></p><ul>{activity.rules.map((rule) => <li key={rule}>{rule}</li>)}</ul></>}
          {activity.coaching_points.length > 0 && <><p className="small" style={{ marginTop: 6 }}><strong>Coaching points</strong></p><ul>{activity.coaching_points.map((point) => <li key={point}>{point}</li>)}</ul></>}
          {activity.progressions.length > 0 && <><p className="small" style={{ marginTop: 6 }}><strong>Progression</strong></p><ul>{activity.progressions.map((item) => <li key={item}>{item}</li>)}</ul></>}
          {activity.regressions.length > 0 && <><p className="small" style={{ marginTop: 6 }}><strong>Regression</strong></p><ul>{activity.regressions.map((item) => <li key={item}>{item}</li>)}</ul></>}
          {activity.equipment.length > 0 && (
            <p className="small" style={{ marginTop: 6 }}>
              <strong>Equipment:</strong> {activity.equipment.map((item) => `${item.quantity} × ${item.name}`).join(", ")}
            </p>
          )}
        </article>
      ))}
      <div className="grid two">
        <div className="card">
          <h3>Session equipment</h3>
          {plan.equipment.length === 0 ? <p className="muted small">No equipment required.</p> : (
            <ul style={{ margin: "6px 0 0", paddingLeft: 18 }}>
              {plan.equipment.map((item) => <li key={item.name} className="small">{item.quantity} × {item.name}</li>)}
            </ul>
          )}
        </div>
        <div className="card">
          <h3>Success metrics</h3>
          {plan.success_metrics.length === 0 ? <p className="muted small">None recorded.</p> : (
            <ul style={{ margin: "6px 0 0", paddingLeft: 18 }}>
              {plan.success_metrics.map((metric) => <li key={metric} className="small">{metric}</li>)}
            </ul>
          )}
        </div>
      </div>
    </div>
  );
}

type ActivityForm = {
  title: string; duration_minutes: string; objective: string; setup: string;
  rules: string; coaching_points: string; progressions: string; regressions: string; equipment: string;
};
type PlanForm = {
  title: string; primary_objective: string; training_load: string; player_count: string;
  why_this_session: string; success_metrics: string; activities: ActivityForm[];
};

function parseEquipment(value: string): Equipment[] {
  const items: Equipment[] = [];
  for (const line of lines(value)) {
    const match = /^(\d+)\s*[x×]?\s+(.+)$/i.exec(line);
    if (!match) continue;
    const name = match[2].trim().toLowerCase();
    const quantity = Number(match[1]);
    const existing = items.find((item) => item.name === name);
    if (existing) existing.quantity = Math.max(existing.quantity, quantity);
    else items.push({ name, quantity });
  }
  return items;
}

const emptyActivity: ActivityForm = {
  title: "", duration_minutes: "15", objective: "", setup: "",
  rules: "", coaching_points: "", progressions: "", regressions: "", equipment: "",
};

function toForm(plan?: TrainingPlan): PlanForm {
  if (!plan) {
    return {
      title: "", primary_objective: "", training_load: "MEDIUM", player_count: "14",
      why_this_session: "", success_metrics: "", activities: [{ ...emptyActivity }],
    };
  }
  return {
    title: plan.title,
    primary_objective: plan.primary_objective,
    training_load: plan.training_load,
    player_count: String(plan.player_count),
    why_this_session: plan.why_this_session,
    success_metrics: plan.success_metrics.join("\n"),
    activities: plan.activities.map((activity: Activity) => ({
      title: activity.title,
      duration_minutes: String(activity.duration_minutes),
      objective: activity.objective,
      setup: activity.setup,
      rules: activity.rules.join("\n"),
      coaching_points: activity.coaching_points.join("\n"),
      progressions: activity.progressions.join("\n"),
      regressions: activity.regressions.join("\n"),
      equipment: activity.equipment.map((item) => `${item.quantity} ${item.name}`).join("\n"),
    })),
  };
}

/**
 * The editor derives session duration and total equipment from the activities, so a coach
 * cannot accidentally save a plan whose parts do not add up to the whole.
 */
export function PlanEditor({ plan, submitLabel, pending, error, onSubmit }: {
  plan?: TrainingPlan;
  submitLabel: string;
  pending?: boolean;
  error?: unknown;
  onSubmit: (plan: TrainingPlan) => Promise<void>;
}) {
  const id = useId();
  const { register, control, handleSubmit, watch, formState: { errors, isSubmitting } } =
    useForm<PlanForm>({ defaultValues: toForm(plan) });
  const activities = useFieldArray({ control, name: "activities" });
  const watched = watch("activities");
  const total = (watched ?? []).reduce((sum, activity) => sum + (Number(activity?.duration_minutes) || 0), 0);

  const submit = handleSubmit(async (values) => {
    const built: Activity[] = values.activities.map((activity) => ({
      title: activity.title.trim(),
      duration_minutes: Number(activity.duration_minutes) || 0,
      objective: activity.objective.trim(),
      setup: activity.setup.trim(),
      rules: lines(activity.rules),
      coaching_points: lines(activity.coaching_points),
      progressions: lines(activity.progressions),
      regressions: lines(activity.regressions),
      equipment: parseEquipment(activity.equipment),
    }));
    const equipment: Equipment[] = [];
    for (const activity of built) {
      for (const item of activity.equipment) {
        const existing = equipment.find((entry) => entry.name === item.name);
        if (existing) existing.quantity = Math.max(existing.quantity, item.quantity);
        else equipment.push({ ...item });
      }
    }
    await onSubmit({
      title: values.title.trim(),
      primary_objective: values.primary_objective.trim(),
      duration_minutes: built.reduce((sum, activity) => sum + activity.duration_minutes, 0),
      training_load: values.training_load as TrainingPlan["training_load"],
      player_count: Number(values.player_count) || 0,
      why_this_session: values.why_this_session.trim(),
      activities: built,
      equipment,
      success_metrics: lines(values.success_metrics),
      source_ids: plan?.source_ids ?? [],
    });
  });

  return (
    <form className="form-stack" onSubmit={submit}>
      <div className="form-grid">
        <div className="field span-full">
          <label htmlFor={`${id}-title`}>Session title *</label>
          <input id={`${id}-title`} {...register("title", { required: true })} aria-invalid={!!errors.title} />
          {errors.title && <p className="field-error">A session title is required.</p>}
        </div>
        <div className="field span-full">
          <label htmlFor={`${id}-objective`}>Primary objective *</label>
          <input id={`${id}-objective`} {...register("primary_objective", { required: true })} aria-invalid={!!errors.primary_objective} />
          {errors.primary_objective && <p className="field-error">Describe what this session is for.</p>}
        </div>
        <div className="field">
          <label htmlFor={`${id}-load`}>Training load</label>
          <select id={`${id}-load`} {...register("training_load")}>
            <option value="RECOVERY">Recovery</option>
            <option value="LOW">Low</option>
            <option value="MEDIUM">Medium</option>
            <option value="HIGH">High</option>
          </select>
        </div>
        <div className="field">
          <label htmlFor={`${id}-players`}>Player count *</label>
          <input id={`${id}-players`} type="number" min={1} max={60} {...register("player_count", { required: true, min: 1, max: 60 })} aria-invalid={!!errors.player_count} />
          {errors.player_count && <p className="field-error">Enter between 1 and 60 players.</p>}
        </div>
        <div className="field">
          <label htmlFor={`${id}-duration`}>Session length</label>
          <input id={`${id}-duration`} value={`${total} min`} readOnly aria-describedby={`${id}-duration-help`} />
          <p className="field-hint" id={`${id}-duration-help`}>Added up from the activities below.</p>
        </div>
        <div className="field span-full">
          <label htmlFor={`${id}-why`}>Why this session *</label>
          <textarea id={`${id}-why`} rows={3} {...register("why_this_session", { required: true })} aria-invalid={!!errors.why_this_session} />
          {errors.why_this_session && <p className="field-error">Connect the session to an observed problem.</p>}
        </div>
        <div className="field span-full">
          <label htmlFor={`${id}-metrics`}>Success metrics</label>
          <textarea id={`${id}-metrics`} rows={2} {...register("success_metrics")} />
          <p className="field-hint">One per line. What you will look for during the session.</p>
        </div>
      </div>

      <div className="between"><h3>Activities</h3><span className="badge">{total} min total</span></div>
      {activities.fields.map((field, index) => (
        <div className="activity" key={field.id}>
          <header>
            <h3>Activity {index + 1}</h3>
            <button
              className="button secondary small"
              type="button"
              onClick={() => activities.remove(index)}
              disabled={activities.fields.length === 1}
              aria-label={`Remove activity ${index + 1}`}
            >
              <Trash2 size={14} /> Remove
            </button>
          </header>
          <div className="form-grid">
            <div className="field">
              <label htmlFor={`${id}-a${index}-title`}>Title *</label>
              <input id={`${id}-a${index}-title`} {...register(`activities.${index}.title` as const, { required: true })} />
            </div>
            <div className="field">
              <label htmlFor={`${id}-a${index}-duration`}>Minutes *</label>
              <input id={`${id}-a${index}-duration`} type="number" min={1} max={120} {...register(`activities.${index}.duration_minutes` as const, { required: true })} />
            </div>
            <div className="field span-full">
              <label htmlFor={`${id}-a${index}-objective`}>Objective *</label>
              <input id={`${id}-a${index}-objective`} {...register(`activities.${index}.objective` as const, { required: true })} />
            </div>
            <div className="field span-full">
              <label htmlFor={`${id}-a${index}-setup`}>Setup *</label>
              <textarea id={`${id}-a${index}-setup`} rows={2} {...register(`activities.${index}.setup` as const, { required: true })} />
              <p className="field-hint">Area size, organisation and numbers.</p>
            </div>
            <div className="field">
              <label htmlFor={`${id}-a${index}-rules`}>Rules</label>
              <textarea id={`${id}-a${index}-rules`} rows={2} {...register(`activities.${index}.rules` as const)} />
              <p className="field-hint">One per line.</p>
            </div>
            <div className="field">
              <label htmlFor={`${id}-a${index}-points`}>Coaching points</label>
              <textarea id={`${id}-a${index}-points`} rows={2} {...register(`activities.${index}.coaching_points` as const)} />
              <p className="field-hint">One per line.</p>
            </div>
            <div className="field">
              <label htmlFor={`${id}-a${index}-progressions`}>Progressions</label>
              <textarea id={`${id}-a${index}-progressions`} rows={2} {...register(`activities.${index}.progressions` as const)} />
            </div>
            <div className="field">
              <label htmlFor={`${id}-a${index}-regressions`}>Regressions</label>
              <textarea id={`${id}-a${index}-regressions`} rows={2} {...register(`activities.${index}.regressions` as const)} />
            </div>
            <div className="field span-full">
              <label htmlFor={`${id}-a${index}-equipment`}>Equipment</label>
              <textarea id={`${id}-a${index}-equipment`} rows={2} {...register(`activities.${index}.equipment` as const)} />
              <p className="field-hint">One per line as quantity then item, for example: 12 cones</p>
            </div>
          </div>
        </div>
      ))}
      <div className="actions">
        <button className="button secondary" type="button" onClick={() => activities.append({ ...emptyActivity })}>
          <Plus size={15} /> Add activity
        </button>
      </div>
      <ErrorNotice error={error} />
      <div className="actions">
        <button className="button" type="submit" disabled={pending || isSubmitting || total === 0}>
          {pending || isSubmitting ? "Saving…" : submitLabel}
        </button>
      </div>
    </form>
  );
}
