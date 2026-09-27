"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { APIError, api, orgPath } from "../lib/api";
import type { Capabilities, Identity, Items, Organization, Team } from "../lib/types";

type SessionValue = {
  status: "loading" | "anonymous" | "ready";
  identity: Identity | null;
  capabilities: Capabilities;
  error: unknown;
  organization: Organization | null;
  organizations: Organization[];
  selectOrganization: (id: string) => void;
  teams: Team[];
  teamsLoading: boolean;
  teamsError: unknown;
  team: Team | null;
  selectTeam: (id: string) => void;
  refresh: () => void;
};

const emptyCapabilities: Capabilities = { google_login: false, gemini: false, calendar: false, dev_auth: false };
const SessionContext = createContext<SessionValue | null>(null);

function stored(key: string): string {
  if (typeof window === "undefined") return "";
  return window.localStorage.getItem(key) || "";
}

export function SessionProvider({ children }: { children: ReactNode }) {
  const cache = useQueryClient();
  const [organizationId, setOrganizationId] = useState("");
  const [teamId, setTeamId] = useState("");

  const identityQuery = useQuery<Identity, Error>({
    queryKey: ["/api/v1/me"],
    queryFn: ({ signal }) => api<Identity>("/api/v1/me", { signal }),
    retry: false,
  });
  const anonymous = identityQuery.error instanceof APIError && identityQuery.error.status === 401;
  const statusQuery = useQuery<{ capabilities: Capabilities }, Error>({
    queryKey: ["/api/v1/status"],
    queryFn: ({ signal }) => api<{ capabilities: Capabilities }>("/api/v1/status", { signal }),
    enabled: anonymous,
    retry: false,
  });

  const organizations = useMemo(() => identityQuery.data?.organizations ?? [], [identityQuery.data]);
  useEffect(() => {
    if (!organizations.length) return;
    const remembered = stored("coach.organization");
    const next = organizations.find((item) => item.id === organizationId)
      ?? organizations.find((item) => item.id === remembered)
      ?? organizations[0];
    if (next.id !== organizationId) setOrganizationId(next.id);
  }, [organizations, organizationId]);

  const teamsQuery = useQuery<Items<Team>, Error>({
    queryKey: [organizationId ? orgPath(organizationId, "/teams") : "teams"],
    queryFn: ({ signal }) => api<Items<Team>>(orgPath(organizationId, "/teams"), { signal }),
    enabled: !!organizationId,
    retry: false,
  });
  const teams = useMemo(() => teamsQuery.data?.items ?? [], [teamsQuery.data]);
  useEffect(() => {
    if (!teams.length) {
      if (teamId) setTeamId("");
      return;
    }
    const remembered = stored("coach.team");
    const next = teams.find((item) => item.id === teamId) ?? teams.find((item) => item.id === remembered) ?? teams[0];
    if (next.id !== teamId) setTeamId(next.id);
  }, [teams, teamId]);

  const selectOrganization = useCallback((id: string) => {
    window.localStorage.setItem("coach.organization", id);
    window.localStorage.removeItem("coach.team");
    setOrganizationId(id);
    setTeamId("");
  }, []);
  const selectTeam = useCallback((id: string) => {
    window.localStorage.setItem("coach.team", id);
    setTeamId(id);
  }, []);
  const refresh = useCallback(() => {
    void cache.invalidateQueries();
  }, [cache]);

  const value: SessionValue = {
    status: identityQuery.isLoading ? "loading" : anonymous ? "anonymous" : identityQuery.data ? "ready" : "loading",
    identity: identityQuery.data ?? null,
    capabilities: identityQuery.data?.capabilities ?? statusQuery.data?.capabilities ?? emptyCapabilities,
    error: anonymous ? null : identityQuery.error,
    organization: organizations.find((item) => item.id === organizationId) ?? null,
    organizations,
    selectOrganization,
    teams,
    teamsLoading: teamsQuery.isLoading,
    teamsError: teamsQuery.error,
    team: teams.find((item) => item.id === teamId) ?? null,
    selectTeam,
    refresh,
  };
  return <SessionContext.Provider value={value}>{children}</SessionContext.Provider>;
}

export function useSession(): SessionValue {
  const value = useContext(SessionContext);
  if (!value) throw new Error("useSession must be used inside SessionProvider");
  return value;
}

/** Pages that need an organization and a team use this to render the right prompt instead of an empty screen. */
export function useWorkspace() {
  const session = useSession();
  return {
    ...session,
    organizationId: session.organization?.id ?? "",
    teamId: session.team?.id ?? "",
    ready: !!session.organization && !!session.team,
  };
}
