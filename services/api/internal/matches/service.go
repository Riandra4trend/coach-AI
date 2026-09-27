// Package matches owns fixtures, results, team and player match statistics, match events,
// coach observations and AI match reviews grounded in those records.
package matches

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/genai"

	"github.com/football-coach-ai/api/internal/ai"
	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/rag"
	"github.com/football-coach-ai/api/internal/store"
)

// generator is the part of the shared assistant a review needs. It is an interface so the
// review's validation and persistence can be tested without a live model.
type generator interface {
	Available() bool
	Generate(ctx context.Context, p auth.Principal, system, prompt string, schema *genai.Schema, out any) error
	Search(ctx context.Context, orgID, query string, limit int) ([]rag.Citation, error)
	Reauthorize(ctx context.Context, orgID string, ids []string) ([]rag.Citation, error)
}

type Service struct {
	cfg   config.Config
	store *store.Store
	model generator
	now   func() time.Time
}

// New takes the shared assistant; a nil assistant reports itself unavailable, so reviews answer
// with an actionable 503 while every other match feature keeps working.
func New(cfg config.Config, db *store.Store, assistant *ai.Assistant) *Service {
	return &Service{cfg: cfg, store: db, model: assistant, now: time.Now}
}

func (s *Service) Routes(r chi.Router) {
	read := auth.Require("team:read")
	write := auth.Require("match:write")
	r.With(read).Get("/matches", s.listMatches)
	r.With(write).Post("/matches", s.createMatch)
	r.With(read).Get("/matches/{match}", s.getMatch)
	r.With(write).Patch("/matches/{match}", s.updateMatch)
	r.With(write).Delete("/matches/{match}", s.deleteMatch)
	r.With(write).Put("/matches/{match}/player-stats", s.replacePlayerStats)
	r.With(write).Post("/matches/{match}/events", s.createEvent)
	r.With(write).Delete("/matches/{match}/events/{event}", s.deleteEvent)
	r.With(read).Get("/matches/{match}/event-summary", s.eventSummary)
	r.With(write, auth.Require("ai:use")).Post("/matches/{match}/review", s.createReview)
	r.With(read).Get("/matches/{match}/reviews", s.listReviews)

	r.With(read).Get("/observations", s.listObservations)
	r.With(write).Post("/observations", s.createObservation)
	// Deletion is decided per record (author or team:write), so the route only requires read access.
	r.With(read).Delete("/observations/{observation}", s.deleteObservation)
}

type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }
func fail(status int, message string) error {
	return &apiError{status, message}
}

// modelError is a model failure the coach can act on; the cause is logged, not shown.
type modelError struct {
	message string
	cause   error
}

func (e *modelError) Error() string { return e.message + ": " + e.cause.Error() }
func (e *modelError) Unwrap() error { return e.cause }

func respond(w http.ResponseWriter, r *http.Request, err error) {
	status, message := 500, "The request could not be completed; please retry."
	var api *apiError
	var model *modelError
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &api):
		status, message = api.status, api.message
	case errors.Is(err, ai.ErrUnconfigured):
		status, message = 503, "AI match reviews are unavailable: "+ai.ErrUnconfigured.Error()+"."
	case errors.Is(err, ai.ErrBudget):
		status, message = 429, ai.ErrBudget.Error()
	case errors.As(err, &model):
		status, message = 502, model.message
	case errors.Is(err, auth.ErrForbidden):
		status, message = 403, "You do not have access to this team."
	case errors.Is(err, pgx.ErrNoRows):
		status, message = 404, "Resource not found."
	case errors.As(err, &pg):
		switch pg.Code {
		case "23505":
			status, message = 409, "That record already exists."
		case "23503":
			status, message = 400, "A referenced record is unavailable in this organization."
		case "23514", "22P02", "22007", "22008", "22003":
			status, message = 400, "One or more values are outside the permitted range."
		case "23P01":
			status, message = 409, "That conflicts with an existing record."
		}
	}
	if status >= 500 {
		slog.ErrorContext(r.Context(), "matches request failed", "path", r.URL.Path, "status", status, "error", err.Error())
	}
	httpx.Error(w, status, message)
}

func (s *Service) run(w http.ResponseWriter, r *http.Request, fn func(tx pgx.Tx) error) bool {
	p := auth.Current(r.Context())
	if err := s.store.WithIdentity(r.Context(), p.OrganizationID, p.UserID, fn); err != nil {
		respond(w, r, err)
		return false
	}
	return true
}

func audit(ctx context.Context, tx pgx.Tx, action, resource, id string, metadata any) error {
	p := auth.Current(ctx)
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_logs(id,organization_id,actor_id,action,resource_type,resource_id,metadata)
	 VALUES($1,$2,$3,$4,$5,$6,$7)`, store.NewID(), p.OrganizationID, p.UserID, action, resource, id, raw)
	return err
}

// text trims and bounds free text by characters, so a multi-byte name is never cut mid-rune.
func text(value string, max int) string {
	value = strings.TrimSpace(value)
	if runes := []rune(value); len(runes) > max {
		return string(runes[:max])
	}
	return value
}

func tooLong(value string, max int) bool { return len([]rune(value)) > max }

// organizationLocation is the academy's time zone: dates a coach types or reads are local dates.
func organizationLocation(ctx context.Context, tx pgx.Tx, orgID string) (*time.Location, error) {
	var zone string
	if err := tx.QueryRow(ctx, `SELECT timezone FROM organizations WHERE id=$1`, orgID).Scan(&zone); err != nil {
		return nil, err
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return time.UTC, nil
	}
	return location, nil
}

// Tools are the read-only chat tools this module contributes.
func (s *Service) Tools() []ai.Tool { return s.tools() }
