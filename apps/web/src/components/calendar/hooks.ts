"use client";

import { useQuery } from "@tanstack/react-query";
import { useCallback, useSyncExternalStore } from "react";
import { api } from "../../lib/api";
import type { CalendarEvent, Items } from "../../lib/types";

/* Viewer preferences ---------------------------------------------------------
 * Kept in localStorage, with an in-memory copy for browsers that refuse storage (private windows,
 * blocked site data), where the choice then lasts until the page is reloaded. */

const memory = new Map<string, string>();
const listeners = new Set<() => void>();

function readPreference(key: string): string | null {
  if (memory.has(key)) return memory.get(key) ?? null;
  try {
    return window.localStorage.getItem(key);
  } catch {
    return null;
  }
}
function subscribePreferences(notify: () => void) {
  const fromOtherTab = (event: StorageEvent) => {
    if (event.key) memory.delete(event.key);
    notify();
  };
  listeners.add(notify);
  window.addEventListener("storage", fromOtherTab);
  return () => {
    listeners.delete(notify);
    window.removeEventListener("storage", fromOtherTab);
  };
}

export function usePreference<T extends string>(key: string, allowed: readonly T[], fallback: T): [T, (value: T) => void] {
  const stored = useSyncExternalStore(subscribePreferences, () => readPreference(key), () => null);
  const value = allowed.find((item) => item === stored) ?? fallback;
  const update = useCallback((next: T) => {
    memory.set(key, next);
    try {
      window.localStorage.setItem(key, next);
    } catch { /* The in-memory copy still applies for this visit. */ }
    for (const notify of listeners) notify();
  }, [key]);
  return [value, update];
}

export function useMediaQuery(query: string): boolean {
  const subscribe = useCallback((notify: () => void) => {
    const list = window.matchMedia(query);
    list.addEventListener("change", notify);
    return () => list.removeEventListener("change", notify);
  }, [query]);
  return useSyncExternalStore(subscribe, () => window.matchMedia(query).matches, () => false);
}

/* The clock, to the minute, so "today" and the week view's now-line move on their own. */
function subscribeClock(notify: () => void) {
  const timer = window.setInterval(notify, 20000);
  return () => window.clearInterval(timer);
}
const currentMinute = () => Math.floor(Date.now() / 60000) * 60000;
export function useNow(): number { return useSyncExternalStore(subscribeClock, currentMinute, currentMinute); }

/**
 * The events for the visible range. Unlike useResource, the previous range stays on screen while the
 * next one loads, so paging months does not flash an empty grid. That only applies within `scope`
 * (the same organization and team): another team's events never stand in for this team's.
 */
export function useCalendarEvents(path: string | null, scope: string) {
  return useQuery<Items<CalendarEvent>, Error>({
    queryKey: [path],
    queryFn: ({ signal }) => api<Items<CalendarEvent>>(path!, { signal }),
    enabled: !!path,
    retry: false,
    placeholderData: (previous, previousQuery) =>
      previousQuery && String(previousQuery.queryKey[0]).startsWith(scope) ? previous : undefined,
  });
}
