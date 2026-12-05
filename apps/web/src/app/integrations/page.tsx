"use client";

import { useSearchParams } from "next/navigation";
import { useState } from "react";
import { api, dateTime, orgPath, useAction, useResource } from "../../lib/api";
import { calendarRedirectError, REDIRECT_PARAM } from "../../lib/redirect-error";
import type { CalendarConnection, Items } from "../../lib/types";
import { CALENDAR_MESSAGE } from "../../messages";
import { useWorkspace } from "../../components/session";
import { Confirm, ErrorNotice, Loading, PageHeading } from "../../components/ui";
import styles from "./page.module.css";

type GoogleCalendar = { id: string; summary: string; primary: boolean };
// Optional so an older API still renders: redirect_uris is sent only while the server is not
// set up, and account is the Google address that owns the connected primary calendar.
type Connection = CalendarConnection & { redirect_uris?: string[] };
type CalendarList = Items<GoogleCalendar> & { account?: string };

const fallbackRedirectURIs = ["PUBLIC_URL/auth/google/callback", "PUBLIC_URL/auth/google-calendar/callback"];

export default function IntegrationsPage() {
  const { organizationId } = useWorkspace();
  const params = useSearchParams();
  const [actionError, setActionError] = useState<unknown>(null);
  const [notice, setNotice] = useState<string>("");

  const connection = useResource<Connection>(organizationId ? orgPath(organizationId, "/integrations/google-calendar") : null);
  const calendars = useResource<CalendarList>(
    connection.data?.connected ? orgPath(organizationId, "/integrations/google-calendar/calendars") : null);

  const connect = useAction(async () =>
    api<{ url: string }>(orgPath(organizationId, "/integrations/google-calendar/connect"), { method: "POST", body: {} }));
  const select = useAction(async (calendarId: string) =>
    api<{ calendar_id: string; note: string }>(orgPath(organizationId, "/integrations/google-calendar"), {
      method: "PATCH", body: { calendar_id: calendarId },
    }));
  const sync = useAction(async () =>
    api<{ queued: boolean; events: number }>(orgPath(organizationId, "/integrations/google-calendar/sync"), { method: "POST", body: {} }));
  const disconnect = useAction(async () =>
    api(orgPath(organizationId, "/integrations/google-calendar"), { method: "DELETE" }));

  const configured = connection.data?.configured ?? false;
  const connected = connection.data?.connected ?? false;
  const status = !connection.data ? null
    : !configured ? { label: "Not set up", tone: "amber" }
    : !connected ? { label: "Not connected", tone: "" }
    : connection.data.status === "CONNECTED" ? { label: "Connected", tone: "green" }
    : { label: "Needs attention", tone: "amber" };

  // A new connection targets "primary", while Google lists that calendar under its real id.
  const items = calendars.data?.items ?? [];
  const targetId = connection.data?.calendar_id ?? "primary";
  const target = items.find((calendar) => targetId === "primary" ? calendar.primary : calendar.id === targetId);
  const redirectURIs = connection.data?.redirect_uris?.length ? connection.data.redirect_uris : fallbackRedirectURIs;
  const calendarError = calendarRedirectError(params);

  return (
    <>
      <PageHeading
        title="Integrations"
        description="Each coach connects their own accounts. A connection you make here is yours alone and is not shared with other coaches."
      />
      {params.get(REDIRECT_PARAM.CALENDAR_CONNECTED) && <p className="notice info">{CALENDAR_MESSAGE.CONNECTED}</p>}
      <ErrorNotice error={calendarError} />
      {notice && <p className="notice info">{notice}</p>}
      <ErrorNotice error={actionError} />

      <section className="card stack">
        <div className="between">
          <div>
            <h2>Google Calendar</h2>
            <p className="muted small">Add the training sessions, matches and meetings scheduled here to your own Google Calendar.</p>
          </div>
          {status && <span className={`badge ${status.tone}`}>{status.label}</span>}
        </div>

        <ul className={styles.points}>
          <li>Each coach connects their own Google account. Other coaches&apos; calendars are separate: connecting yours does not connect anyone else, and they cannot see it.</li>
          <li>Your Google tokens are stored encrypted and used only to export events scheduled here to the calendar you choose. The app reads your calendar list so you can pick one; it never reads the events already in your Google Calendar.</li>
          <li>This is a separate permission from signing in. You can disconnect at any time.</li>
        </ul>

        {connection.isLoading && <Loading label="Checking connection…" />}
        <ErrorNotice error={connection.error} />

        {connection.data && !configured && (
          <>
            <p className="notice warning">
              Google Calendar has not been set up on this server yet. Ask your platform administrator. You will not need to
              enter any Google details yourself: once it is set up, you connect with your own Google account from this page.
            </p>
            <details className={styles.admin}>
              <summary>For administrators</summary>
              <div className={styles.adminBody}>
                <p className="muted small">
                  These are the platform&apos;s app credentials. You set them once on the server and they serve every coach. They
                  are never a coach&apos;s personal Google password: each coach still approves access with their own account.
                </p>
                <ol className={styles.steps}>
                  <li>In Google Cloud Console, open or create the project for this platform and enable the <strong>Google Calendar API</strong>.</li>
                  <li>
                    Configure the <strong>OAuth consent screen</strong>. While its publishing status is <em>Testing</em>, only
                    Google accounts listed as <strong>test users</strong> can sign in or connect, so add each coach&apos;s address,
                    and Google expires their calendar access after 7 days. Calendar access is a sensitive scope: submit the app
                    for Google&apos;s verification before publishing it to all coaches, or they will see an unverified-app warning.
                  </li>
                  <li>
                    Create an <strong>OAuth client ID</strong> of type <strong>Web application</strong> and add both authorized
                    redirect URIs, the first for signing in and the second for calendar access:
                    <ul className={styles.values}>
                      {redirectURIs.map((uri) => <li key={uri}><code className={styles.code}>{uri}</code></li>)}
                    </ul>
                    {!connection.data.redirect_uris?.length && (
                      <span className="muted small">PUBLIC_URL is the address coaches open this app at.</span>
                    )}
                  </li>
                  <li>
                    Set these in the API server&apos;s environment:
                    <ul className={styles.values}>
                      <li><code className={styles.code}>GOOGLE_CLIENT_ID</code> and <code className={styles.code}>GOOGLE_CLIENT_SECRET</code> from the OAuth client</li>
                      <li>
                        <code className={styles.code}>TOKEN_ENCRYPTION_KEY</code>, generated with{" "}
                        <code className={styles.code}>openssl rand -base64 32</code>. Keep it unchanged afterwards: a new key makes
                        every coach reconnect.
                      </li>
                    </ul>
                  </li>
                  <li>Restart the API. Every coach then sees a button here to connect their own Google Calendar.</li>
                </ol>
                {connection.data.error && <p className="muted small">Server status: {connection.data.error}</p>}
              </div>
            </details>
          </>
        )}

        {configured && !connected && (
          <>
            <p className="muted small">
              Google opens so you can approve access with your own Google account. Afterwards you come back here to choose
              which of your calendars receives the events.
            </p>
            <div className="actions">
              <button
                className="button"
                type="button"
                disabled={connect.isPending}
                onClick={async () => {
                  setActionError(null);
                  try {
                    const { url } = await connect.mutateAsync();
                    window.location.href = url;
                  } catch (failure) { setActionError(failure); }
                }}
              >
                {connect.isPending ? "Opening Google…" : "Connect my Google Calendar"}
              </button>
            </div>
          </>
        )}

        {connected && (
          <>
            {connection.data?.error && <p className="notice error">{connection.data.error}</p>}
            {calendars.data?.account && (
              <p className="small">
                Connected Google account: <strong>{calendars.data.account}</strong>
              </p>
            )}
            <div className="field" style={{ maxWidth: 420 }}>
              <label htmlFor="calendar-target">Destination calendar</label>
              <select
                id="calendar-target"
                value={target?.id ?? targetId}
                disabled={calendars.isLoading || select.isPending}
                onChange={async (event) => {
                  setActionError(null);
                  try {
                    const result = await select.mutateAsync(event.target.value);
                    setNotice(result.note);
                  } catch (failure) { setActionError(failure); }
                }}
              >
                {items.map((calendar) => (
                  <option key={calendar.id} value={calendar.id}>{calendar.summary}{calendar.primary ? " (primary)" : ""}</option>
                ))}
                {/* Without its own option the select would show the first calendar as chosen, and
                    choosing that one would fire no change. */}
                {!target && <option value={targetId}>{calendars.data ? `Unavailable calendar (${targetId})` : targetId}</option>}
              </select>
              <ErrorNotice error={calendars.error} />
            </div>
            {calendars.data && !target && (
              <p className="notice warning">
                The destination calendar is no longer in your Google list of calendars you can edit; it may have been
                deleted or your edit access removed. Choose another calendar.
              </p>
            )}
            <p className="muted small">
              Exporting to <strong>{target?.summary ?? targetId}</strong>
              {connection.data?.last_synced_at ? ` · last export ${dateTime(connection.data.last_synced_at)}` : " · nothing exported yet"}
            </p>
            <div className="actions">
              <button
                className="button secondary"
                type="button"
                disabled={sync.isPending}
                onClick={async () => {
                  setActionError(null);
                  try {
                    const result = await sync.mutateAsync();
                    setNotice(`Queued ${result.events} events for export.`);
                  } catch (failure) { setActionError(failure); }
                }}
              >
                {sync.isPending ? "Queuing…" : "Export events now"}
              </button>
              <Confirm
                label="Disconnect"
                title="Disconnect Google Calendar?"
                onConfirm={async () => {
                  setActionError(null);
                  try {
                    await disconnect.mutateAsync();
                    setNotice("Google Calendar disconnected. Events already exported remain in Google Calendar.");
                  } catch (failure) { setActionError(failure); }
                }}
              >
                Only your connection is removed: your stored Google tokens and the links between events here and your Google
                events are deleted. Events already exported stay in your Google Calendar and will no longer be updated. Other
                coaches&apos; connections are not affected.
              </Confirm>
            </div>
          </>
        )}
      </section>

      <section className="card stack">
        <div className="between">
          <h2>Google Classroom</h2>
          <span className="badge">Planned</span>
        </div>
        <dl className={styles.plan}>
          <dt>Available today</dt>
          <dd>Nothing. There is nothing to connect, and no Classroom data is read or written.</dd>
          <dt>Planned</dt>
          <dd>Publishing learning material a coach has approved to a Google Classroom course.</dd>
        </dl>
      </section>
    </>
  );
}
