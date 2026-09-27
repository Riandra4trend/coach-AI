"use client";

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useEffect, useState, type ReactNode } from "react";
import {
  CalendarDays, ChartColumn, ClipboardList, LayoutDashboard, LibraryBig, MessagesSquare, Moon, PlugZap,
  Route, Settings, Sun, Trophy, UserRound, Users,
} from "lucide-react";
import { api, errorMessage } from "../lib/api";
import type { Organization } from "../lib/types";
import { useSession } from "./session";
import { DataForm, ErrorNotice, Loading } from "./ui";

const navigation = [
  { href: "/", label: "Dashboard", icon: LayoutDashboard },
  { href: "/coach", label: "AI Coach", icon: MessagesSquare },
  { href: "/calendar", label: "Calendar", icon: CalendarDays },
  { href: "/teams", label: "Teams", icon: Users },
  { href: "/players", label: "Players", icon: UserRound },
  { href: "/training", label: "Training", icon: ClipboardList },
  { href: "/curriculum", label: "Curriculum", icon: Route },
  { href: "/matches", label: "Matches", icon: Trophy },
  { href: "/analytics", label: "Analytics", icon: ChartColumn },
  { href: "/knowledge", label: "Knowledge", icon: LibraryBig },
  { href: "/integrations", label: "Integrations", icon: PlugZap },
  { href: "/settings", label: "Settings", icon: Settings },
];

// Modules from the product plan that this release does not implement are shown as planned
// rather than as links that lead nowhere.
const planned = ["Google Classroom"];

function ThemeToggle() {
  const [theme, setTheme] = useState<"light" | "dark">("light");
  useEffect(() => {
    const current = document.documentElement.dataset.theme === "dark" ? "dark" : "light";
    setTheme(current);
  }, []);
  const toggle = () => {
    const next = theme === "dark" ? "light" : "dark";
    document.documentElement.dataset.theme = next;
    window.localStorage.setItem("coach.theme", next);
    setTheme(next);
  };
  return (
    <button type="button" className="icon-button" onClick={toggle} aria-label={`Switch to ${theme === "dark" ? "light" : "dark"} appearance`}>
      {theme === "dark" ? <Sun size={18} /> : <Moon size={18} />}
    </button>
  );
}

function SignIn() {
  const { capabilities, refresh } = useSession();
  const params = useSearchParams();
  const [error, setError] = useState<unknown>(params.get("auth_error"));
  const [pending, setPending] = useState(false);
  return (
    <main className="signin">
      <div className="card">
        <div className="brand"><span className="mark">FC</span><div><strong>Football Coach AI</strong><span>Coaching workspace</span></div></div>
        <p className="muted">
          Sign in to reach your academy&apos;s teams, players, training plans and schedule. Access is checked per
          organization on every request.
        </p>
        <ErrorNotice error={error} />
        {capabilities.google_login ? (
          <a className="button" href="/auth/google">Sign in with Google</a>
        ) : (
          <p className="notice warning">
            Google sign-in is not configured on this server. Set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET, then restart the API.
          </p>
        )}
        {capabilities.dev_auth && (
          <div className="stack">
            <p className="notice info">
              Development mode: the form below creates a local identity for testing only. It is not a verified Google account
              and is disabled outside development.
            </p>
            <DataForm
              submitLabel="Continue as local development user"
              pending={pending}
              fields={[
                { name: "email", label: "Email", type: "email", required: true },
                { name: "name", label: "Display name", required: true },
              ]}
              onSubmit={async (values) => {
                setPending(true);
                setError(null);
                try {
                  await api("/auth/dev", { method: "POST", body: { email: values.email, name: values.name } });
                  refresh();
                } catch (failure) {
                  setError(failure);
                } finally {
                  setPending(false);
                }
              }}
            />
          </div>
        )}
        {!capabilities.google_login && !capabilities.dev_auth && (
          <p className="muted">No sign-in method is enabled. Configure Google OAuth on the API to continue.</p>
        )}
      </div>
    </main>
  );
}

