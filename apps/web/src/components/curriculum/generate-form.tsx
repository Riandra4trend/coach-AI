"use client";

import { useId, useState, type FormEvent } from "react";
import { isDate, lengthOptions, limits } from "../../lib/curriculum";
import { AIError, Progress } from "./common";

export type GenerateBody = {
  length: string; start_date: string; sessions_per_week: number; focus: string; title: string; notes: string;
};

/** The server's minimum for the focus, which it counts in UTF-8 bytes: "传球" is two characters but six bytes. */
export function focusFits(focus: string): boolean {
  return new TextEncoder().encode(focus.trim()).length >= 3;
}

/**
 * Asks the assistant for a curriculum. The server sets every date from the start date and
 * validates the draft; generation can take several minutes, so the pending state says so.
 */
export function GenerateForm({ initial, pending, error, gemini, onSubmit }: {
  /** `length`, `focus` and `notes` come from a suggestion of the AI coach when the dialog opens from one. */
  initial: { start_date: string; sessions_per_week: number; length?: string; focus?: string; notes?: string };
  pending: boolean; error: unknown; gemini: boolean;
  onSubmit: (body: GenerateBody) => void;
}) {
  const id = useId();
  const [values, setValues] = useState({
    length: initial.length ?? "6_WEEKS", start_date: initial.start_date, sessions_per_week: String(initial.sessions_per_week),
    focus: initial.focus ?? "", title: "", notes: initial.notes ?? "",
  });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const set = (name: keyof typeof values) => (value: string) => setValues((current) => ({ ...current, [name]: value }));

  function submit(event: FormEvent) {
    event.preventDefault();
    const found: Record<string, string> = {};
    const perWeek = Number(values.sessions_per_week);
    if (!isDate(values.start_date)) found.start_date = "Choose the first day of the curriculum.";
    if (!Number.isInteger(perWeek) || perWeek < 1 || perWeek > 7) found.sessions_per_week = "Enter a whole number from 1 to 7.";
    if (!focusFits(values.focus)) found.focus = "Describe the focus in a few words, for example \"passing and build-up\".";
    if (values.focus.trim().length > 500) found.focus = "Keep the focus under 500 characters.";
    if (values.title.trim().length > limits.title) found.title = `Keep the title under ${limits.title} characters.`;
    if (values.notes.trim().length > limits.notes) found.notes = `Keep the notes under ${limits.notes} characters.`;
    setErrors(found);
    if (Object.keys(found).length) return;
    onSubmit({
      length: values.length, start_date: values.start_date, sessions_per_week: perWeek,
      focus: values.focus.trim(), title: values.title.trim(), notes: values.notes.trim(),
    });
  }

  const field = (name: keyof typeof values) => ({
    id: `${id}-${name}`,
    "aria-invalid": !!errors[name],
    "aria-describedby": `${id}-${name}-help`,
    disabled: pending,
  });
  const help = (name: string, hint?: string) => (
    <div id={`${id}-${name}-help`}>
      {errors[name] ? <p className="field-error">{errors[name]}</p> : hint ? <p className="field-hint">{hint}</p> : null}
    </div>
  );

  return (
    <form className="form-stack" onSubmit={submit} noValidate>
      {!gemini && (
        <p className="notice warning">
          The AI assistant is not configured on this server (GEMINI_API_KEY is not set). Create the curriculum manually instead.
        </p>
      )}
      <div className="form-grid">
        <div className="field">
          <label htmlFor={`${id}-length`}>Length</label>
          <select {...field("length")} value={values.length} onChange={(event) => set("length")(event.target.value)}>
            {lengthOptions.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
          </select>
          {help("length", "Short plans use one block per week.")}
        </div>
        <div className="field">
          <label htmlFor={`${id}-start_date`}>Start date<span aria-hidden="true"> *</span></label>
          <input type="date" {...field("start_date")} value={values.start_date} onChange={(event) => set("start_date")(event.target.value)} required />
          {help("start_date", "Within the last four weeks or the next year.")}
        </div>
        <div className="field">
          <label htmlFor={`${id}-sessions_per_week`}>Sessions per week</label>
          <input type="number" inputMode="numeric" min={1} max={7} {...field("sessions_per_week")} value={values.sessions_per_week} onChange={(event) => set("sessions_per_week")(event.target.value)} />
          {help("sessions_per_week", "Defaults to the team's training days.")}
        </div>
        <div className="field span-full">
          <label htmlFor={`${id}-focus`}>Focus<span aria-hidden="true"> *</span></label>
          <input {...field("focus")} value={values.focus} onChange={(event) => set("focus")(event.target.value)} placeholder="For example: passing and build-up from the back" required />
          {help("focus")}
        </div>
        <div className="field span-full">
          <label htmlFor={`${id}-title`}>Title</label>
          <input {...field("title")} value={values.title} onChange={(event) => set("title")(event.target.value)} />
          {help("title", "Optional. Leave blank to let the assistant name it.")}
        </div>
        <div className="field span-full">
          <label htmlFor={`${id}-notes`}>Notes for the assistant</label>
          <textarea rows={3} {...field("notes")} value={values.notes} onChange={(event) => set("notes")(event.target.value)} />
          {help("notes", "Optional. For example: two new players, a tournament in week 5, pitch only half available.")}
        </div>
      </div>
      {pending && (
        <Progress>
          Drafting a curriculum from your team data and the knowledge library… This can take up to four minutes. You can
          close this dialog; the result appears on the Curriculum page when it is ready.
        </Progress>
      )}
      <AIError error={error} fallback="You can still create a curriculum manually." />
      <div className="actions">
        <button className="button" type="submit" disabled={pending || !gemini}>{pending ? "Drafting…" : "Draft curriculum"}</button>
      </div>
    </form>
  );
}
