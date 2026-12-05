package training

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/messages"
)

// Columns is the single projection used by every reader so the API shape cannot drift.
const Columns = `id::text,organization_id::text,team_id::text,title,primary_objective,duration_minutes,
 training_load,player_count,origin,status,plan,version,created_by::text,created_at,updated_at`

type Session struct {
	ID               string          `json:"id"`
	OrganizationID   string          `json:"organization_id"`
	TeamID           string          `json:"team_id"`
	Title            string          `json:"title"`
	PrimaryObjective string          `json:"primary_objective"`
	DurationMinutes  int             `json:"duration_minutes"`
	TrainingLoad     string          `json:"training_load"`
	PlayerCount      int             `json:"player_count"`
	Origin           string          `json:"origin"`
	Status           string          `json:"status"`
	Plan             json.RawMessage `json:"plan"`
	Version          int             `json:"version"`
	CreatedBy        string          `json:"created_by"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
	Feedback         []Feedback      `json:"feedback,omitempty"`
	Sources          []string        `json:"source_ids,omitempty"`
}

type Feedback struct {
	ID                string    `json:"id"`
	Attendance        int       `json:"attendance"`
	ActualDuration    int       `json:"actual_duration"`
	RPE               int       `json:"rpe"`
	ObjectiveAchieved bool      `json:"objective_achieved"`
	Notes             string    `json:"notes"`
	CreatedAt         time.Time `json:"created_at"`
}

func Scan(row pgx.Row) (Session, error) {
	var s Session
	err := row.Scan(&s.ID, &s.OrganizationID, &s.TeamID, &s.Title, &s.PrimaryObjective, &s.DurationMinutes,
		&s.TrainingLoad, &s.PlayerCount, &s.Origin, &s.Status, &s.Plan, &s.Version, &s.CreatedBy, &s.CreatedAt, &s.UpdatedAt)
	return s, err
}

// Insert validates the plan, derives the queryable columns from it, and records which
// retrieved knowledge chunks the plan claims, so a citation cannot be invented after the fact.
func Insert(ctx context.Context, tx pgx.Tx, orgID, teamID, createdBy, origin string, raw []byte) (Session, error) {
	if origin != "AI_GENERATED" && origin != "COACH_CREATED" {
		return Session{}, fmt.Errorf("training origin must be AI_GENERATED or COACH_CREATED")
	}
	plan, err := Parse(raw)
	if err != nil {
		return Session{}, err
	}
	normalized, err := json.Marshal(plan)
	if err != nil {
		return Session{}, err
	}
	session, err := Scan(tx.QueryRow(ctx,
		`INSERT INTO training_sessions(id,organization_id,team_id,title,primary_objective,duration_minutes,
		  training_load,player_count,origin,plan,created_by)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING `+Columns,
		uuid.NewString(), orgID, teamID, plan.Title, plan.PrimaryObjective, plan.DurationMinutes,
		plan.TrainingLoad, plan.PlayerCount, origin, normalized, createdBy))
	if err != nil {
		return Session{}, err
	}
	return session, SaveSources(ctx, tx, orgID, session.ID, plan.SourceIDs)
}

// Update keeps approval honest: an edited plan returns to DRAFT and must be approved again.
func Update(ctx context.Context, tx pgx.Tx, orgID, id string, version int, raw []byte) (Session, error) {
	plan, err := Parse(raw)
	if err != nil {
		return Session{}, err
	}
	normalized, err := json.Marshal(plan)
	if err != nil {
		return Session{}, err
	}
	session, err := Scan(tx.QueryRow(ctx,
		`UPDATE training_sessions SET title=$3,primary_objective=$4,duration_minutes=$5,training_load=$6,
		  player_count=$7,plan=$8,status='DRAFT',version=version+1,updated_at=now()
		 WHERE organization_id=$1 AND id=$2 AND version=$9 RETURNING `+Columns,
		orgID, id, plan.Title, plan.PrimaryObjective, plan.DurationMinutes, plan.TrainingLoad,
		plan.PlayerCount, normalized, version))
	if err != nil {
		return Session{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM training_source_references WHERE organization_id=$1 AND training_id=$2`, orgID, id); err != nil {
		return Session{}, err
	}
	return session, SaveSources(ctx, tx, orgID, id, plan.SourceIDs)
}

// SaveSources rejects any chunk the organization cannot currently read, so a stored plan
// never cites a deleted, superseded, or foreign document.
func SaveSources(ctx context.Context, tx pgx.Tx, orgID, trainingID string, ids []string) error {
	for _, chunk := range ids {
		if _, err := uuid.Parse(chunk); err != nil {
			return invalid(messages.PlanSourceInvalid, err)
		}
		var ok bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM document_chunks c JOIN knowledge_documents d ON d.id=c.document_id
		 WHERE c.id=$1 AND d.deleted_at IS NULL AND c.version=d.active_version)`, chunk).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return invalid(messages.PlanSourceInactive, nil)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO training_source_references(id,organization_id,training_id,chunk_id)
		 VALUES($1,$2,$3,$4)`, uuid.NewString(), orgID, trainingID, chunk); err != nil {
			return err
		}
	}
	return nil
}

func LoadFeedback(ctx context.Context, tx pgx.Tx, orgID, trainingID string) ([]Feedback, error) {
	rows, err := tx.Query(ctx, `SELECT id::text,attendance,actual_duration,rpe,objective_achieved,notes,created_at
	 FROM training_feedback WHERE organization_id=$1 AND training_id=$2 ORDER BY created_at DESC LIMIT 50`, orgID, trainingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Feedback, 0)
	for rows.Next() {
		var f Feedback
		if err := rows.Scan(&f.ID, &f.Attendance, &f.ActualDuration, &f.RPE, &f.ObjectiveAchieved, &f.Notes, &f.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, f)
	}
	return items, rows.Err()
}

var ErrEditable = apperr.New(apperr.KindConflict, messages.TrainingNotEditable)
