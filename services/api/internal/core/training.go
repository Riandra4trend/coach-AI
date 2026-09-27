package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/store"
	"github.com/football-coach-ai/api/internal/training"
)

type Citation struct {
	ID         string `json:"id"`
	DocumentID string `json:"document_id"`
	Title      string `json:"title"`
	Section    string `json:"section"`
	Page       int    `json:"page"`
	Excerpt    string `json:"excerpt"`
}

type trainingResponse struct {
	training.Session
	Citations []Citation `json:"citations"`
}

func (s *Service) listTraining(w http.ResponseWriter, r *http.Request) {
	teamID := r.URL.Query().Get("team_id")
	p := auth.Current(r.Context())
	items := make([]training.Session, 0)
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, teamID); err != nil {
			return err
		}
		rows, err := tx.Query(r.Context(), `SELECT `+training.Columns+` FROM training_sessions
		 WHERE organization_id=$1 AND team_id=$2 ORDER BY created_at DESC,id LIMIT 200`, p.OrganizationID, teamID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			session, err := training.Scan(rows)
			if err != nil {
				return err
			}
			items = append(items, session)
		}
		return rows.Err()
	}) {
		httpx.JSON(w, 200, map[string]any{"items": items})
	}
}

func (s *Service) createTraining(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TeamID string          `json:"team_id"`
		Plan   json.RawMessage `json:"plan"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	p := auth.Current(r.Context())
	var session training.Session
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, in.TeamID); err != nil {
			return err
		}
		var err error
		session, err = training.Insert(r.Context(), tx, p.OrganizationID, in.TeamID, p.UserID, "COACH_CREATED", in.Plan)
		if err != nil {
			return planError(err)
		}
		return audit(r.Context(), tx, "training.drafted", "training_session", session.ID, map[string]any{"origin": "COACH_CREATED"})
	}) {
		httpx.JSON(w, 201, trainingResponse{Session: session, Citations: []Citation{}})
	}
}

// planError turns validation failures into a 422 the coach can act on, while leaving
// genuine database faults as server errors.
func planError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) || errors.Is(err, pgx.ErrNoRows) || errors.Is(err, auth.ErrForbidden) {
		return err
	}
	// Everything else from plan parsing and persistence is a rejected plan the coach can fix.
	return fail(422, err.Error())
}

func (s *Service) loadTraining(ctx context.Context, tx pgx.Tx, id string, lock bool) (training.Session, error) {
	p := auth.Current(ctx)
	if !auth.ValidID(id) {
		return training.Session{}, fail(400, "Invalid training identifier.")
	}
	query := `SELECT ` + training.Columns + ` FROM training_sessions WHERE organization_id=$1 AND id=$2`
	if lock {
		query += " FOR UPDATE"
	}
	session, err := training.Scan(tx.QueryRow(ctx, query, p.OrganizationID, id))
	if err != nil {
		return training.Session{}, err
	}
	return session, auth.CheckTeam(ctx, tx, session.TeamID)
}

func (s *Service) citations(ctx context.Context, tx pgx.Tx, id string) ([]Citation, error) {
	p := auth.Current(ctx)
	rows, err := tx.Query(ctx, `SELECT c.id::text,c.document_id::text,d.title,c.section,c.page,left(c.chunk_text,600)
	 FROM training_source_references t
	 JOIN document_chunks c ON c.id=t.chunk_id
	 JOIN knowledge_documents d ON d.id=c.document_id
	 WHERE t.organization_id=$1 AND t.training_id=$2 AND d.deleted_at IS NULL AND c.version=d.active_version
	 ORDER BY d.title,c.chunk_index LIMIT 20`, p.OrganizationID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Citation, 0)
	for rows.Next() {
		var item Citation
		if err := rows.Scan(&item.ID, &item.DocumentID, &item.Title, &item.Section, &item.Page, &item.Excerpt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Service) getTraining(w http.ResponseWriter, r *http.Request) {
	p := auth.Current(r.Context())
	var response trainingResponse
	if s.run(w, r, func(tx pgx.Tx) error {
		session, err := s.loadTraining(r.Context(), tx, chi.URLParam(r, "session"), false)
		if err != nil {
			return err
		}
		if session.Feedback, err = training.LoadFeedback(r.Context(), tx, p.OrganizationID, session.ID); err != nil {
			return err
		}
		citations, err := s.citations(r.Context(), tx, session.ID)
		if err != nil {
			return err
		}
		response = trainingResponse{Session: session, Citations: citations}
		return nil
	}) {
		httpx.JSON(w, 200, response)
	}
}

func (s *Service) updateTraining(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Plan    json.RawMessage `json:"plan"`
		Version int             `json:"version"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version < 1 {
		respond(w, r, fail(400, "Include the version you are editing."))
		return
	}
	id := chi.URLParam(r, "session")
	p := auth.Current(r.Context())
	var session training.Session
	if s.run(w, r, func(tx pgx.Tx) error {
		current, err := s.loadTraining(r.Context(), tx, id, true)
		if err != nil {
			return err
		}
		if current.Version != in.Version {
			return fail(409, "This session changed since you opened it. Reload and reapply your edits.")
		}
		switch current.Status {
		case "SCHEDULED":
			return fail(409, "Cancel the scheduled calendar event before editing this session.")
		case "COMPLETED", "CANCELLED", "ARCHIVED":
			return fail(409, "Completed and archived sessions are kept as history. Duplicate this session to build on it.")
		}
		session, err = training.Update(r.Context(), tx, p.OrganizationID, id, in.Version, in.Plan)
		if err != nil {
			return planError(err)
		}
		return audit(r.Context(), tx, "training.updated", "training_session", id, map[string]any{"version": session.Version})
	}) {
		httpx.JSON(w, 200, session)
	}
}

