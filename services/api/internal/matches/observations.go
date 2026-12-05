package matches

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/messages"
	"github.com/football-coach-ai/api/internal/store"
)

var (
	ObservationCategories = []string{"TECHNICAL", "TACTICAL", "PHYSICAL", "PSYCHOLOGICAL", "SOCIAL", "GENERAL"}
	Severities            = []string{"LOW", "NORMAL", "HIGH"}
)

// Observation is a coach's own statement. It is never written by the model, and it is shown
// and passed to the model labelled as the coach's words.
type Observation struct {
	ID            string     `json:"id"`
	TeamID        string     `json:"team_id"`
	PlayerID      *string    `json:"player_id"`
	PlayerName    *string    `json:"player_name"`
	MatchID       *string    `json:"match_id"`
	MatchOpponent *string    `json:"match_opponent"`
	MatchStartsAt *time.Time `json:"match_starts_at"`
	TrainingID    *string    `json:"training_id"`
	TrainingTitle *string    `json:"training_title"`
	Category      string     `json:"category"`
	Observation   string     `json:"observation"`
	Severity      string     `json:"severity"`
	Tags          []string   `json:"tags"`
	CreatedBy     string     `json:"created_by"`
	AuthorName    string     `json:"author_name"`
	CreatedAt     time.Time  `json:"created_at"`
	CanDelete     bool       `json:"can_delete"`
}

type observationFilter struct {
	ID, TeamID, MatchID, PlayerID, TrainingID, Category string
	Limit                                               int
}

// canDeleteObservation: the author may withdraw their own statement; staff who manage the team
// (team:write) may remove any.
func canDeleteObservation(p auth.Principal, createdBy string) bool {
	if auth.HasPermission(p, "team:write") {
		return true
	}
	return createdBy == p.UserID && auth.HasPermission(p, "match:write")
}

func queryObservations(ctx context.Context, tx pgx.Tx, f observationFilter) ([]Observation, error) {
	p := auth.Current(ctx)
	rows, err := tx.Query(ctx, `SELECT o.id::text,o.team_id::text,o.player_id::text,
	 CASE WHEN pl.id IS NULL THEN NULL ELSE trim(pl.first_name||' '||pl.last_name) END,
	 o.match_id::text,m.opponent,m.starts_at,o.training_id::text,t.title,o.category,o.observation,o.severity,o.tags,
	 o.created_by::text,coalesce(u.name,''),o.created_at
	 FROM coach_observations o
	 LEFT JOIN players pl ON pl.organization_id=o.organization_id AND pl.id=o.player_id
	 LEFT JOIN matches m ON m.organization_id=o.organization_id AND m.id=o.match_id
	 LEFT JOIN training_sessions t ON t.organization_id=o.organization_id AND t.id=o.training_id
	 LEFT JOIN users u ON u.id=o.created_by
	 WHERE o.organization_id=$1 AND o.team_id=$2
	  AND ($3='' OR o.match_id=NULLIF($3,'')::uuid) AND ($4='' OR o.player_id=NULLIF($4,'')::uuid)
	  AND ($5='' OR o.training_id=NULLIF($5,'')::uuid) AND ($6='' OR o.category=$6) AND ($8='' OR o.id=NULLIF($8,'')::uuid)
	 ORDER BY o.created_at DESC,o.id LIMIT $7`,
		p.OrganizationID, f.TeamID, f.MatchID, f.PlayerID, f.TrainingID, f.Category, f.Limit, f.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Observation, 0)
	for rows.Next() {
		var o Observation
		if err := rows.Scan(&o.ID, &o.TeamID, &o.PlayerID, &o.PlayerName, &o.MatchID, &o.MatchOpponent, &o.MatchStartsAt,
			&o.TrainingID, &o.TrainingTitle, &o.Category, &o.Observation, &o.Severity, &o.Tags, &o.CreatedBy,
			&o.AuthorName, &o.CreatedAt); err != nil {
			return nil, err
		}
		if o.Tags == nil {
			o.Tags = []string{}
		}
		o.CanDelete = canDeleteObservation(p, o.CreatedBy)
		items = append(items, o)
	}
	return items, rows.Err()
}

func optionalID(value, field string) (string, error) {
	value = strings.TrimSpace(value)
	if value != "" && !auth.ValidID(value) {
		return "", fail(400, fmt.Sprintf(messages.MatchesMustBeValidIdentifier, field))
	}
	return value, nil
}

func (s *Service) listObservations(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	f := observationFilter{TeamID: query.Get("team_id"), Limit: 50}
	if !auth.ValidID(f.TeamID) {
		httpx.Fail(w, r, fail(400, messages.MatchesTeamIDIsRequiredAndMust))
		return
	}
	var err error
	if f.MatchID, err = optionalID(query.Get("match_id"), "match_id"); err == nil {
		if f.PlayerID, err = optionalID(query.Get("player_id"), "player_id"); err == nil {
			f.TrainingID, err = optionalID(query.Get("training_id"), "training_id")
		}
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	f.Category = strings.ToUpper(strings.TrimSpace(query.Get("category")))
	if raw := query.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			httpx.Fail(w, r, fail(400, messages.MatchesLimitMustBeBetween1And))
			return
		}
		f.Limit = parsed
	}
	var items []Observation
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, f.TeamID); err != nil {
			return err
		}
		var err error
		items, err = queryObservations(r.Context(), tx, f)
		return err
	}) {
		httpx.JSON(w, 200, map[string]any{"items": items})
	}
}

type observationInput struct {
	TeamID      string   `json:"team_id"`
	PlayerID    string   `json:"player_id"`
	MatchID     string   `json:"match_id"`
	TrainingID  string   `json:"training_id"`
	Category    string   `json:"category"`
	Observation string   `json:"observation"`
	Severity    string   `json:"severity"`
	Tags        []string `json:"tags"`
}

