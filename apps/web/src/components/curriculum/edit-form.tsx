"use client";

import { useId, useState, type FormEvent } from "react";
import {
  addDays, daysBetween, emptyBlock, focusAreas, formatRange, isDate, limits, listLines, trainingLoads,
  type BlockInput, type CurriculumDetail, type LinkedSession, type Outline, type TrainingLoad,
} from "../../lib/curriculum";
import { ActionError } from "./common";

export type PatchBody = {
  version: number; title: string; description: string; start_date: string; end_date: string;
  development_objectives: string[]; sessions_per_week: number; focus: string; rationale: string; notes: string;
  blocks: BlockInput[];
};

type EditBlock = Omit<BlockInput, "success_indicators"> & {
  key: string; indicators: string; sessions: LinkedSession[];
};

let nextKey = 0;
const newKey = () => `new-${++nextKey}`;

// A block with a scheduled or completed session is on the calendar: it cannot be removed, and
// while the curriculum is active its dates are fixed (planEdit on the server).
const locked = (block: EditBlock) => block.sessions.some((session) => session.status === "SCHEDULED" || session.status === "COMPLETED");

/**
 * Edits a curriculum in place. The form keeps the version it opened with, so a save after
 * someone else's change is rejected with 409 instead of overwriting their work.
 */
