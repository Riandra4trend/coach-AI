"use client";

import { useQuery } from "@tanstack/react-query";
import { APIError, api, errorMessage } from "../../lib/api";
import { ErrorNotice } from "../ui";

/**
 * Keeps the previous figures on screen (dimmed) while a new date range loads, so the page does not
 * collapse to a spinner on every filter change. Data belonging to another team is never reused.
 */
export function useTeamScoped<T extends { team: { id: string } }>(path: string | null, teamId: string) {
  return useQuery<T, Error>({
    queryKey: [path],
    queryFn: ({ signal }) => api<T>(path!, { signal }),
    enabled: !!path,
    retry: false,
    placeholderData: (previous) => (previous && previous.team.id === teamId ? previous : undefined),
  });
}

/** A 403 gets a sentence that explains who can grant access; other errors show the API message. */
export function AccessError({ error, subject }: { error: unknown; subject: string }) {
  if (error instanceof APIError && error.status === 403) {
    return (
      <div className="notice error" role="alert">
        <strong>You do not have access to {subject}.</strong> {errorMessage(error)} Ask an organization owner or academy admin to assign you to the team.
      </div>
    );
  }
  return <ErrorNotice error={error} />;
}
