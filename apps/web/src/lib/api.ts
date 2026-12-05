import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ERROR_MESSAGE } from "../messages";
import { EApiError, failureFromResponse, invalidResponse, parseJson, streamFailure } from "./api-error";
import { displayMessage } from "./api-error-view";
import { fetchOrFail, isAbort } from "./api-fetch";
import { HTTP_HEADER, HTTP_STATUS } from "./http";

export { EApiError as APIError } from "./api-error";
export { errorField, errorReference } from "./api-error-view";
export function csrfToken(): string {
  if (typeof document === "undefined") return "";
  const value = document.cookie.split("; ").find((cookie) => cookie.startsWith("coach_csrf="));
  return value ? decodeURIComponent(value.slice("coach_csrf=".length)) : "";
}
export async function responseError(response: Response): Promise<EApiError> {
  const text = await response.text().catch((): string => "");
  return new EApiError(failureFromResponse(response.status, text, response.headers.get(HTTP_HEADER.REQUEST_ID)));
}
export async function api<T>(path: string, options: { method?: string; body?: unknown; signal?: AbortSignal } = {}): Promise<T> {
  const method = options.method || "GET";
  const headers = new Headers({ Accept: "application/json" });
  if (method !== "GET") headers.set("X-CSRF-Token", csrfToken());
  let body: BodyInit | undefined;
  if (options.body instanceof FormData) body = options.body;
  else if (options.body !== undefined) { headers.set("Content-Type", "application/json"); body = JSON.stringify(options.body); }
  const response = await fetchOrFail(path, { method, body, headers, credentials: "same-origin", signal: options.signal });
  if (!response.ok) throw await responseError(response);
  if (response.status === HTTP_STATUS.NO_CONTENT) return undefined as T;
  const text = await response.text();
  if (!text) return undefined as T;
  const parsed = parseJson(text);
  if (!parsed.valid) throw invalidResponse(response.status, response.headers.get(HTTP_HEADER.REQUEST_ID));
  return parsed.value as T;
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
export function errorMessage(error: unknown): string { return displayMessage(error); }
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
  const response = await fetchOrFail(path, { method: "POST", headers: { "Content-Type": "application/json", Accept: "text/event-stream", "X-CSRF-Token": csrfToken() }, credentials: "same-origin", body: JSON.stringify({ message }), signal });
  if (!response.ok) throw await responseError(response);
  if (!response.body) throw new Error(ERROR_MESSAGE.STREAM_MISSING);
  const requestId = response.headers.get(HTTP_HEADER.REQUEST_ID);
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
    const payload = data.join("\n");
    if (event === "error") throw streamFailure(payload, response.status, requestId);
    const parsed = parseJson(payload);
    if (!parsed.valid) throw invalidResponse(response.status, requestId);
    if (event === "done") completed = true;
    receive({ event, data: parsed.value });
  };
  try {
    while (true) {
      const { value, done } = await reader.read().catch((failure: unknown) => {
        throw isAbort(failure, signal) ? failure : new Error(ERROR_MESSAGE.STREAM_INTERRUPTED);
      });
      buffer += decoder.decode(value, { stream: !done });
      let boundary: RegExpExecArray | null;
      while ((boundary = /\r?\n\r?\n/.exec(buffer))) {
        dispatch(buffer.slice(0, boundary.index));
        buffer = buffer.slice(boundary.index + boundary[0].length);
      }
      if (done) break;
    }
    if (buffer.trim()) dispatch(buffer);
    if (!completed) throw new Error(ERROR_MESSAGE.STREAM_INTERRUPTED);
  } finally { await reader.cancel().catch(() => undefined); reader.releaseLock(); }
}
