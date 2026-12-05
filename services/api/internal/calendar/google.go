package calendar

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/logx"
	"github.com/football-coach-ai/api/internal/messages"
	"github.com/football-coach-ai/api/internal/store"
)

const calendarAPI = "https://www.googleapis.com/calendar/v3"

// CodeCalendarUnconfigured tells the web app the integration is switched off on this server; the
// reason (which setting is missing) goes to the startup log, not to the coach.
const CodeCalendarUnconfigured = "calendar_unconfigured"

var errUnconfigured = apperr.Coded(apperr.KindUnavailable, CodeCalendarUnconfigured, messages.CalendarNotConfigured)

// Calendar access is a separate grant from signing in: the minimum scopes to write the
// academy's events and to let the coach pick which calendar receives them.
var calendarScopes = []string{
	"https://www.googleapis.com/auth/calendar.events",
	"https://www.googleapis.com/auth/calendar.calendarlist.readonly",
}

// configureGoogle leaves the integration off when a setting is missing; the startup log names the
// missing settings (config.Gaps), and this logs the cases a gap check cannot see.
func (s *Service) configureGoogle() {
	if s.cfg.GoogleClientID == "" || s.cfg.GoogleClientSecret == "" || s.cfg.TokenEncryptionKey == "" {
		return
	}
	key, err := base64.StdEncoding.DecodeString(s.cfg.TokenEncryptionKey)
	if err != nil || len(key) != 32 {
		slog.Warn("calendar.disabled", "reason", "TOKEN_ENCRYPTION_KEY must be base64 of 32 random bytes")
		return
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		slog.Warn("calendar.disabled", "reason", "token encryption key rejected", logx.KeyError, err)
		return
	}
	if s.cipher, err = cipher.NewGCM(block); err != nil {
		slog.Warn("calendar.disabled", "reason", "token encryption key rejected", logx.KeyError, err)
		return
	}
	s.oauth = &oauth2.Config{
		ClientID:     s.cfg.GoogleClientID,
		ClientSecret: s.cfg.GoogleClientSecret,
		Endpoint:     google.Endpoint,
		RedirectURL:  s.redirectURL(),
		Scopes:       calendarScopes,
	}
}

// redirectURL is where Google returns the coach after the calendar consent screen.
func (s *Service) redirectURL() string { return s.cfg.PublicURL + "/auth/google-calendar/callback" }

func (s *Service) available() error {
	if s.oauth == nil || s.cipher == nil {
		return errUnconfigured
	}
	return nil
}

func (s *Service) seal(token *oauth2.Token, org, user string) (string, error) {
	plain, err := json.Marshal(token)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, s.cipher.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(s.cipher.Seal(nonce, nonce, plain, connectionAAD(org, user))), nil
}

func (s *Service) open(encrypted, org, user string) (*oauth2.Token, error) {
	raw, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil || len(raw) <= s.cipher.NonceSize() {
		return nil, problem(409, messages.CalendarTokenUnreadable)
	}
	nonce, body := raw[:s.cipher.NonceSize()], raw[s.cipher.NonceSize():]
	plain, err := s.cipher.Open(nil, nonce, body, connectionAAD(org, user))
	if err != nil {
		return nil, problem(409, messages.CalendarTokenUndecryptable)
	}
	var token oauth2.Token
	if err := json.Unmarshal(plain, &token); err != nil {
		return nil, err
	}
	return &token, nil
}

type connection struct {
	ID           string     `json:"id"`
	Configured   bool       `json:"configured"`
	Connected    bool       `json:"connected"`
	CalendarID   string     `json:"calendar_id"`
	Status       string     `json:"status"`
	Error        string     `json:"error"`
	LastSyncedAt *time.Time `json:"last_synced_at"`
	RedirectURIs []string   `json:"redirect_uris,omitempty"`
	UserID       string     `json:"-"`
	Encrypted    string     `json:"-"`
}

