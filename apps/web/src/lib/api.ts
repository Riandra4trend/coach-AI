import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

export class APIError extends Error {
  constructor(message: string, public status: number) { super(message); this.name = "APIError"; }
}
export function csrfToken(): string {
  if (typeof document === "undefined") return "";
  const value = document.cookie.split("; ").find((cookie) => cookie.startsWith("coach_csrf="));
  return value ? decodeURIComponent(value.slice("coach_csrf=".length)) : "";
}
export async function responseError(response: Response): Promise<APIError> {
  const text = await response.text();
  try {
    const data: unknown = JSON.parse(text);
    if (data && typeof data === "object" && "error" in data && typeof data.error === "string") return new APIError(data.error, response.status);
  } catch { /* An upstream proxy can return plain text instead of JSON. */ }
  return new APIError(text || `Request failed (${response.status}).`, response.status);
}
export async function api<T>(path: string, options: { method?: string; body?: unknown; signal?: AbortSignal } = {}): Promise<T> {
  const method = options.method || "GET";
  const headers = new Headers({ Accept: "application/json" });
  if (method !== "GET") headers.set("X-CSRF-Token", csrfToken());
  let body: BodyInit | undefined;
  if (options.body instanceof FormData) body = options.body;
  else if (options.body !== undefined) { headers.set("Content-Type", "application/json"); body = JSON.stringify(options.body); }
  const response = await fetch(path, { method, body, headers, credentials: "same-origin", signal: options.signal });
  if (!response.ok) throw await responseError(response);
  if (response.status === 204) return undefined as T;
  const text = await response.text();
  return (text ? JSON.parse(text) : undefined) as T;
}
export function useResource<T>(path: string | null, poll?: number) {
  return useQuery<T, Error>({ queryKey: [path], queryFn: ({ signal }) => api<T>(path!, { signal }), enabled: !!path, refetchInterval: poll, retry: false });
}
export function useAction<TInput, TResult>(action: (input: TInput) => Promise<TResult>) {
  const cache = useQueryClient();
  return useMutation({ mutationFn: action, onSuccess: () => cache.invalidateQueries() });
}
export function orgPath(org: string, path: string): string { return `/api/v1/organizations/${encodeURIComponent(org)}${path}`; }
export function queryString(values: Record<string, string | undefined>): string {
  const result = new URLSearchParams();
  for (const [key, value] of Object.entries(values)) if (value) result.set(key, value);
  return result.size ? `?${result}` : "";
}
export function errorMessage(error: unknown): string { return error instanceof Error ? error.message : "The request could not be completed."; }
export function lines(value: string): string[] { return value.split("\n").map((line) => line.trim()).filter(Boolean); }
export function dateTime(value: string, timezone?: string): string {
  return new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short", ...(timezone ? { timeZone: timezone } : {}) }).format(new Date(value));
}
export function localDateTime(value: string): string {
  const date = new Date(value);
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}T${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`;
}
export type StreamEvent = { event: string; data: unknown };
export async function streamMessage(path: string, message: string, signal: AbortSignal, receive: (event: StreamEvent) => void): Promise<void> {
  const response = await fetch(path, { method: "POST", headers: { "Content-Type": "application/json", Accept: "text/event-stream", "X-CSRF-Token": csrfToken() }, credentials: "same-origin", body: JSON.stringify({ message }), signal });
  if (!response.ok) throw await responseError(response);
  if (!response.body) throw new Error("The server did not provide a response stream.");
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  let completed = false;
  const dispatch = (block: string) => {
    let event = "message";
    const data: string[] = [];
    for (const line of block.split(/\r?\n/)) {
      if (line.startsWith("event:")) event = line.slice(6).trim();
      if (line.startsWith("data:")) data.push(line.slice(5).trimStart());
    }
    if (!data.length) return;
    const parsed: unknown = JSON.parse(data.join("\n"));
    if (event === "error") throw new Error(parsed && typeof parsed === "object" && "error" in parsed ? String(parsed.error) : "The coach response failed.");
    if (event === "done") completed = true;
    receive({ event, data: parsed });
  };
  try {
    while (true) {
      const { value, done } = await reader.read();
      buffer += decoder.decode(value, { stream: !done });
      let boundary: RegExpExecArray | null;
      while ((boundary = /\r?\n\r?\n/.exec(buffer))) {
        dispatch(buffer.slice(0, boundary.index));
        buffer = buffer.slice(boundary.index + boundary[0].length);
      }
      if (done) break;
    }
    if (buffer.trim()) dispatch(buffer);
    if (!completed) throw new Error("The response was interrupted before completion. Your conversation history can be refreshed.");
  } finally { await reader.cancel().catch(() => undefined); reader.releaseLock(); }
}
