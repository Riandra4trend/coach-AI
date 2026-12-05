// Package analytics computes team, player and training-balance trends from stored records.
// Every figure is derived from rows in PostgreSQL and carries its sample size; a metric with
// no underlying data is null rather than zero, and nothing is estimated or invented.
package analytics

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"google.golang.org/genai"

	"github.com/football-coach-ai/api/internal/ai"
	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/messages"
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

// fail is an error with the status and message the coach should see. Database errors and
// forbidden teams are mapped once, and 5xx logged with their cause, by httpx.Fail.
func fail(status int, message string) error {
	return apperr.FromStatus(status, message)
}

func (s *Service) run(w http.ResponseWriter, r *http.Request, fn func(tx pgx.Tx) error) bool {
	p := auth.Current(r.Context())
	if err := s.store.WithIdentity(r.Context(), p.OrganizationID, p.UserID, fn); err != nil {
		httpx.Fail(w, r, err)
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
		return fail(400, messages.AnalyticsTeamIDIsRequiredAndMust)
	}
	return nil
}