func (s *Service) loadConnection(ctx context.Context, tx pgx.Tx, org, user string) (connection, error) {
	result := connection{Configured: s.oauth != nil && s.cipher != nil, CalendarID: "primary", UserID: user}
	err := tx.QueryRow(ctx, `SELECT id::text,calendar_id,status,error,last_synced_at,encrypted_token
	 FROM oauth_connections WHERE organization_id=$1 AND user_id=$2 AND provider='google_calendar'`, org, user).
		Scan(&result.ID, &result.CalendarID, &result.Status, &result.Error, &result.LastSyncedAt, &result.Encrypted)
	if err == pgx.ErrNoRows {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	result.Connected = true
	return result, nil
}

func (s *Service) connectionStatus(w http.ResponseWriter, r *http.Request) {
	p := auth.Current(r.Context())
	var result connection
	err := s.store.WithIdentity(r.Context(), p.OrganizationID, p.UserID, func(tx pgx.Tx) error {
		var err error
		result, err = s.loadConnection(r.Context(), tx, p.OrganizationID, p.UserID)
		return err
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !result.Configured {
		result.Error = messages.CalendarNotConfigured
		// The exact values an administrator registers on the platform's OAuth client: one for
		// signing in, one for this calendar grant.
		result.RedirectURIs = []string{s.cfg.PublicURL + "/auth/google/callback", s.redirectURL()}
	}
	httpx.JSON(w, 200, result)
}

func (s *Service) connect(w http.ResponseWriter, r *http.Request) {
	if err := s.available(); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := auth.Current(r.Context())
	state := make([]byte, 32)
	if _, err := rand.Read(state); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	value := base64.RawURLEncoding.EncodeToString(state)
	verifier := oauth2.GenerateVerifier()
	sum := sha256.Sum256([]byte(value))
	// The same round trip returns the Google address the coach signed in with. Neither table
	// is tenant-scoped, and development identities have no Google account, so they get no hint.
	var email string
	err := s.store.Pool.QueryRow(r.Context(),
		`INSERT INTO oauth_states(state_hash,nonce,verifier,user_id,organization_id,purpose,expires_at)
		 VALUES($1,'',$2,$3,$4,'google_calendar',now()+interval '15 minutes')
		 RETURNING COALESCE((SELECT email FROM users WHERE id=$3 AND google_subject IS NOT NULL),'')`,
		hex.EncodeToString(sum[:]), verifier, p.UserID, p.OrganizationID).Scan(&email)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// Offline access with consent is required: without a refresh token the export would
	// stop working an hour after the coach connects. include_granted_scopes adds calendar
	// access to the sign-in grant instead of replacing it.
	options := []oauth2.AuthCodeOption{oauth2.AccessTypeOffline, oauth2.ApprovalForce,
		oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("include_granted_scopes", "true")}
	// Every coach connects their own Google account. Preselecting it keeps a browser that is
	// signed in to several Google accounts from linking someone else's calendar by accident.
	if email != "" {
		options = append(options, oauth2.SetAuthURLParam("login_hint", email))
	}
	httpx.JSON(w, 200, map[string]string{"url": s.oauth.AuthCodeURL(value, options...)})
}

func (s *Service) callback(w http.ResponseWriter, r *http.Request) {
	// The redirect carries a stable code for the web app to explain; the cause goes to the log.
	redirect := func(code string, cause error) {
		auth.FailRedirect(w, r, s.cfg.PublicURL+"/integrations", auth.QueryCalendarError, "calendar.connect_failed", code, cause)
	}
	if err := s.available(); err != nil {
		redirect(auth.RedirectNotConfigured, nil)
		return
	}
	if failure := r.URL.Query().Get("error"); failure != "" {
		redirect(auth.ProviderFailure(failure))
		return
	}
	code, state := r.URL.Query().Get("code"), r.URL.Query().Get("state")
	if code == "" || state == "" {
		redirect(auth.RedirectIncomplete, nil)
		return
	}
	sum := sha256.Sum256([]byte(state))
	var verifier, userID, orgID string
	err := s.store.Pool.QueryRow(r.Context(),
		`DELETE FROM oauth_states WHERE state_hash=$1 AND purpose='google_calendar' AND expires_at>now()
		 RETURNING verifier,user_id::text,organization_id::text`, hex.EncodeToString(sum[:])).Scan(&verifier, &userID, &orgID)
	if errors.Is(err, pgx.ErrNoRows) {
		redirect(auth.RedirectExpired, nil)
		return
	}
	if err != nil {
		redirect(auth.RedirectServerError, err)
		return
	}
	if userID != auth.Current(r.Context()).UserID {
		redirect(auth.RedirectWrongAccount, nil)
		return
	}
	token, err := s.oauth.Exchange(r.Context(), code, oauth2.VerifierOption(verifier))
	if err != nil {
		redirect(auth.RedirectExchangeFailed, err)
		return
	}
	if token.RefreshToken == "" {
		redirect(auth.RedirectNoRefreshToken, nil)
		return
	}
	sealed, err := s.seal(token, orgID, userID)
	if err != nil {
		redirect(auth.RedirectServerError, err)
		return
	}
	err = s.store.WithIdentity(r.Context(), orgID, userID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `INSERT INTO oauth_connections(id,organization_id,user_id,provider,encrypted_token,status,error)
		 VALUES($1,$2,$3,'google_calendar',$4,'CONNECTED','')
		 ON CONFLICT(organization_id,user_id,provider) DO UPDATE SET encrypted_token=EXCLUDED.encrypted_token,
		  status='CONNECTED',error='',updated_at=now()`, store.NewID(), orgID, userID, sealed); err != nil {
			return err
		}
		return audit(r.Context(), tx, auth.Principal{UserID: userID, OrganizationID: orgID}, "calendar.connected", "oauth_connection", userID, map[string]any{})
	})
	if err != nil {
		redirect(auth.RedirectServerError, err)
		return
	}
	http.Redirect(w, r, s.cfg.PublicURL+"/integrations?calendar_connected=1", http.StatusSeeOther)
}

// client returns an HTTP client that refreshes the stored token and writes any refreshed
// token back, so a long-lived connection keeps working without re-consent.
func (s *Service) client(ctx context.Context, conn connection, org string) (*http.Client, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	if !conn.Connected {
		return nil, problem(409, messages.CalendarConnectFirst)
	}
	token, err := s.open(conn.Encrypted, org, conn.UserID)
	if err != nil {
		return nil, err
	}
	source := s.oauth.TokenSource(ctx, token)
	refreshed, err := source.Token()
	if err != nil {
		slog.WarnContext(ctx, "calendar.token_refresh_failed", "connection", conn.ID, logx.KeyError, err)
		s.markConnectionError(ctx, org, conn.UserID, messages.CalendarReconnect)
		return nil, problem(409, messages.CalendarReconnect)
	}
	if refreshed.AccessToken != token.AccessToken {
		// A refreshed token that is not stored still works for this call, so the export goes on;
		// the next call refreshes again.
		sealed, err := s.seal(refreshed, org, conn.UserID)
		if err == nil {
			err = s.store.WithIdentity(ctx, org, conn.UserID, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `UPDATE oauth_connections SET encrypted_token=$3,updated_at=now()
				 WHERE organization_id=$1 AND user_id=$2 AND provider='google_calendar'`, org, conn.UserID, sealed)
				return err
			})
		}
		if err != nil {
			slog.WarnContext(ctx, "calendar.token_store_failed", "connection", conn.ID, logx.KeyError, err)
		}
	}
	return oauth2.NewClient(ctx, oauth2.StaticTokenSource(refreshed)), nil
}