// approveTraining is the coach's explicit decision. It is bound to the exact version the
// coach reviewed, so a plan edited in another tab cannot inherit the approval.
func (s *Service) approveTraining(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version int `json:"version"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	id := chi.URLParam(r, "session")
	p := auth.Current(r.Context())
	var session training.Session
	if s.run(w, r, func(tx pgx.Tx) error {
		current, err := s.loadTraining(r.Context(), tx, id, true)
		if err != nil {
			return err
		}
		if current.Version != in.Version {
			return fail(409, "This session changed since you reviewed it. Reload before approving.")
		}
		if current.Status != "DRAFT" {
			return fail(409, "Only draft sessions can be approved. This session is "+current.Status+".")
		}
		session, err = training.Scan(tx.QueryRow(r.Context(),
			`UPDATE training_sessions SET status='APPROVED',version=version+1,updated_at=now()
			 WHERE organization_id=$1 AND id=$2 AND version=$3 RETURNING `+training.Columns, p.OrganizationID, id, in.Version))
		if err != nil {
			return err
		}
		if _, err = tx.Exec(r.Context(), `INSERT INTO notifications(id,organization_id,user_id,title,body,href)
		 VALUES($1,$2,$3,$4,$5,$6)`, store.NewID(), p.OrganizationID, p.UserID, "Session approved",
			session.Title+" is approved and ready to schedule.", "/training/"+session.ID); err != nil {
			return err
		}
		return audit(r.Context(), tx, "training.approved", "training_session", id, map[string]any{"version": session.Version})
	}) {
		httpx.JSON(w, 200, session)
	}
}

// createFeedback closes the coaching loop: what actually happened becomes context for
// the next recommendation, which is why it is stored as structured team data.
func (s *Service) createFeedback(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Attendance        int    `json:"attendance"`
		ActualDuration    int    `json:"actual_duration"`
		RPE               int    `json:"rpe"`
		ObjectiveAchieved bool   `json:"objective_achieved"`
		Notes             string `json:"notes"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Attendance < 0 || in.Attendance > 100 || in.ActualDuration < 1 || in.ActualDuration > 600 || in.RPE < 1 || in.RPE > 10 {
		respond(w, r, fail(400, "Attendance 0-100, duration 1-600 minutes and RPE 1-10 are required."))
		return
	}
	id := chi.URLParam(r, "session")
	p := auth.Current(r.Context())
	var feedback training.Feedback
	if s.run(w, r, func(tx pgx.Tx) error {
		current, err := s.loadTraining(r.Context(), tx, id, true)
		if err != nil {
			return err
		}
		if current.Status == "DRAFT" || current.Status == "CANCELLED" || current.Status == "ARCHIVED" {
			return fail(409, "Record feedback for a session that was approved or delivered.")
		}
		feedback = training.Feedback{
			ID: store.NewID(), Attendance: in.Attendance, ActualDuration: in.ActualDuration,
			RPE: in.RPE, ObjectiveAchieved: in.ObjectiveAchieved, Notes: text(in.Notes, 4000), CreatedAt: time.Now(),
		}
		if _, err = tx.Exec(r.Context(), `INSERT INTO training_feedback(id,organization_id,training_id,attendance,
		 actual_duration,rpe,objective_achieved,notes,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			feedback.ID, p.OrganizationID, id, feedback.Attendance, feedback.ActualDuration, feedback.RPE,
			feedback.ObjectiveAchieved, feedback.Notes, p.UserID); err != nil {
			return err
		}
		if _, err = tx.Exec(r.Context(), `UPDATE training_sessions SET status='COMPLETED',version=version+1,updated_at=now()
		 WHERE organization_id=$1 AND id=$2 AND status IN ('APPROVED','SCHEDULED')`, p.OrganizationID, id); err != nil {
			return err
		}
		return audit(r.Context(), tx, "training.feedback", "training_session", id, map[string]any{"rpe": in.RPE})
	}) {
		httpx.JSON(w, 201, feedback)
	}
}

// Dashboard -----------------------------------------------------------------

type dashboardEvent struct {
	ID         string    `json:"id"`
	TeamID     string    `json:"team_id"`
	TrainingID *string   `json:"training_id"`
	Title      string    `json:"title"`
	EventType  string    `json:"event_type"`
	StartsAt   time.Time `json:"starts_at"`
	EndsAt     time.Time `json:"ends_at"`
	Timezone   string    `json:"timezone"`
	Location   string    `json:"location"`
	Status     string    `json:"status"`
	Version    int       `json:"version"`
}

func (s *Service) dashboard(w http.ResponseWriter, r *http.Request) {
	teamID := r.URL.Query().Get("team_id")
	p := auth.Current(r.Context())
	response := map[string]any{}
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, teamID); err != nil {
			return err
		}
		var teams, players, sessions, pendingApproval int
		if err := tx.QueryRow(r.Context(), `SELECT
		 (SELECT count(*) FROM teams t WHERE t.organization_id=$1 AND ($3 OR EXISTS(SELECT 1 FROM team_assignments a WHERE a.organization_id=t.organization_id AND a.team_id=t.id AND a.user_id=$4))),
		 (SELECT count(*) FROM players WHERE organization_id=$1 AND team_id=$2 AND status<>'INACTIVE'),
		 (SELECT count(*) FROM training_sessions WHERE organization_id=$1 AND team_id=$2),
		 (SELECT count(*) FROM training_sessions WHERE organization_id=$1 AND team_id=$2 AND status='DRAFT')`,
			p.OrganizationID, teamID, auth.AllTeams(p), p.UserID).Scan(&teams, &players, &sessions, &pendingApproval); err != nil {
			return err
		}
		events := make([]dashboardEvent, 0)
		rows, err := tx.Query(r.Context(), `SELECT id::text,team_id::text,training_id::text,title,event_type,starts_at,ends_at,timezone,location,status,version
		 FROM calendar_events WHERE organization_id=$1 AND team_id=$2 AND status<>'CANCELLED' AND ends_at>now()
		 ORDER BY starts_at LIMIT 10`, p.OrganizationID, teamID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var e dashboardEvent
			if err := rows.Scan(&e.ID, &e.TeamID, &e.TrainingID, &e.Title, &e.EventType, &e.StartsAt, &e.EndsAt, &e.Timezone, &e.Location, &e.Status, &e.Version); err != nil {
				rows.Close()
				return err
			}
			events = append(events, e)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		recent := make([]training.Session, 0)
		rows, err = tx.Query(r.Context(), `SELECT `+training.Columns+` FROM training_sessions
		 WHERE organization_id=$1 AND team_id=$2 ORDER BY updated_at DESC,id LIMIT 6`, p.OrganizationID, teamID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			session, err := training.Scan(rows)
			if err != nil {
				return err
			}
			recent = append(recent, session)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		// Training balance comes from delivered and planned objectives, never from a guess.
		focus := make([]map[string]any, 0)
		balance, err := tx.Query(r.Context(), `SELECT primary_objective,count(*)::int FROM training_sessions
		 WHERE organization_id=$1 AND team_id=$2 AND created_at>now()-interval '30 days'
		 GROUP BY primary_objective ORDER BY count(*) DESC,primary_objective LIMIT 8`, p.OrganizationID, teamID)
		if err != nil {
			return err
		}
		defer balance.Close()
		for balance.Next() {
			var objective string
			var count int
			if err := balance.Scan(&objective, &count); err != nil {
				return err
			}
			focus = append(focus, map[string]any{"objective": objective, "sessions": count})
		}
		if err := balance.Err(); err != nil {
			return err
		}
		response = map[string]any{
			"teams": teams, "players": players, "training_sessions": sessions, "pending_approval": pendingApproval,
			"upcoming_events": events, "recent_training": recent, "training_focus": focus,
		}
		return nil
	}) {
		httpx.JSON(w, 200, response)
	}
}
