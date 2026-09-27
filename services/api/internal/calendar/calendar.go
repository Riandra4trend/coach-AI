package calendar

import (
	"context"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/riverqueue/river"
	"golang.org/x/oauth2"
)

type Service struct {
	store              *store.Store
	cfg                config.Config
	oauth              *oauth2.Config
	cipher             cipher.AEAD
	configurationError string
	queue              *river.Client[pgx.Tx]
	http               *http.Client
}

func New(cfg config.Config, db *store.Store) (*Service, error) {
	s := &Service{store: db, cfg: cfg, http: &http.Client{Timeout: 25 * time.Second}}
	s.configureGoogle()
	return s, nil
}

func (s *Service) SetQueue(queue *river.Client[pgx.Tx]) { s.queue = queue }

func (s *Service) Routes(r chi.Router) {
	r.Get("/calendar/events", s.listEvents)
	r.With(auth.Require("calendar:write")).Post("/calendar/events", s.createEvent)
	r.With(auth.Require("calendar:write")).Patch("/calendar/events/{event}", s.updateEvent)
	r.With(auth.Require("calendar:write")).Delete("/calendar/events/{event}", s.cancelEvent)
	r.With(auth.Require("calendar:write")).Get("/integrations/google-calendar", s.connectionStatus)
	r.With(auth.Require("calendar:write")).Post("/integrations/google-calendar/connect", s.connect)
	r.With(auth.Require("calendar:write")).Get("/integrations/google-calendar/calendars", s.listCalendars)
	r.With(auth.Require("calendar:write")).Patch("/integrations/google-calendar", s.selectCalendar)
	r.With(auth.Require("calendar:write")).Post("/integrations/google-calendar/sync", s.requestSync)
	r.With(auth.Require("calendar:write")).Delete("/integrations/google-calendar", s.disconnect)
}

func (s *Service) PublicRoutes(r chi.Router, a *auth.Service) {
	r.With(a.Session).Get("/auth/google-calendar/callback", s.callback)
}

type Event struct {
	ID             string             `json:"id"`
	OrganizationID string             `json:"organization_id"`
	TeamID         string             `json:"team_id"`
	TrainingID     *string            `json:"training_id"`
	FacilityID     *string            `json:"facility_id"`
	Title          string             `json:"title"`
	EventType      string             `json:"event_type"`
	StartsAt       time.Time          `json:"starts_at"`
	EndsAt         time.Time          `json:"ends_at"`
	Timezone       string             `json:"timezone"`
	Location       string             `json:"location"`
	Description    string             `json:"description"`
	Status         string             `json:"status"`
	Version        int                `json:"version"`
	RecurrenceRule string             `json:"recurrence_rule"`
	CreatedBy      string             `json:"created_by"`
	CreatedAt      time.Time          `json:"created_at"`
	UpdatedAt      time.Time          `json:"updated_at"`
	Warnings       []EquipmentWarning `json:"warnings,omitempty"`
}

type EquipmentWarning struct {
	Name      string `json:"name"`
	Required  int    `json:"required"`
	Available int    `json:"available"`
}