func (s *Service) markConnectionError(ctx context.Context, org, user, message string) {
	err := s.store.WithIdentity(ctx, org, user, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE oauth_connections SET status='ERROR',error=$3,updated_at=now()
		 WHERE organization_id=$1 AND user_id=$2 AND provider='google_calendar'`, org, user, message)
		return err
	})
	if err != nil {
		slog.ErrorContext(ctx, "calendar.connection_status_failed", logx.KeyError, err)
	}
}

func googleCall(ctx context.Context, client *http.Client, method, path string, body any, out any) (int, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, calendarAPI+path, reader)
	if err != nil {
		return 0, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return response.StatusCode, err
	}
	if response.StatusCode >= 300 {
		return response.StatusCode, fmt.Errorf("google calendar returned HTTP %d", response.StatusCode)
	}
	if out != nil && len(payload) > 0 {
		return response.StatusCode, json.Unmarshal(payload, out)
	}
	return response.StatusCode, nil
}

func (s *Service) listCalendars(w http.ResponseWriter, r *http.Request) {
	p := auth.Current(r.Context())
	var conn connection
	if err := s.store.WithIdentity(r.Context(), p.OrganizationID, p.UserID, func(tx pgx.Tx) error {
		var err error
		conn, err = s.loadConnection(r.Context(), tx, p.OrganizationID, p.UserID)
		return err
	}); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	client, err := s.client(r.Context(), conn, p.OrganizationID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var payload struct {
		Items []struct {
			ID         string `json:"id"`
			Summary    string `json:"summary"`
			AccessRole string `json:"accessRole"`
			Primary    bool   `json:"primary"`
		} `json:"items"`
	}
	if _, err := googleCall(r.Context(), client, http.MethodGet, "/users/me/calendarList?maxResults=250&minAccessRole=writer", nil, &payload); err != nil {
		httpx.Fail(w, r, apperr.Wrap(apperr.KindUpstream, messages.CalendarUnreachable, err))
		return
	}
	items := make([]map[string]any, 0, len(payload.Items))
	account := ""
	for _, item := range payload.Items {
		items = append(items, map[string]any{"id": item.ID, "summary": item.Summary, "primary": item.Primary})
		// Google identifies a primary calendar by its owner's email address, which tells the
		// coach which Google account this connection exports to.
		if item.Primary {
			account = item.ID
		}
	}
	httpx.JSON(w, 200, map[string]any{"items": items, "account": account})
}

func (s *Service) selectCalendar(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CalendarID string `json:"calendar_id"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.CalendarID = strings.TrimSpace(in.CalendarID)
	if in.CalendarID == "" || len(in.CalendarID) > 320 {
		httpx.Fail(w, r, problem(400, messages.CalendarChooseCalendarToExportTo))
		return
	}
	p := auth.Current(r.Context())
	if err := s.store.WithIdentity(r.Context(), p.OrganizationID, p.UserID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE oauth_connections SET calendar_id=$3,updated_at=now()
		 WHERE organization_id=$1 AND user_id=$2 AND provider='google_calendar'`, p.OrganizationID, p.UserID, in.CalendarID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return problem(409, messages.CalendarConnectFirst)
		}
		return audit(r.Context(), tx, p, "calendar.target_selected", "oauth_connection", p.UserID, map[string]any{"calendar_id": in.CalendarID})
	}); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// Events already exported to the previous calendar keep their mapping and are not moved.
	httpx.JSON(w, 200, map[string]any{"calendar_id": in.CalendarID,
		"note": "New and updated events export to this calendar. Events already exported stay on the calendar that received them."})
}

func (s *Service) requestSync(w http.ResponseWriter, r *http.Request) {
	p := auth.Current(r.Context())
	queued := 0
	if err := s.store.WithIdentity(r.Context(), p.OrganizationID, p.UserID, func(tx pgx.Tx) error {
		conn, err := s.loadConnection(r.Context(), tx, p.OrganizationID, p.UserID)
		if err != nil {
			return err
		}
		if !conn.Connected {
			return problem(409, messages.CalendarConnectFirst)
		}
		rows, err := tx.Query(r.Context(), `SELECT id::text FROM calendar_events
		 WHERE organization_id=$1 AND ends_at>now()-interval '30 days' ORDER BY starts_at LIMIT 500`, p.OrganizationID)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {
			if err := s.enqueueEvent(r.Context(), tx, p, id); err != nil {
				return err
			}
			queued++
		}
		return nil
	}); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if s.queue == nil {
		httpx.Fail(w, r, problem(503, messages.CalendarSyncWorkerDown))
		return
	}
	httpx.JSON(w, 200, map[string]any{"queued": true, "events": queued})
}

func (s *Service) disconnect(w http.ResponseWriter, r *http.Request) {
	p := auth.Current(r.Context())
	if err := s.store.WithIdentity(r.Context(), p.OrganizationID, p.UserID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `DELETE FROM calendar_event_mappings m USING oauth_connections c
		 WHERE m.organization_id=$1 AND m.connection_id=c.id AND c.user_id=$2 AND c.provider='google_calendar'`, p.OrganizationID, p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM oauth_connections WHERE organization_id=$1 AND user_id=$2 AND provider='google_calendar'`, p.OrganizationID, p.UserID); err != nil {
			return err
		}
		return audit(r.Context(), tx, p, "calendar.disconnected", "oauth_connection", p.UserID, map[string]any{})
	}); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, 200, map[string]any{"disconnected": true,
		"note": "Stored Google tokens and event links are deleted. Events already exported remain in Google Calendar."})
}

