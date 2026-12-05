// Package curriculum owns multi-week development plans: blocks, linked sessions, AI drafts and
// mapping sessions onto the team's training days.
package curriculum

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/ai"
	"github.com/football-coach-ai/api/internal/apperr"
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

// fail is an error with the status and message the coach should see. Database errors (including
// the overlapping-curriculum constraint), forbidden teams and the assistant's sentinels are mapped
// once, and 5xx logged with their cause, by httpx.Fail.
func fail(status int, message string) error {
	return apperr.FromStatus(status, message)
}

// modelError is a model call or model output that could not be used: a 502 whose message the
// coach sees, with the cause kept for the log. It is the one failure a second attempt can fix.
func modelError(message string, cause error) error {
	return apperr.Wrap(apperr.KindUpstream, message, cause)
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
