// Package curriculum owns multi-week development plans: blocks, linked sessions, AI drafts and
// mapping sessions onto the team's training days.
package curriculum

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/football-coach-ai/api/internal/ai"
	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/calendar"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/store"
)

type Service struct {
	cfg       config.Config
	store     *store.Store
	calendar  *calendar.Service
	assistant *ai.Assistant
	// now is replaceable so tests can pin "today" in the organization's time zone.
	now func() time.Time
}

func New(cfg config.Config, db *store.Store, events *calendar.Service, assistant *ai.Assistant) *Service {
	return &Service{cfg: cfg, store: db, calendar: events, assistant: assistant, now: time.Now}
}

func (s *Service) Routes(r chi.Router) {
	read := auth.Require("team:read")
	write := auth.Require("training:write")
	approve := auth.Require("training:approve")
	useAI := auth.Require("ai:use")
	schedule := auth.Require("calendar:write")
	r.With(read).Get("/curricula", s.list)
	r.With(write).Post("/curricula", s.create)
	r.With(write, useAI).Post("/curricula/generate", s.generate)
	r.With(read).Get("/curricula/{curriculum}", s.get)
	r.With(write).Patch("/curricula/{curriculum}", s.update)
	r.With(approve).Post("/curricula/{curriculum}/approve", s.approve)
	r.With(approve).Post("/curricula/{curriculum}/complete", s.complete)
	r.With(write).Post("/curricula/{curriculum}/archive", s.archive)
	r.With(write).Post("/curricula/{curriculum}/blocks/{block}/sessions", s.linkSession)
	r.With(write).Delete("/curricula/{curriculum}/blocks/{block}/sessions/{training}", s.unlinkSession)
	r.With(approve).Post("/curricula/{curriculum}/sessions/approve", s.approveSessions)
	r.With(write, useAI).Post("/curricula/{curriculum}/blocks/{block}/outlines/{outline}/draft", s.draftSession)
	r.With(schedule).Post("/curricula/{curriculum}/schedule/preview", s.previewSchedule)
	r.With(schedule).Post("/curricula/{curriculum}/schedule", s.confirmSchedule)
}

type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }
func fail(status int, message string) error {
	return &apiError{status, message}
}

// modelError is a model call or model output that could not be used. The coach sees the
// friendly message; the cause is logged.
type modelError struct {
	message string
	cause   error
}

func (e *modelError) Error() string { return e.message }
func (e *modelError) Unwrap() error { return e.cause }

func errorResponse(err error) (int, string) {
	var api *apiError
	var model *modelError
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &api):
		return api.status, api.message
	case errors.Is(err, auth.ErrForbidden):
		return 403, "You do not have access to this team."
	case errors.Is(err, pgx.ErrNoRows):
		return 404, "Resource not found."
	case errors.Is(err, ai.ErrUnconfigured):
		return 503, "The AI assistant is not configured on this server; set GEMINI_API_KEY."
	case errors.Is(err, ai.ErrBudget):
		return 429, ai.ErrBudget.Error()
	case errors.As(err, &model):
		return 502, model.message
	case errors.As(err, &pg):
		switch pg.Code {
		case "23505":
			return 409, "That record already exists."
		case "23503":
			return 400, "A referenced record is unavailable in this organization."
		case "23514", "22P02", "22007", "22008":
			return 400, "One or more values are outside the permitted range."
		case "23P01":
			return 409, "These dates overlap another active curriculum for this team. Complete or archive it first."
		}
	}
	return 500, "The request could not be completed; please retry."
}

func respond(w http.ResponseWriter, r *http.Request, err error) {
	status, message := errorResponse(err)
	if status >= 500 {
		cause := err.Error()
		var model *modelError
		if errors.As(err, &model) && model.cause != nil {
			cause = model.cause.Error()
		}
		slog.ErrorContext(r.Context(), "curriculum request failed", "path", r.URL.Path, "status", status, "error", cause)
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