// Background export ---------------------------------------------------------

type SyncArgs struct {
	OrganizationID string `json:"organization_id"`
	EventID        string `json:"event_id"`
	ActorID        string `json:"actor_id"`
}

func (SyncArgs) Kind() string { return "google_calendar_export" }

type syncWorker struct {
	river.WorkerDefaults[SyncArgs]
	service *Service
}

func (s *Service) RegisterWorkers(workers *river.Workers) {
	river.AddWorker(workers, &syncWorker{service: s})
}

func (s *Service) enqueueEvent(ctx context.Context, tx pgx.Tx, p auth.Principal, eventID string) error {
	if s.queue == nil {
		return nil
	}
	var connected bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM oauth_connections WHERE organization_id=$1 AND provider='google_calendar' AND status<>'REVOKED')`, p.OrganizationID).Scan(&connected); err != nil {
		return err
	}
	if !connected {
		return nil
	}
	_, err := s.queue.InsertTx(ctx, tx, SyncArgs{OrganizationID: p.OrganizationID, EventID: eventID, ActorID: p.UserID}, nil)
	return err
}

// googleEventID is derived from the internal event so a retry after a timeout reuses the
// same Google event instead of creating a duplicate.
func googleEventID(eventID string) string {
	return "coachai" + strings.ToLower(strings.ReplaceAll(eventID, "-", ""))
}

// Work exports one event. A failure is logged here with the event and attempt, because River
// only records it on the job row, and is returned so River retries it.
func (w *syncWorker) Work(ctx context.Context, job *river.Job[SyncArgs]) error {
	ctx = logx.WithIdentity(ctx, job.Args.OrganizationID, job.Args.ActorID)
	err := w.export(ctx, job)
	if err != nil {
		attrs := []any{"event_id", job.Args.EventID, logx.KeyError, err}
		if job.JobRow != nil {
			attrs = append(attrs, "job_id", job.ID, "attempt", job.Attempt)
		}
		slog.ErrorContext(ctx, "calendar.export_failed", attrs...)
	}
	return err
}

func (w *syncWorker) export(ctx context.Context, job *river.Job[SyncArgs]) error {
	service := w.service
	if err := service.available(); err != nil {
		return err
	}
	org := job.Args.OrganizationID
	var event Event
	var plan []byte
	var connections []connection
	err := service.store.WithOrg(ctx, org, func(tx pgx.Tx) error {
		var err error
		event, err = scanEvent(tx.QueryRow(ctx, `SELECT `+eventColumns+` FROM calendar_events WHERE organization_id=$1 AND id=$2`, org, job.Args.EventID))
		if err != nil {
			return err
		}
		if event.TrainingID != nil {
			if err := tx.QueryRow(ctx, `SELECT plan FROM training_sessions WHERE organization_id=$1 AND id=$2`, org, *event.TrainingID).Scan(&plan); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `SELECT c.id::text,c.user_id::text,c.calendar_id,c.encrypted_token
		 FROM oauth_connections c JOIN memberships m ON m.organization_id=c.organization_id AND m.user_id=c.user_id
		 WHERE c.organization_id=$1 AND c.provider='google_calendar' AND m.role<>'PLAYER' AND m.role<>'PARENT'`, org)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item := connection{Connected: true}
			if err := rows.Scan(&item.ID, &item.UserID, &item.CalendarID, &item.Encrypted); err != nil {
				return err
			}
			connections = append(connections, item)
		}
		return rows.Err()
	})
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	for _, conn := range connections {
		if err := service.exportEvent(ctx, org, conn, event, plan); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) exportEvent(ctx context.Context, org string, conn connection, event Event, plan []byte) error {
	client, err := s.client(ctx, conn, org)
	if err != nil {
		return err
	}
	var mappedCalendar, googleID string
	var syncedVersion int
	err = s.store.WithOrg(ctx, org, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT calendar_id,google_event_id,synced_version FROM calendar_event_mappings
		 WHERE organization_id=$1 AND event_id=$2 AND connection_id=$3`, org, event.ID, conn.ID).
			Scan(&mappedCalendar, &googleID, &syncedVersion)
	})
	if err != nil && err != pgx.ErrNoRows {
		return err
	}
	if googleID == "" {
		googleID, mappedCalendar = googleEventID(event.ID), conn.CalendarID
	}
	if syncedVersion >= event.Version {
		return nil
	}
	path := "/calendars/" + url.PathEscape(mappedCalendar) + "/events"
	if event.Status == "CANCELLED" {
		if syncedVersion == 0 {
			return nil
		}
		status, err := googleCall(ctx, client, http.MethodDelete, path+"/"+url.PathEscape(googleID), nil, nil)
		if err != nil && status != http.StatusNotFound && status != http.StatusGone {
			s.markConnectionError(ctx, org, conn.UserID, messages.CalendarRemoveFailed)
			return err
		}
	} else {
		body := map[string]any{
			"id":          googleID,
			"summary":     event.Title,
			"description": describeEvent(event, plan, s.cfg.PublicURL),
			"location":    event.Location,
			"start":       map[string]any{"dateTime": event.StartsAt.Format(time.RFC3339), "timeZone": event.Timezone},
			"end":         map[string]any{"dateTime": event.EndsAt.Format(time.RFC3339), "timeZone": event.Timezone},
			"source":      map[string]any{"title": "Football Coach AI", "url": s.cfg.PublicURL + "/calendar"},
		}
		status, err := googleCall(ctx, client, http.MethodPut, path+"/"+url.PathEscape(googleID), body, nil)
		if status == http.StatusNotFound {
			// A first export, or an event a user deleted in Google: insert with the same identifier.
			status, err = googleCall(ctx, client, http.MethodPost, path, body, nil)
			if status == http.StatusConflict {
				status, err = googleCall(ctx, client, http.MethodPut, path+"/"+url.PathEscape(googleID), body, nil)
			}
		}
		if err != nil {
			s.markConnectionError(ctx, org, conn.UserID, messages.CalendarExportRejected)
			return err
		}
	}
	return s.store.WithOrg(ctx, org, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO calendar_event_mappings(id,organization_id,event_id,connection_id,google_event_id,calendar_id,synced_version,last_synced_at)
		 VALUES($1,$2,$3,$4,$5,$6,$7,now())
		 ON CONFLICT(organization_id,event_id,connection_id) DO UPDATE SET synced_version=EXCLUDED.synced_version,last_synced_at=now()`,
			store.NewID(), org, event.ID, conn.ID, googleID, mappedCalendar, event.Version); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE oauth_connections SET last_synced_at=now(),status='CONNECTED',error='' WHERE organization_id=$1 AND id=$2`, org, conn.ID)
		return err
	})
}