// EventInput is one event as the calendar endpoint or another scheduling workflow (such as a
// curriculum) submits it. Version is only read when an existing event is edited.
type EventInput struct {
	TeamID      string `json:"team_id"`
	TrainingID  string `json:"training_id"`
	FacilityID  string `json:"facility_id"`
	Title       string `json:"title"`
	EventType   string `json:"event_type"`
	StartsAt    string `json:"starts_at"`
	EndsAt      string `json:"ends_at"`
	Timezone    string `json:"timezone"`
	Location    string `json:"location"`
	Description string `json:"description"`
	Version     int    `json:"version"`
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (in *EventInput) validate() (time.Time, time.Time, error) {
	in.Title = strings.TrimSpace(in.Title)
	if !uuidPattern.MatchString(in.TeamID) || (in.TrainingID != "" && !uuidPattern.MatchString(in.TrainingID)) || (in.FacilityID != "" && !uuidPattern.MatchString(in.FacilityID)) {
		return time.Time{}, time.Time{}, problem(400, "team_id, training_id and facility_id must be UUIDs")
	}
	if in.Title == "" || len(in.Title) > 300 || len(in.Description) > 10000 || len(in.Location) > 1000 {
		return time.Time{}, time.Time{}, problem(400, "Provide a title of at most 300 characters, location at most 1000, and description at most 10000")
	}
	switch in.EventType {
	case "TRAINING", "MATCH", "FRIENDLY", "TOURNAMENT", "RECOVERY", "VIDEO_SESSION", "ASSESSMENT", "TEAM_MEETING", "INDIVIDUAL_SESSION":
	default:
		return time.Time{}, time.Time{}, problem(400, "Unsupported event_type")
	}
	if in.TrainingID != "" && in.EventType != "TRAINING" {
		return time.Time{}, time.Time{}, problem(400, "A training plan must be scheduled as a TRAINING event")
	}
	if in.Timezone == "" || in.Timezone == "Local" {
		return time.Time{}, time.Time{}, problem(400, "timezone must be a named IANA time zone, for example Europe/London")
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil {
		return time.Time{}, time.Time{}, problem(400, "timezone must be a valid IANA time zone")
	}
	return parseRange(in.StartsAt, in.EndsAt)
}

func parseRange(from, to string) (time.Time, time.Time, error) {
	start, err := time.Parse(time.RFC3339, from)
	if err != nil {
		return time.Time{}, time.Time{}, problem(400, "Start must be RFC3339 with an explicit UTC offset")
	}
	end, err := time.Parse(time.RFC3339, to)
	if err != nil {
		return time.Time{}, time.Time{}, problem(400, "End must be RFC3339 with an explicit UTC offset")
	}
	if !end.After(start) {
		return time.Time{}, time.Time{}, problem(400, "End must be after start")
	}
	return start, end, nil
}

const eventColumns = `id::text, organization_id::text, team_id::text, training_id::text, facility_id::text,
 title,event_type,starts_at,ends_at,timezone,location,description,status,version,recurrence_rule,created_by::text,created_at,updated_at`

func scanEvent(row pgx.Row) (Event, error) {
	var e Event
	err := row.Scan(&e.ID, &e.OrganizationID, &e.TeamID, &e.TrainingID, &e.FacilityID, &e.Title, &e.EventType,
		&e.StartsAt, &e.EndsAt, &e.Timezone, &e.Location, &e.Description, &e.Status, &e.Version, &e.RecurrenceRule,
		&e.CreatedBy, &e.CreatedAt, &e.UpdatedAt)
	return e, err
}

func checkTeam(ctx context.Context, tx pgx.Tx, id string) error {
	if err := auth.CheckTeam(ctx, tx, id); err != nil {
		return problem(403, "This team is not accessible")
	}
	return nil
}

func (s *Service) listEvents(w http.ResponseWriter, r *http.Request) {
	p := auth.Current(r.Context())
	from, to, err := parseRange(r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	if to.Sub(from) > 366*24*time.Hour {
		respondError(w, r, problem(400, "Calendar queries must span at most 366 days"))
		return
	}
	teamID := r.URL.Query().Get("team_id")
	if teamID != "" && !uuidPattern.MatchString(teamID) {
		respondError(w, r, problem(400, "team_id must be a UUID"))
		return
	}
	items := make([]Event, 0)
	err = s.store.WithIdentity(r.Context(), p.OrganizationID, p.UserID, func(tx pgx.Tx) error {
		// A linked player's team schedule is public to that player/parent, not its private training plan or notes.
		if p.Role == "PLAYER" || p.Role == "PARENT" {
			rows, err := tx.Query(r.Context(), `SELECT `+eventColumns+` FROM calendar_events e
			 WHERE e.organization_id=$1 AND ($2='' OR e.team_id=NULLIF($2,'')::uuid)
			 AND e.starts_at<$4 AND e.ends_at>$3 AND EXISTS (
			 SELECT 1 FROM players pl WHERE pl.organization_id=e.organization_id AND pl.team_id=e.team_id AND (
			 ($6='PLAYER' AND EXISTS(SELECT 1 FROM player_user_links l WHERE l.organization_id=pl.organization_id AND l.player_id=pl.id AND l.user_id=$5)) OR
			 ($6='PARENT' AND EXISTS(SELECT 1 FROM parent_player_links l WHERE l.organization_id=pl.organization_id AND l.player_id=pl.id AND l.user_id=$5))))
			 ORDER BY e.starts_at,e.id LIMIT 2001`, p.OrganizationID, teamID, from, to, p.UserID, p.Role)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				e, err := scanEvent(rows)
				if err != nil {
					return err
				}
				e.Description = ""
				e.TrainingID = nil
				e.CreatedBy = ""
				items = append(items, e)
			}
			return rows.Err()
		}
		if !auth.HasPermission(p, "team:read") {
			return problem(403, "Calendar access is not permitted")
		}
		allowed := []string{}
		if teamID != "" {
			if err := checkTeam(r.Context(), tx, teamID); err != nil {
				return err
			}
			allowed = append(allowed, teamID)
		} else {
			rows, err := tx.Query(r.Context(), `SELECT id::text FROM teams WHERE organization_id=$1`, p.OrganizationID)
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
				if auth.CheckTeam(r.Context(), tx, id) == nil {
					allowed = append(allowed, id)
				}
			}
		}
		rows, err := tx.Query(r.Context(), `SELECT `+eventColumns+` FROM calendar_events WHERE organization_id=$1 AND team_id=ANY($2::uuid[]) AND starts_at<$4 AND ends_at>$3 ORDER BY starts_at,id LIMIT 2001`, p.OrganizationID, allowed, from, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			e, err := scanEvent(rows)
			if err != nil {
				return err
			}
			items = append(items, e)
		}
		return rows.Err()
	})
	if err == nil && len(items) > 2000 {
		err = problem(422, "Too many events; choose a smaller date range or one team")
	}
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpx.JSON(w, 200, map[string]any{"items": items})
}

func (s *Service) createEvent(w http.ResponseWriter, r *http.Request) { s.saveEvent(w, r, false) }
func (s *Service) updateEvent(w http.ResponseWriter, r *http.Request) { s.saveEvent(w, r, true) }

func (s *Service) saveEvent(w http.ResponseWriter, r *http.Request, update bool) {
	var in EventInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	start, end, err := in.validate()
	if err != nil {
		respondError(w, r, err)
		return
	}
	id := store.NewID()
	if update {
		id = chi.URLParam(r, "event")
		if !uuidPattern.MatchString(id) || in.Version < 1 {
			respondError(w, r, problem(400, "A valid event and version are required"))
			return
		}
	}
	p := auth.Current(r.Context())
	var event Event
	err = s.store.WithIdentity(r.Context(), p.OrganizationID, p.UserID, func(tx pgx.Tx) error {
		var err error
		if update {
			event, err = s.writeEvent(r.Context(), tx, p, in, start, end, id, true)
		} else {
			event, err = s.CreateEvent(r.Context(), tx, p, in)
		}
		return err
	})
	if err != nil {
		respondError(w, r, err)
		return
	}
	status := 201
	if update {
		status = 200
	}
	httpx.JSON(w, status, event)
}

// CreateEvent validates and inserts one event inside the caller's transaction, applying the same
// rules as the calendar endpoint: team access, facility ownership, approved-plan linking, overlap
// rejection, equipment warnings, audit and Google Calendar export. A caller scheduling several
// events passes one transaction, so a single conflict rolls every event back.
func (s *Service) CreateEvent(ctx context.Context, tx pgx.Tx, p auth.Principal, in EventInput) (Event, error) {
	start, end, err := in.validate()
	if err != nil {
		return Event{}, err
	}
	return s.writeEvent(auth.WithPrincipal(ctx, p), tx, p, in, start, end, store.NewID(), false)
}

// ErrorStatus is the HTTP status and message the calendar endpoint sends for an error returned
// by CreateEvent, so other scheduling workflows report conflicts in the same words.
func ErrorStatus(err error) (int, string) { return errorResponse(err) }

// writeEvent is the single create/update path. The caller has validated the input.
func (s *Service) writeEvent(ctx context.Context, tx pgx.Tx, p auth.Principal, in EventInput, start, end time.Time, id string, update bool) (Event, error) {
	if err := checkTeam(ctx, tx, in.TeamID); err != nil {
		return Event{}, err
	}
	if update {
		old, err := scanEvent(tx.QueryRow(ctx, `SELECT `+eventColumns+` FROM calendar_events WHERE organization_id=$1 AND id=$2 FOR UPDATE`, p.OrganizationID, id))
		if err != nil {
			return Event{}, err
		}
		if err := checkTeam(ctx, tx, old.TeamID); err != nil {
			return Event{}, err
		}
		if old.Version != in.Version {
			return Event{}, problem(409, "Event changed; reload before editing")
		}
		if old.Status == "CANCELLED" {
			return Event{}, problem(409, "Cancelled events cannot be edited; create a new event")
		}
		if old.TeamID != in.TeamID || pointerValue(old.TrainingID) != in.TrainingID {
			return Event{}, problem(409, "An event's team and training link cannot be changed; cancel it and schedule a new event")
		}
	}
	if in.FacilityID != "" {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM facilities WHERE organization_id=$1 AND id=$2)`, p.OrganizationID, in.FacilityID).Scan(&exists); err != nil {
			return Event{}, err
		}
		if !exists {
			return Event{}, problem(404, "Facility not found")
		}
	}
	var plan []byte
	if in.TrainingID != "" {
		var status, team string
		if err := tx.QueryRow(ctx, `SELECT team_id::text,status,plan FROM training_sessions WHERE organization_id=$1 AND id=$2 FOR UPDATE`, p.OrganizationID, in.TrainingID).Scan(&team, &status, &plan); err != nil {
			return Event{}, err
		}
		if team != in.TeamID {
			return Event{}, problem(400, "Training belongs to a different team")
		}
		if (!update && status != "APPROVED") || (update && status != "SCHEDULED") {
			return Event{}, problem(409, "Only approved plans may be scheduled; existing linked plans must remain scheduled")
		}
	}
	var event Event
	var err error
	if update {
		event, err = scanEvent(tx.QueryRow(ctx, `UPDATE calendar_events SET facility_id=NULLIF($3,'')::uuid,title=$4,event_type=$5,starts_at=$6,ends_at=$7,timezone=$8,location=$9,description=$10,version=version+1,updated_at=now() WHERE organization_id=$1 AND id=$2 AND version=$11 RETURNING `+eventColumns, p.OrganizationID, id, in.FacilityID, in.Title, in.EventType, start, end, in.Timezone, in.Location, in.Description, in.Version))
	} else {
		event, err = scanEvent(tx.QueryRow(ctx, `INSERT INTO calendar_events(id,organization_id,team_id,training_id,facility_id,title,event_type,starts_at,ends_at,timezone,location,description,created_by) VALUES($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING `+eventColumns, id, p.OrganizationID, in.TeamID, in.TrainingID, in.FacilityID, in.Title, in.EventType, start, end, in.Timezone, in.Location, in.Description, p.UserID))
	}
	if err != nil {
		return Event{}, err
	}
	if in.TrainingID != "" && !update {
		if _, err := tx.Exec(ctx, `UPDATE training_sessions SET status='SCHEDULED',version=version+1,updated_at=now() WHERE organization_id=$1 AND id=$2 AND status='APPROVED'`, p.OrganizationID, in.TrainingID); err != nil {
			return Event{}, err
		}
	}
	if event.Warnings, err = equipmentWarnings(ctx, tx, p.OrganizationID, plan); err != nil {
		return Event{}, err
	}
	action := "calendar.created"
	if update {
		action = "calendar.updated"
	}
	if err := audit(ctx, tx, p, action, "calendar_event", id, map[string]any{"version": event.Version, "training_id": in.TrainingID, "warnings": event.Warnings}); err != nil {
		return Event{}, err
	}
	return event, s.enqueueEvent(ctx, tx, p, event.ID)
}

func (s *Service) cancelEvent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version   int  `json:"version"`
		Confirmed bool `json:"confirmed"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	id := chi.URLParam(r, "event")
	if !uuidPattern.MatchString(id) || in.Version < 1 || !in.Confirmed {
		respondError(w, r, problem(400, "Cancellation requires a valid event, version and confirmed=true"))
		return
	}
	p := auth.Current(r.Context())
	var event Event
	err := s.store.WithIdentity(r.Context(), p.OrganizationID, p.UserID, func(tx pgx.Tx) error {
		var err error
		event, err = scanEvent(tx.QueryRow(r.Context(), `SELECT `+eventColumns+` FROM calendar_events WHERE organization_id=$1 AND id=$2 FOR UPDATE`, p.OrganizationID, id))
		if err != nil {
			return err
		}
		if err := checkTeam(r.Context(), tx, event.TeamID); err != nil {
			return err
		}
		if event.Version != in.Version {
			return problem(409, "Event changed; reload before cancelling")
		}
		if event.Status == "CANCELLED" {
			return nil
		}
		event, err = scanEvent(tx.QueryRow(r.Context(), `UPDATE calendar_events SET status='CANCELLED',version=version+1,updated_at=now() WHERE organization_id=$1 AND id=$2 RETURNING `+eventColumns, p.OrganizationID, id))
		if err != nil {
			return err
		}
		if event.TrainingID != nil {
			// The plan's approval survives cancellation of its time slot, so it can be rescheduled.
			if _, err := tx.Exec(r.Context(), `UPDATE training_sessions SET status='APPROVED',version=version+1,updated_at=now() WHERE organization_id=$1 AND id=$2 AND status='SCHEDULED'`, p.OrganizationID, *event.TrainingID); err != nil {
				return err
			}
		}
		if err := audit(r.Context(), tx, p, "calendar.cancelled", "calendar_event", id, map[string]any{"version": event.Version}); err != nil {
			return err
		}
		return s.enqueueEvent(r.Context(), tx, p, id)
	})
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpx.JSON(w, 200, event)
}

func equipmentWarnings(ctx context.Context, tx pgx.Tx, org string, raw []byte) ([]EquipmentWarning, error) {
	warnings := []EquipmentWarning{}
	if len(raw) == 0 {
		return warnings, nil
	}
	var plan struct {
		Equipment []struct {
			Name     string `json:"name"`
			Quantity int    `json:"quantity"`
		} `json:"equipment"`
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		return nil, err
	}
	if len(plan.Equipment) == 0 {
		return warnings, nil
	}
	rows, err := tx.Query(ctx, `SELECT lower(trim(name)),sum(quantity)::int FROM equipment_inventory WHERE organization_id=$1 AND condition NOT IN ('BROKEN','UNUSABLE') GROUP BY lower(trim(name))`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	available := map[string]int{}
	for rows.Next() {
		var name string
		var count int
		if err := rows.Scan(&name, &count); err != nil {
			return nil, err
		}
		available[name] = count
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, item := range plan.Equipment {
		count := available[strings.ToLower(strings.TrimSpace(item.Name))]
		if item.Quantity > count {
			warnings = append(warnings, EquipmentWarning{Name: item.Name, Required: item.Quantity, Available: count})
		}
	}
	return warnings, nil
}

func pointerValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string              { return e.message }
func problem(status int, message string) error { return &apiError{status, message} }

func respondError(w http.ResponseWriter, r *http.Request, err error) {
	status, message := errorResponse(err)
	if status >= 500 {
		slog.ErrorContext(r.Context(), "calendar request failed", "path", r.URL.Path, "error", message)
	}
	httpx.Error(w, status, message)
}

func errorResponse(err error) (int, string) {
	var api *apiError
	if errors.As(err, &api) {
		return api.status, api.message
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return 404, "Resource not found"
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23P01":
			return 409, "The team or facility already has an overlapping event"
		case "23505":
			return 409, "This training is already scheduled or the resource already exists"
		case "23503":
			return 400, "A referenced resource is unavailable in this organization"
		case "22P02", "23514":
			return 400, "Invalid calendar input"
		}
	}
	return 500, "Calendar operation failed; please retry"
}

func audit(ctx context.Context, tx pgx.Tx, p auth.Principal, action, resource, id string, metadata any) error {
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_logs(id,organization_id,actor_id,action,resource_type,resource_id,metadata) VALUES($1,$2,$3,$4,$5,$6,$7)`, store.NewID(), p.OrganizationID, p.UserID, action, resource, id, raw)
	return err
}

func connectionAAD(org, user string) []byte {
	return []byte(fmt.Sprintf("google_calendar:%s:%s", org, user))
}