export function EditForm({ detail, canApprove, pending, error, onSave, onCancel, onReload }: {
  detail: CurriculumDetail; canApprove: boolean; pending: boolean; error: unknown;
  onSave: (body: PatchBody) => void; onCancel: () => void; onReload: () => void;
}) {
  const id = useId();
  const active = detail.status === "ACTIVE";
  // Adding, removing or moving blocks, and changing dates, alters what was approved.
  const structural = !active || canApprove;
  const [values, setValues] = useState({
    title: detail.title, description: detail.description, start_date: detail.start_date, end_date: detail.end_date,
    sessions_per_week: String(detail.sessions_per_week), focus: detail.focus, rationale: detail.rationale, notes: detail.notes,
    objectives: detail.development_objectives.join("\n"),
  });
  const [blocks, setBlocks] = useState<EditBlock[]>(() => detail.blocks.map((block) => ({
    key: block.id, id: block.id, title: block.title, start_date: block.start_date, end_date: block.end_date,
    technical_focus: block.technical_focus, tactical_focus: block.tactical_focus, physical_focus: block.physical_focus,
    psychological_focus: block.psychological_focus, social_focus: block.social_focus,
    session_outlines: block.session_outlines.map((outline) => ({ ...outline })), assessment: block.assessment,
    indicators: block.success_indicators.join("\n"), sessions: block.sessions,
  })));
  const [problems, setProblems] = useState<string[]>([]);
  // The version this form opened with; a background refetch must not silently move it forward.
  const [baseVersion] = useState(detail.version);
  const set = (name: keyof typeof values) => (value: string) => setValues((current) => ({ ...current, [name]: value }));
  const setBlock = (key: string, change: Partial<EditBlock>) => setBlocks((current) => current.map((block) => block.key === key ? { ...block, ...change } : block));
  const setOutline = (key: string, index: number, change: Partial<Outline>) => setBlocks((current) => current.map((block) => block.key !== key ? block : {
    ...block, session_outlines: block.session_outlines.map((outline, position) => position === index ? { ...outline, ...change } : outline),
  }));

  function addBlock() {
    const last = blocks[blocks.length - 1];
    const start = last && isDate(last.end_date) ? addDays(last.end_date, 1) : values.start_date;
    const end = isDate(values.end_date) && daysBetween(addDays(start, 6), values.end_date) < 0 ? values.end_date : addDays(start, 6);
    const created = emptyBlock(`Block ${blocks.length + 1}`, start, daysBetween(start, end) < 0 ? start : end);
    setBlocks((current) => [...current, { ...created, key: newKey(), indicators: "", sessions: [] }]);
  }

  function validate(): string[] {
    const found: string[] = [];
    const title = values.title.trim();
    if (!title) found.push("Title is required.");
    if (title.length > limits.title) found.push(`Keep the title under ${limits.title} characters.`);
    if (values.description.trim().length > limits.description) found.push(`Keep the description under ${limits.description} characters.`);
    const perWeek = Number(values.sessions_per_week);
    if (!Number.isInteger(perWeek) || perWeek < 1 || perWeek > 7) found.push("Sessions per week must be a whole number from 1 to 7.");
    const objectives = listLines(values.objectives);
    if (objectives.length > limits.objectives) found.push(`List at most ${limits.objectives} development objectives.`);
    if (objectives.some((item) => item.length > limits.objective)) found.push(`Keep each development objective under ${limits.objective} characters.`);
    if (!isDate(values.start_date) || !isDate(values.end_date)) found.push("Choose both curriculum dates.");
    else if (daysBetween(values.start_date, values.end_date) < 0) found.push("The curriculum's end date must be on or after its start date.");
    else if (daysBetween(values.start_date, values.end_date) + 1 > limits.spanDays) found.push("A curriculum can span at most 53 weeks. Split a longer plan into seasons.");
    if (blocks.length > limits.blocks) found.push(`A curriculum can have at most ${limits.blocks} blocks.`);
    blocks.forEach((block, index) => {
      const label = `Block ${index + 1}${block.title.trim() ? ` ("${block.title.trim()}")` : ""}`;
      if (!block.title.trim()) found.push(`${label}: the title is required.`);
      if (!isDate(block.start_date) || !isDate(block.end_date)) { found.push(`${label}: choose both dates.`); return; }
      if (daysBetween(block.start_date, block.end_date) < 0) found.push(`${label} ends before it starts.`);
      if (isDate(values.start_date) && isDate(values.end_date) && (daysBetween(values.start_date, block.start_date) < 0 || daysBetween(block.end_date, values.end_date) < 0)) {
        found.push(`${label} runs outside the curriculum's dates.`);
      }
      const previous = blocks[index - 1];
      if (previous && isDate(previous.end_date) && daysBetween(previous.end_date, block.start_date) <= 0) {
        found.push(`${label} starts before block ${index} ends. Blocks follow each other without overlapping.`);
      }
      if (block.session_outlines.length > limits.outlines) found.push(`${label}: at most ${limits.outlines} session outlines.`);
      block.session_outlines.forEach((outline, position) => {
        if (!outline.title.trim()) found.push(`${label}, outline ${position + 1}: the title is required.`);
      });
      for (const area of focusAreas) if (block[area.key].trim().length > limits.focus) found.push(`${label}: keep the ${area.label.toLowerCase()} focus under ${limits.focus} characters.`);
    });
    return found;
  }

  function submit(event: FormEvent) {
    event.preventDefault();
    const found = validate();
    setProblems(found);
    if (found.length) return;
    onSave({
      version: baseVersion, title: values.title.trim(), description: values.description.trim(),
      start_date: values.start_date, end_date: values.end_date, development_objectives: listLines(values.objectives),
      sessions_per_week: Number(values.sessions_per_week), focus: values.focus.trim(), rationale: values.rationale.trim(), notes: values.notes.trim(),
      blocks: blocks.map((block) => ({
        ...(block.id ? { id: block.id } : {}),
        title: block.title.trim(), start_date: block.start_date, end_date: block.end_date,
        technical_focus: block.technical_focus.trim(), tactical_focus: block.tactical_focus.trim(), physical_focus: block.physical_focus.trim(),
        psychological_focus: block.psychological_focus.trim(), social_focus: block.social_focus.trim(),
        session_outlines: block.session_outlines.map((outline) => ({ title: outline.title.trim(), objective: outline.objective.trim(), training_load: outline.training_load })),
        assessment: block.assessment.trim(), success_indicators: listLines(block.indicators),
      })),
    });
  }

  const input = (name: string) => ({ id: `${id}-${name}`, disabled: pending });

  return (
    <form className="form-stack" onSubmit={submit} noValidate aria-label="Edit curriculum">
      {active && (
        <p className="notice">
          This curriculum is active. Text edits are saved straight away.{" "}
          {canApprove
            ? "Changing dates or adding and removing blocks changes what was approved; blocks with sessions on the calendar keep their dates."
            : "Dates and the block list stay as approved: changing them needs the training:approve permission."}
        </p>
      )}
      <section className="card form-stack">
        <h2>Curriculum</h2>
        <div className="form-grid">
          <div className="field span-full">
            <label htmlFor={`${id}-title`}>Title<span aria-hidden="true"> *</span></label>
            <input {...input("title")} value={values.title} onChange={(event) => set("title")(event.target.value)} required />
          </div>
          <div className="field">
            <label htmlFor={`${id}-start`}>Start date</label>
            <input type="date" {...input("start")} value={values.start_date} onChange={(event) => set("start_date")(event.target.value)} disabled={pending || !structural} />
          </div>
          <div className="field">
            <label htmlFor={`${id}-end`}>End date</label>
            <input type="date" {...input("end")} value={values.end_date} min={values.start_date} onChange={(event) => set("end_date")(event.target.value)} disabled={pending || !structural} />
          </div>
          <div className="field">
            <label htmlFor={`${id}-per-week`}>Sessions per week</label>
            <input type="number" inputMode="numeric" min={1} max={7} {...input("per-week")} value={values.sessions_per_week} onChange={(event) => set("sessions_per_week")(event.target.value)} />
          </div>
          <div className="field span-full">
            <label htmlFor={`${id}-focus`}>Focus</label>
            <input {...input("focus")} value={values.focus} onChange={(event) => set("focus")(event.target.value)} />
          </div>
          <div className="field span-full">
            <label htmlFor={`${id}-description`}>Description</label>
            <textarea rows={3} {...input("description")} value={values.description} onChange={(event) => set("description")(event.target.value)} />
          </div>
          <div className="field span-full">
            <label htmlFor={`${id}-objectives`}>Development objectives</label>
            <textarea rows={4} {...input("objectives")} aria-describedby={`${id}-objectives-hint`} value={values.objectives} onChange={(event) => set("objectives")(event.target.value)} />
            <p className="field-hint" id={`${id}-objectives-hint`}>One per line.</p>
          </div>
          <div className="field span-full">
            <label htmlFor={`${id}-rationale`}>Rationale</label>
            <textarea rows={3} {...input("rationale")} value={values.rationale} onChange={(event) => set("rationale")(event.target.value)} />
          </div>
          <div className="field span-full">
            <label htmlFor={`${id}-notes`}>Notes</label>
            <textarea rows={2} {...input("notes")} value={values.notes} onChange={(event) => set("notes")(event.target.value)} />
          </div>
        </div>
      </section>

      <section className="stack" aria-labelledby={`${id}-blocks`}>
        <h2 id={`${id}-blocks`}>Blocks</h2>
        {blocks.length === 0 && <p className="muted small">No blocks yet. Add the first block to give the curriculum a timeline.</p>}
        {blocks.map((block, index) => {
          const fixed = locked(block);
          const datesLocked = !structural || (active && fixed);
          const prefix = `${id}-b${index}`;
          return (
            <fieldset className="edit-block" key={block.key}>
              <legend>Block {index + 1}: {block.title || "untitled"}{isDate(block.start_date) && isDate(block.end_date) && daysBetween(block.start_date, block.end_date) >= 0 ? ` · ${formatRange(block.start_date, block.end_date)}` : ""}</legend>
              <div className="form-grid">
                <div className="field span-full">
                  <label htmlFor={`${prefix}-title`}>Block title</label>
                  <input id={`${prefix}-title`} disabled={pending} value={block.title} onChange={(event) => setBlock(block.key, { title: event.target.value })} />
                </div>
                <div className="field">
                  <label htmlFor={`${prefix}-start`}>Starts</label>
                  <input id={`${prefix}-start`} type="date" disabled={pending || datesLocked} value={block.start_date} onChange={(event) => setBlock(block.key, { start_date: event.target.value })} />
                </div>
                <div className="field">
                  <label htmlFor={`${prefix}-end`}>Ends</label>
                  <input id={`${prefix}-end`} type="date" disabled={pending || datesLocked} min={block.start_date} value={block.end_date} onChange={(event) => setBlock(block.key, { end_date: event.target.value })} />
                </div>
                {focusAreas.map((area) => (
                  <div className="field" key={area.key}>
                    <label htmlFor={`${prefix}-${area.key}`}>{area.label} focus</label>
                    <textarea id={`${prefix}-${area.key}`} rows={2} disabled={pending} value={block[area.key]} onChange={(event) => setBlock(block.key, { [area.key]: event.target.value } as Partial<EditBlock>)} />
                  </div>
                ))}
              </div>
              {active && fixed && <p className="field-hint">This block has sessions on the calendar, so its dates are fixed while the curriculum is active.</p>}

              <div className="stack">
                <h3>Session outlines</h3>
                {block.session_outlines.length === 0 && <p className="muted small">No outlines. Each outline is one planned session you can draft or link later.</p>}
                {block.session_outlines.map((outline, position) => {
                  // Links point at outline positions, so an outline is removable only when no linked
                  // session sits at or after it; otherwise later links would point at the wrong outline.
                  const pinned = block.sessions.some((session) => session.outline_index !== null && session.outline_index >= position);
                  const outlineId = `${prefix}-o${position}`;
                  return (
                    <div className="edit-outline" key={position}>
                      <div className="field">
                        <label htmlFor={`${outlineId}-title`}>Outline {position + 1} title</label>
                        <input id={`${outlineId}-title`} disabled={pending} value={outline.title} onChange={(event) => setOutline(block.key, position, { title: event.target.value })} />
                      </div>
                      <div className="field">
                        <label htmlFor={`${outlineId}-objective`}>Objective</label>
                        <input id={`${outlineId}-objective`} disabled={pending} value={outline.objective} onChange={(event) => setOutline(block.key, position, { objective: event.target.value })} />
                      </div>
                      <div className="field">
                        <label htmlFor={`${outlineId}-load`}>Load</label>
                        <select id={`${outlineId}-load`} disabled={pending} value={outline.training_load} onChange={(event) => setOutline(block.key, position, { training_load: event.target.value as TrainingLoad })}>
                          {trainingLoads.map((load) => <option key={load} value={load}>{load.charAt(0) + load.slice(1).toLowerCase()}</option>)}
                        </select>
                      </div>
                      <div className="edit-outline-action">
                        {pinned ? (
                          <span className="field-hint">Linked sessions use this position. Unlink them to remove it.</span>
                        ) : (
                          <button className="button secondary small" type="button" disabled={pending}
                            onClick={() => setBlock(block.key, { session_outlines: block.session_outlines.filter((_, item) => item !== position) })}>
                            Remove outline {position + 1}
                          </button>
                        )}
                      </div>
                    </div>
                  );
                })}
                <div className="actions">
                  <button className="button secondary small" type="button" disabled={pending || block.session_outlines.length >= limits.outlines}
                    onClick={() => setBlock(block.key, { session_outlines: [...block.session_outlines, { title: "", objective: "", training_load: "MEDIUM" }] })}>
                    Add outline
                  </button>
                </div>
              </div>

              <div className="form-grid">
                <div className="field span-full">
                  <label htmlFor={`${prefix}-assessment`}>Assessment</label>
                  <textarea id={`${prefix}-assessment`} rows={2} disabled={pending} value={block.assessment} onChange={(event) => setBlock(block.key, { assessment: event.target.value })} />
                </div>
                <div className="field span-full">
                  <label htmlFor={`${prefix}-indicators`}>Success indicators</label>
                  <textarea id={`${prefix}-indicators`} rows={2} disabled={pending} aria-describedby={`${prefix}-indicators-hint`} value={block.indicators} onChange={(event) => setBlock(block.key, { indicators: event.target.value })} />
                  <p className="field-hint" id={`${prefix}-indicators-hint`}>One per line.</p>
                </div>
              </div>

              {structural && (
                <div className="actions">
                  {fixed ? (
                    <span className="field-hint">This block has scheduled or completed sessions and cannot be removed.</span>
                  ) : (
                    <button className="button danger secondary small" type="button" disabled={pending}
                      onClick={() => setBlocks((current) => current.filter((item) => item.key !== block.key))}>
                      Remove block {index + 1}
                    </button>
                  )}
                  {!fixed && block.sessions.length > 0 && <span className="field-hint">Removing it also unlinks its {block.sessions.length} session(s); the sessions stay in the training library.</span>}
                </div>
              )}
            </fieldset>
          );
        })}
        {structural && (
          <div className="actions">
            <button className="button secondary" type="button" disabled={pending || blocks.length >= limits.blocks} onClick={addBlock}>Add block</button>
          </div>
        )}
      </section>

      {problems.length > 0 && (
        <div className="notice error" role="alert">
          <strong>Fix these before saving:</strong>
          <ul className="curriculum-list">{problems.map((problem, index) => <li key={`${index}-${problem}`}>{problem}</li>)}</ul>
        </div>
      )}
      <ActionError error={error} onReload={onReload} reloadLabel="Reload the latest version (discards these edits)" />
      <div className="actions edit-actions">
        <button className="button" type="submit" disabled={pending}>{pending ? "Saving…" : "Save changes"}</button>
        <button className="button secondary" type="button" onClick={onCancel} disabled={pending}>Cancel</button>
      </div>
    </form>
  );
}