// describeEvent puts the session plan inside the Google event, so the coach has it on the pitch.
func describeEvent(event Event, plan []byte, publicURL string) string {
	var out strings.Builder
	if event.Description != "" {
		out.WriteString(event.Description + "\n\n")
	}
	if len(plan) > 0 {
		var parsed struct {
			PrimaryObjective string `json:"primary_objective"`
			DurationMinutes  int    `json:"duration_minutes"`
			PlayerCount      int    `json:"player_count"`
			TrainingLoad     string `json:"training_load"`
			Activities       []struct {
				Title           string `json:"title"`
				DurationMinutes int    `json:"duration_minutes"`
			} `json:"activities"`
			Equipment []struct {
				Name     string `json:"name"`
				Quantity int    `json:"quantity"`
			} `json:"equipment"`
		}
		if json.Unmarshal(plan, &parsed) == nil {
			fmt.Fprintf(&out, "Objective: %s\nDuration: %d min\nPlayers: %d\nLoad: %s\n",
				parsed.PrimaryObjective, parsed.DurationMinutes, parsed.PlayerCount, parsed.TrainingLoad)
			if len(parsed.Activities) > 0 {
				out.WriteString("\nActivities:\n")
				for i, activity := range parsed.Activities {
					fmt.Fprintf(&out, "%d. %s (%d min)\n", i+1, activity.Title, activity.DurationMinutes)
				}
			}
			if len(parsed.Equipment) > 0 {
				out.WriteString("\nEquipment:\n")
				for _, item := range parsed.Equipment {
					fmt.Fprintf(&out, "%d x %s\n", item.Quantity, item.Name)
				}
			}
		}
	}
	if event.TrainingID != nil {
		fmt.Fprintf(&out, "\nFull plan: %s/training/%s\n", publicURL, *event.TrainingID)
	}
	return out.String()
}
