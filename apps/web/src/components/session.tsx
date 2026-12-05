"use client";

import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from "react";
import { useQuery, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { APIError, api, orgPath } from "../lib/api";
import { HTTP_STATUS } from "../lib/http";
import type { Capabilities, Identity, Items, Organization, Team } from "../lib/types";

export const SESSION_STATUS = {
  LOADING: "loading",
  ANONYMOUS: "anonymous",
  READY: "ready",
  ERROR: "error",
} as const;

export type TSessionStatus = (typeof SESSION_STATUS)[keyof typeof SESSION_STATUS];

const STORAGE_KEY = { ORGANIZATION: "coach.organization", TEAM: "coach.team" } as const;

const QUERY_NETWORK_MODE_ALWAYS = "always";

type TIdentified = { id: string };

type SessionValue = {
  status: TSessionStatus;
  refreshing: boolean;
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

const pickId = (items: TIdentified[], chosen: string, remembered: string): string =>
  (items.find((item) => item.id === chosen) ?? items.find((item) => item.id === remembered) ?? items[0])?.id ?? "";

const sessionStatus = (query: UseQueryResult<Identity, Error>, anonymous: boolean): TSessionStatus => {
  if (query.isLoading) return SESSION_STATUS.LOADING;
  if (anonymous) return SESSION_STATUS.ANONYMOUS;
  if (query.data) return SESSION_STATUS.READY;
  return query.error ? SESSION_STATUS.ERROR : SESSION_STATUS.LOADING;
};

export function SessionProvider({ children }: { children: ReactNode }) {
  const cache = useQueryClient();
  const [chosenOrganization, setChosenOrganization] = useState("");
  const [chosenTeam, setChosenTeam] = useState("");

  const identityQuery = useQuery<Identity, Error>({
    queryKey: ["/api/v1/me"],
    queryFn: ({ signal }) => api<Identity>("/api/v1/me", { signal }),
    retry: false,
    networkMode: QUERY_NETWORK_MODE_ALWAYS,
  });
  const anonymous = identityQuery.error instanceof APIError && identityQuery.error.status === HTTP_STATUS.UNAUTHORIZED;
  const statusQuery = useQuery<{ capabilities: Capabilities }, Error>({
    queryKey: ["/api/v1/status"],
    queryFn: ({ signal }) => api<{ capabilities: Capabilities }>("/api/v1/status", { signal }),
    enabled: anonymous,
    retry: false,
  });

  const organizations = useMemo(() => identityQuery.data?.organizations ?? [], [identityQuery.data]);
  const organizationId = useMemo(
    () => pickId(organizations, chosenOrganization, stored(STORAGE_KEY.ORGANIZATION)),
    [organizations, chosenOrganization],
  );

  const teamsQuery = useQuery<Items<Team>, Error>({
    queryKey: [organizationId ? orgPath(organizationId, "/teams") : "teams"],
    queryFn: ({ signal }) => api<Items<Team>>(orgPath(organizationId, "/teams"), { signal }),
    enabled: !!organizationId,
    retry: false,
  });
  const teams = useMemo(() => teamsQuery.data?.items ?? [], [teamsQuery.data]);
  const teamId = useMemo(() => pickId(teams, chosenTeam, stored(STORAGE_KEY.TEAM)), [teams, chosenTeam]);

  const selectOrganization = useCallback((id: string) => {
    window.localStorage.setItem(STORAGE_KEY.ORGANIZATION, id);
    window.localStorage.removeItem(STORAGE_KEY.TEAM);
    setChosenOrganization(id);
    setChosenTeam("");
  }, []);
  const selectTeam = useCallback((id: string) => {
    window.localStorage.setItem(STORAGE_KEY.TEAM, id);
    setChosenTeam(id);
  }, []);
  const refresh = useCallback(() => {
    void cache.invalidateQueries();
  }, [cache]);

  const value: SessionValue = {
    status: sessionStatus(identityQuery, anonymous),
    refreshing: identityQuery.isFetching,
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
