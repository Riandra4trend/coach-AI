// Package analytics computes team, player and training-balance trends from stored records.
// Every figure is derived from rows in PostgreSQL and carries its sample size; a metric with
// no underlying data is null rather than zero, and nothing is estimated or invented.
package analytics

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
	"google.golang.org/genai"

	"github.com/football-coach-ai/api/internal/ai"
	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/store"
)

// generator is the part of ai.Assistant this package uses, so tests can substitute a model.
type generator interface {
	Available() bool
	Generate(ctx context.Context, p auth.Principal, system, prompt string, schema *genai.Schema, out any) error
}

type Service struct {
	cfg   config.Config
	store *store.Store
	model generator
	now   func() time.Time
}

func New(cfg config.Config, db *store.Store, assistant *ai.Assistant) *Service {
	return &Service{cfg: cfg, store: db, model: assistant, now: time.Now}
}

func (s *Service) Routes(r chi.Router) {
	read := auth.Require("team:read")
	r.With(read).Get("/analytics/team", s.teamAnalytics)
	r.With(read).Get("/analytics/players", s.playerList)
	r.With(read).Get("/analytics/players/{player}", s.playerDetail)
	r.With(read).Get("/analytics/themes", s.themeCatalog)
	// Insights read the same team metrics, so they need both the read and the assistant permission.
	r.With(read, auth.Require("ai:use")).Post("/analytics/insights", s.insights)
}

type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }
func fail(status int, message string) error {
	return &apiError{status, message}
}

func respond(w http.ResponseWriter, r *http.Request, err error) {
	status, message := 500, "The request could not be completed; please retry."
	var api *apiError
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &api):
		status, message = api.status, api.message
	case errors.Is(err, auth.ErrForbidden):
		status, message = 403, "You do not have access to this team."
	case errors.Is(err, pgx.ErrNoRows):
		status, message = 404, "Resource not found."
	case errors.As(err, &pg):
		switch pg.Code {
		case "23505", "23P01":
			status, message = 409, "That record already exists."
		case "23503":
			status, message = 400, "A referenced record is unavailable in this organization."
		case "23514", "22P02", "22007", "22008":
			status, message = 400, "One or more values are outside the permitted range."
		}
	}
	if status >= 500 {
		slog.ErrorContext(r.Context(), "analytics request failed", "path", r.URL.Path, "error", err.Error())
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

// teamParam validates the team_id query or body value before any query runs, so a missing
// team is a 400 the coach can fix rather than an opaque 403.
func teamParam(teamID string) error {
	if !auth.ValidID(teamID) {
		return fail(400, "team_id is required and must be a team identifier.")
	}
	return nil
}