function CreateOrganization() {
  const { refresh, selectOrganization } = useSession();
  const [error, setError] = useState<unknown>(null);
  const [pending, setPending] = useState(false);
  return (
    <main className="signin">
      <div className="card">
        <h1>Create your academy</h1>
        <p className="muted">
          An organization keeps your teams, players, training history and knowledge library separate from every other academy
          on this platform.
        </p>
        <DataForm
          submitLabel="Create academy"
          pending={pending}
          error={error}
          fields={[
            { name: "name", label: "Academy or club name", required: true, hint: "For example: Garuda Football Academy" },
            {
              name: "timezone", label: "Time zone", required: true,
              hint: "Used for training times and calendar export. Example: Asia/Jakarta",
            },
          ]}
          initial={{ timezone: Intl.DateTimeFormat().resolvedOptions().timeZone }}
          onSubmit={async (values) => {
            setPending(true);
            setError(null);
            try {
              const created = await api<Organization>("/api/v1/organizations", {
                method: "POST", body: { name: values.name, timezone: values.timezone },
              });
              selectOrganization(created.id);
              refresh();
            } catch (failure) {
              setError(failure);
            } finally {
              setPending(false);
            }
          }}
        />
      </div>
    </main>
  );
}

export function Shell({ children }: { children: ReactNode }) {
  const session = useSession();
  const pathname = usePathname();
  const router = useRouter();
  const [signOutError, setSignOutError] = useState<unknown>(null);

  if (session.status === "loading") return <main className="signin"><Loading label="Checking your session…" /></main>;
  if (session.status === "anonymous") return <SignIn />;
  if (session.error) {
    return (
      <main className="signin">
        <div className="card">
          <h1>The workspace could not be loaded</h1>
          <p className="notice error">{errorMessage(session.error)}</p>
          <button className="button" type="button" onClick={session.refresh}>Try again</button>
        </div>
      </main>
    );
  }
  if (!session.organizations.length) return <CreateOrganization />;

  return (
    <div className="app">
      <nav className="sidebar" aria-label="Main">
        <div className="brand"><span className="mark">FC</span><div><strong>Football Coach AI</strong><span>Coaching workspace</span></div></div>
        {navigation.map((item) => {
          const Icon = item.icon;
          const active = item.href === "/" ? pathname === "/" : pathname.startsWith(item.href);
          return (
            <Link key={item.href} href={item.href} className="nav-link" aria-current={active ? "page" : undefined}>
              <Icon size={17} aria-hidden="true" />{item.label}
            </Link>
          );
        })}
        <p className="nav-group">Planned modules</p>
        {planned.map((item) => (
          <p className="nav-planned" key={item}>{item}<small>Coming soon</small></p>
        ))}
        <div className="sidebar-footer">
          <button
            className="button secondary small"
            type="button"
            onClick={async () => {
              try {
                await api("/auth/logout", { method: "POST" });
                session.refresh();
                router.push("/");
              } catch (failure) {
                setSignOutError(failure);
              }
            }}
          >
            Sign out
          </button>
          <ErrorNotice error={signOutError} />
        </div>
      </nav>
      <div className="main">
        <header className="topbar">
          <div className="switchers">
            <div className="switcher">
              <label htmlFor="organization-switcher">Organization</label>
              <select
                id="organization-switcher"
                value={session.organization?.id ?? ""}
                onChange={(event) => session.selectOrganization(event.target.value)}
              >
                {session.organizations.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
              </select>
            </div>
            <div className="switcher">
              <label htmlFor="team-switcher">Active team</label>
              <select
                id="team-switcher"
                value={session.team?.id ?? ""}
                onChange={(event) => session.selectTeam(event.target.value)}
                disabled={!session.teams.length}
              >
                {session.teams.length
                  ? session.teams.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)
                  : <option value="">No teams yet</option>}
              </select>
            </div>
          </div>
          <div className="actions">
            <span className="muted small">{session.identity?.user.name}</span>
            <ThemeToggle />
          </div>
        </header>
        <div className="content">{children}</div>
      </div>
    </div>
  );
}

/** Shared guard so every page shows the same actionable prompt instead of an empty table. */
export function RequireTeam({ children }: { children: ReactNode }) {
  const session = useSession();
  if (session.teamsLoading) return <Loading label="Loading teams…" />;
  if (session.teamsError) return <ErrorNotice error={session.teamsError} />;
  if (!session.teams.length) {
    return (
      <div className="empty">
        <h3>No teams yet</h3>
        <p>Create your first team to plan training, record matches and build a schedule.</p>
        <p style={{ marginTop: 12 }}><Link className="button" href="/teams">Create a team</Link></p>
      </div>
    );
  }
  return <>{children}</>;
}
