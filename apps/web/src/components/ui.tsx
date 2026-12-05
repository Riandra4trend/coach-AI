"use client";

import * as Dialog from "@radix-ui/react-dialog";
import * as AlertDialog from "@radix-ui/react-alert-dialog";
import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { X } from "lucide-react";
import { useId, type ReactNode } from "react";
import { errorField, errorMessage, errorReference } from "../lib/api";
import { ErrorReference } from "./error-reference";

export function ErrorNotice({ error }: { error: unknown }) {
  if (!error) return null;
  return <div className="notice error" role="alert">{errorMessage(error)}<ErrorReference reference={errorReference(error)} /></div>;
}
export function Loading({ label = "Loading workspace data…" }: { label?: string }) {
  return <p className="loading" role="status">{label}</p>;
}
export function Empty({ title, children }: { title: string; children?: ReactNode }) {
  return <div className="empty"><h3>{title}</h3>{children && <div>{children}</div>}</div>;
}
export function Badge({ children }: { children: ReactNode }) { return <span className="badge">{children}</span>; }
export function PageHeading({ title, description, actions }: { title: string; description?: string; actions?: ReactNode }) {
  return <header className="page-heading"><div><h1>{title}</h1>{description && <p>{description}</p>}</div>{actions && <div className="actions">{actions}</div>}</header>;
}
export function Modal({ title, description, children, open, onOpenChange }: { title: string; description: string; children: ReactNode; open: boolean; onOpenChange: (open: boolean) => void }) {
  return <Dialog.Root open={open} onOpenChange={onOpenChange}><Dialog.Portal><Dialog.Overlay className="dialog-overlay" /><Dialog.Content className="dialog-content"><div className="dialog-heading"><Dialog.Title>{title}</Dialog.Title><Dialog.Close className="icon-button" aria-label="Close dialog"><X size={20} /></Dialog.Close></div><Dialog.Description className="muted">{description}</Dialog.Description>{children}</Dialog.Content></Dialog.Portal></Dialog.Root>;
}
export function Confirm({ label, title, children, onConfirm, disabled = false }: { label: string; title: string; children: ReactNode; onConfirm: () => void; disabled?: boolean }) {
  return <AlertDialog.Root><AlertDialog.Trigger className="button danger secondary" disabled={disabled}>{label}</AlertDialog.Trigger><AlertDialog.Portal><AlertDialog.Overlay className="dialog-overlay" /><AlertDialog.Content className="dialog-content compact"><AlertDialog.Title>{title}</AlertDialog.Title><AlertDialog.Description className="muted">{children}</AlertDialog.Description><div className="actions"><AlertDialog.Cancel className="button secondary">Keep unchanged</AlertDialog.Cancel><AlertDialog.Action className="button danger" onClick={onConfirm}>Confirm {label.toLowerCase()}</AlertDialog.Action></div></AlertDialog.Content></AlertDialog.Portal></AlertDialog.Root>;
}
export type FormValues = Record<string, string>;
export type Field = {
  name: string; label: string; type?: "text" | "email" | "number" | "date" | "datetime-local" | "textarea" | "select";
  required?: boolean; min?: number; max?: number; options?: { value: string; label: string }[]; hint?: string;
};
export function DataForm({ fields, initial = {}, onSubmit, submitLabel, pending, error, children }: { fields: Field[]; initial?: FormValues; onSubmit: (values: FormValues) => Promise<void> | void; submitLabel: string; pending?: boolean; error?: unknown; children?: ReactNode }) {
  const id = useId();
  const schema = z.record(z.string(), z.string()).superRefine((values, ctx) => {
    for (const field of fields) {
      const value = values[field.name] || "";
      let message = "";
      if (field.required && !value.trim()) message = `${field.label} is required.`;
      else if (value && field.type === "email" && !z.email().safeParse(value).success) message = "Enter a valid email address.";
      else if (value && field.type === "number" && (!Number.isFinite(Number(value)) || (field.min !== undefined && Number(value) < field.min) || (field.max !== undefined && Number(value) > field.max))) message = `Enter a number${field.min !== undefined ? ` of at least ${field.min}` : ""}${field.max !== undefined ? ` and at most ${field.max}` : ""}.`;
      if (message) ctx.addIssue({ code: "custom", path: [field.name], message });
    }
  });
  const { register, handleSubmit, formState: { errors, isSubmitting } } = useForm<FormValues>({ defaultValues: Object.fromEntries(fields.map((field) => [field.name, initial[field.name] || ""])), resolver: zodResolver(schema) });
  const serverField = errorField(error);
  const problem = (name: string): string | undefined => errors[name]?.message ? String(errors[name]?.message) : serverField?.field === name ? serverField.message : undefined;
  return <form className="form-stack" onSubmit={handleSubmit(onSubmit)}>
    <div className="form-grid">{fields.map((field) => <div className={`field ${field.type === "textarea" ? "span-full" : ""}`} key={field.name}>
      <label htmlFor={`${id}-${field.name}`}>{field.label}{field.required && <span aria-hidden="true"> *</span>}</label>
      {field.type === "textarea" ? <textarea id={`${id}-${field.name}`} rows={4} {...register(field.name)} aria-invalid={!!problem(field.name)} aria-describedby={`${id}-${field.name}-help`} />
        : field.type === "select" ? <select id={`${id}-${field.name}`} {...register(field.name)} aria-invalid={!!problem(field.name)} aria-describedby={`${id}-${field.name}-help`}><option value="">Select {field.label.toLowerCase()}</option>{field.options?.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</select>
          : <input id={`${id}-${field.name}`} type={field.type || "text"} min={field.min} max={field.max} {...register(field.name)} aria-invalid={!!problem(field.name)} aria-describedby={`${id}-${field.name}-help`} />}
      <div id={`${id}-${field.name}-help`}>{problem(field.name) ? <p className="field-error">{problem(field.name)}</p> : field.hint ? <p className="field-hint">{field.hint}</p> : null}</div>
    </div>)}</div>
    {children}<ErrorNotice error={error} /><div className="actions"><button className="button" type="submit" disabled={pending || isSubmitting}>{pending || isSubmitting ? "Saving…" : submitLabel}</button></div>
  </form>;
}