// normaliseTag keeps tags comparable across coaches: "Build up" and "build_up" are one tag.
func normaliseTag(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(tag))
	var builder strings.Builder
	underscore := false
	for _, r := range tag {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r):
			builder.WriteRune(r)
			underscore = false
		case r == ' ' || r == '-' || r == '_':
			if builder.Len() > 0 && !underscore {
				builder.WriteByte('_')
				underscore = true
			}
		}
	}
	return strings.TrimRight(builder.String(), "_")
}

func (in *observationInput) clean() error {
	var err error
	if !auth.ValidID(in.TeamID) {
		return fail(400, messages.MatchesTeamIDMustBeValidTeam)
	}
	if in.PlayerID, err = optionalID(in.PlayerID, "player_id"); err != nil {
		return err
	}
	if in.MatchID, err = optionalID(in.MatchID, "match_id"); err != nil {
		return err
	}
	if in.TrainingID, err = optionalID(in.TrainingID, "training_id"); err != nil {
		return err
	}
	in.Category = strings.ToUpper(strings.TrimSpace(in.Category))
	if !member(ObservationCategories, in.Category) {
		return fail(400, messages.MatchesCategoryMustBeTechnicalTacticalPhysical)
	}
	in.Severity = strings.ToUpper(strings.TrimSpace(in.Severity))
	if in.Severity == "" {
		in.Severity = "NORMAL"
	}
	if !member(Severities, in.Severity) {
		return fail(400, messages.MatchesSeverityMustBeLowNormalOr)
	}
	in.Observation = strings.TrimSpace(in.Observation)
	if len([]rune(in.Observation)) < 3 || tooLong(in.Observation, 2000) {
		return fail(400, messages.MatchesWriteObservationIn3To2000)
	}
	tags := make([]string, 0, len(in.Tags))
	seen := map[string]bool{}
	for _, raw := range in.Tags {
		tag := normaliseTag(raw)
		if tag == "" || seen[tag] {
			continue
		}
		if tooLong(tag, 40) {
			return fail(400, messages.MatchesEachTagMustBeAtMost)
		}
		seen[tag] = true
		tags = append(tags, tag)
	}
	if len(tags) > 12 {
		return fail(400, messages.MatchesUseAtMost12Tags)
	}
	in.Tags = tags
	return nil
}

// linkedToTeam confirms a referenced player, match or training session belongs to the team, so
// an observation cannot attach one team's data to another team's record.
func linkedToTeam(ctx context.Context, tx pgx.Tx, table, id, teamID, label string) error {
	if id == "" {
		return nil
	}
	p := auth.Current(ctx)
	var ok bool
	// The table name comes from a fixed set in this file, never from the request.
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM `+table+` WHERE organization_id=$1 AND id=$2 AND team_id=$3)`,
		p.OrganizationID, id, teamID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fail(400, fmt.Sprintf(messages.MatchesLinkedDoesNotBelongToThis, label))
	}
	return nil
}

func (s *Service) createObservation(w http.ResponseWriter, r *http.Request) {
	var in observationInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if err := in.clean(); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := auth.Current(r.Context())
	var created Observation
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, in.TeamID); err != nil {
			return err
		}
		for _, link := range []struct{ table, id, label string }{
			{"players", in.PlayerID, "player"}, {"matches", in.MatchID, "match"}, {"training_sessions", in.TrainingID, "training session"},
		} {
			if err := linkedToTeam(r.Context(), tx, link.table, link.id, in.TeamID, link.label); err != nil {
				return err
			}
		}
		id := store.NewID()
		if _, err := tx.Exec(r.Context(), `INSERT INTO coach_observations(id,organization_id,team_id,player_id,match_id,training_id,
		 category,observation,severity,tags,created_by) VALUES($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,$7,$8,$9,$10,$11)`,
			id, p.OrganizationID, in.TeamID, in.PlayerID, in.MatchID, in.TrainingID, in.Category, in.Observation,
			in.Severity, in.Tags, p.UserID); err != nil {
			return err
		}
		if err := audit(r.Context(), tx, "observation.created", "coach_observation", id, map[string]any{"team_id": in.TeamID, "category": in.Category}); err != nil {
			return err
		}
		items, err := queryObservations(r.Context(), tx, observationFilter{ID: id, TeamID: in.TeamID, Limit: 1})
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return pgx.ErrNoRows
		}
		created = items[0]
		return nil
	}) {
		httpx.JSON(w, 201, created)
	}
}

func (s *Service) deleteObservation(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "observation")
	if !auth.ValidID(id) {
		httpx.Fail(w, r, fail(400, messages.MatchesInvalidObservationIdentifier))
		return
	}
	p := auth.Current(r.Context())
	if s.run(w, r, func(tx pgx.Tx) error {
		var teamID, createdBy string
		if err := tx.QueryRow(r.Context(), `SELECT team_id::text,created_by::text FROM coach_observations WHERE organization_id=$1 AND id=$2 FOR UPDATE`,
			p.OrganizationID, id).Scan(&teamID, &createdBy); err != nil {
			return err
		}
		if err := auth.CheckTeam(r.Context(), tx, teamID); err != nil {
			return err
		}
		if !canDeleteObservation(p, createdBy) {
			return fail(403, messages.MatchesOnlyCoachWhoWroteThisObservation)
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM coach_observations WHERE organization_id=$1 AND id=$2`, p.OrganizationID, id); err != nil {
			return err
		}
		return audit(r.Context(), tx, "observation.deleted", "coach_observation", id, map[string]any{"team_id": teamID})
	}) {
		httpx.JSON(w, 200, map[string]bool{"deleted": true})
	}
}
