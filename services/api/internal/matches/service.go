// Package matches owns fixtures, results, team and player match statistics, match events,
// coach observations and AI match reviews grounded in those records.
package matches

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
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

// fail is an error with the status and message the coach should see. Database errors, forbidden
// teams and the assistant's sentinels are mapped once, and 5xx logged with their cause, by httpx.Fail.
func fail(status int, message string) error {
	return apperr.FromStatus(status, message)
}

// modelError is a model failure the coach can act on: a 502 with this message; the cause is
// logged, not shown.
func modelError(message string, cause error) error {
	return apperr.Wrap(apperr.KindUpstream, message, cause)
}

// reviewFailure keeps the assistant's typed errors (a model failure already carries the sentence
// the coach should read) and hides anything else behind the review's own message.
func reviewFailure(err error) error {
	if _, typed := apperr.As(err); typed {
		return err
	}
	return modelError(messages.ReviewFailed, err)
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
