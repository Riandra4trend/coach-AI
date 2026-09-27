"use client";

import { useId, useState, type FormEvent } from "react";
import { addDays, daysBetween, isDate, limits, listLines, weeklyBlocks, type BlockInput } from "../../lib/curriculum";
import { ActionError } from "./common";

export type CreateBody = {
  title: string; description: string; start_date: string; end_date: string; development_objectives: string[];
  sessions_per_week: number; focus: string; notes: string; blocks: BlockInput[];
};

/** A coach-authored curriculum. Weekly blocks give the coach a timeline to fill in on the detail page. */
export function CreateForm({ initial, pending, error, onSubmit }: {
  initial: { start_date: string; sessions_per_week: number };
  pending: boolean; error: unknown; onSubmit: (body: CreateBody) => void;
}) {
  const id = useId();
  const [values, setValues] = useState({
    title: "", description: "", start_date: initial.start_date, end_date: addDays(initial.start_date, 41),
    sessions_per_week: String(initial.sessions_per_week), focus: "", objectives: "", notes: "",
  });
  const [weekly, setWeekly] = useState(true);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const set = (name: keyof typeof values) => (value: string) => setValues((current) => ({ ...current, [name]: value }));

  const validDates = isDate(values.start_date) && isDate(values.end_date) && daysBetween(values.start_date, values.end_date) >= 0;
  const blockCount = validDates && weekly ? Math.ceil((daysBetween(values.start_date, values.end_date) + 1) / 7) : 0;

  function submit(event: FormEvent) {
    event.preventDefault();
    const found: Record<string, string> = {};
    const perWeek = Number(values.sessions_per_week);
    const objectives = listLines(values.objectives);
    if (!values.title.trim()) found.title = "Title is required.";
    else if (values.title.trim().length > limits.title) found.title = `Keep the title under ${limits.title} characters.`;
    if (values.description.trim().length > limits.description) found.description = `Keep the description under ${limits.description} characters.`;
    if (!isDate(values.start_date)) found.start_date = "Choose the first day.";
    if (!isDate(values.end_date)) found.end_date = "Choose the last day.";
    else if (isDate(values.start_date) && daysBetween(values.start_date, values.end_date) < 0) found.end_date = "The end date must be on or after the start date.";
    else if (isDate(values.start_date) && daysBetween(values.start_date, values.end_date) + 1 > limits.spanDays) found.end_date = "A curriculum can span at most 53 weeks. Split a longer plan into seasons.";
    if (!Number.isInteger(perWeek) || perWeek < 1 || perWeek > 7) found.sessions_per_week = "Enter a whole number from 1 to 7.";
    if (objectives.length > limits.objectives) found.objectives = `List at most ${limits.objectives} objectives.`;
    else if (objectives.some((item) => item.length > limits.objective)) found.objectives = `Keep each objective under ${limits.objective} characters.`;
    if (values.focus.trim().length > limits.focus) found.focus = `Keep the focus under ${limits.focus} characters.`;
    if (values.notes.trim().length > limits.notes) found.notes = `Keep the notes under ${limits.notes} characters.`;
    setErrors(found);
    if (Object.keys(found).length) return;
    onSubmit({
      title: values.title.trim(), description: values.description.trim(), start_date: values.start_date, end_date: values.end_date,
      development_objectives: objectives, sessions_per_week: perWeek, focus: values.focus.trim(), notes: values.notes.trim(),
      blocks: weekly ? weeklyBlocks(values.start_date, values.end_date) : [],
    });
  }

  const field = (name: string) => ({ id: `${id}-${name}`, "aria-invalid": !!errors[name], "aria-describedby": `${id}-${name}-help`, disabled: pending });
  const help = (name: string, hint?: string) => (
    <div id={`${id}-${name}-help`}>
      {errors[name] ? <p className="field-error">{errors[name]}</p> : hint ? <p className="field-hint">{hint}</p> : null}
    </div>
  );

  return (
    <form className="form-stack" onSubmit={submit} noValidate>
      <div className="form-grid">
        <div className="field span-full">
          <label htmlFor={`${id}-title`}>Title<span aria-hidden="true"> *</span></label>
          <input {...field("title")} value={values.title} onChange={(event) => set("title")(event.target.value)} required />
          {help("title", "For example: Autumn passing block")}
        </div>
        <div className="field">
          <label htmlFor={`${id}-start_date`}>Start date<span aria-hidden="true"> *</span></label>
          <input type="date" {...field("start_date")} value={values.start_date} onChange={(event) => set("start_date")(event.target.value)} required />
          {help("start_date")}
        </div>
        <div className="field">
          <label htmlFor={`${id}-end_date`}>End date<span aria-hidden="true"> *</span></label>
          <input type="date" {...field("end_date")} value={values.end_date} min={values.start_date} onChange={(event) => set("end_date")(event.target.value)} required />
          {help("end_date")}
        </div>
        <div className="field">
          <label htmlFor={`${id}-sessions_per_week`}>Sessions per week</label>
          <input type="number" inputMode="numeric" min={1} max={7} {...field("sessions_per_week")} value={values.sessions_per_week} onChange={(event) => set("sessions_per_week")(event.target.value)} />
          {help("sessions_per_week", "Defaults to the team's training days.")}
        </div>
        <div className="field span-full">
          <label htmlFor={`${id}-focus`}>Focus</label>
          <input {...field("focus")} value={values.focus} onChange={(event) => set("focus")(event.target.value)} />
          {help("focus", "Optional. The theme that runs through the whole plan.")}
        </div>
        <div className="field span-full">
          <label htmlFor={`${id}-description`}>Description</label>
          <textarea rows={3} {...field("description")} value={values.description} onChange={(event) => set("description")(event.target.value)} />
          {help("description")}
        </div>
        <div className="field span-full">
          <label htmlFor={`${id}-objectives`}>Development objectives</label>
          <textarea rows={3} {...field("objectives")} value={values.objectives} onChange={(event) => set("objectives")(event.target.value)} />
          {help("objectives", "One per line: what players will be able to do by the end.")}
        </div>
        <div className="field span-full">
          <label htmlFor={`${id}-notes`}>Notes</label>
          <textarea rows={2} {...field("notes")} value={values.notes} onChange={(event) => set("notes")(event.target.value)} />
          {help("notes")}
        </div>
      </div>
      <label className="check" htmlFor={`${id}-weekly`}>
        <input id={`${id}-weekly`} type="checkbox" checked={weekly} onChange={(event) => setWeekly(event.target.checked)} disabled={pending} />
        <span>
          Split into weekly blocks{blockCount > 0 && ` (${blockCount} ${blockCount === 1 ? "block" : "blocks"})`}. You fill in each
          week&apos;s focus and sessions after saving.
        </span>
      </label>
      <ActionError error={error} />
      <div className="actions">
        <button className="button" type="submit" disabled={pending}>{pending ? "Saving…" : "Create draft curriculum"}</button>
      </div>
    </form>
  );
}
