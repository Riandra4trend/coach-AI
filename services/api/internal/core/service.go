package core

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/store"
)

type Service struct {
	cfg   config.Config
	store *store.Store
}

func New(cfg config.Config, db *store.Store) *Service { return &Service{cfg: cfg, store: db} }

func (s *Service) Routes(r chi.Router) {
	read := auth.Require("team:read")
	write := auth.Require("team:write")
	r.With(read).Get("/teams", s.listTeams)
	r.With(write).Post("/teams", s.createTeam)
	r.With(read).Get("/teams/{team}", s.getTeam)
	r.With(write).Patch("/teams/{team}", s.updateTeam)
	r.With(read).Get("/teams/{team}/players", s.listPlayers)
	r.With(write).Post("/teams/{team}/players", s.createPlayer)
	r.With(read).Get("/players/{player}", s.getPlayer)
	r.With(write).Patch("/players/{player}", s.updatePlayer)
	r.With(read).Get("/dashboard", s.dashboard)

	r.With(read).Get("/training", s.listTraining)
	r.With(auth.Require("training:write")).Post("/training/drafts", s.createTraining)
	r.With(read).Get("/training/{session}", s.getTraining)
	r.With(auth.Require("training:write")).Patch("/training/{session}", s.updateTraining)
	r.With(auth.Require("training:approve")).Post("/training/{session}/approve", s.approveTraining)
	r.With(auth.Require("training:write")).Post("/training/{session}/feedback", s.createFeedback)

	r.With(read).Get("/equipment", s.listEquipment)
	r.With(auth.Require("equipment:write")).Post("/equipment", s.createEquipment)
	r.With(read).Get("/facilities", s.listFacilities)
	r.With(auth.Require("equipment:write")).Post("/facilities", s.createFacility)
	r.With(read).Get("/academies", s.listAcademies)
	r.With(auth.Require("academy:write")).Post("/academies", s.createAcademy)

	members := auth.Require("membership:write")
	r.With(members).Get("/memberships", s.listMemberships)
	r.With(members).Post("/memberships", s.createMembership)
	r.With(members).Patch("/memberships/{user}", s.updateMembership)
	r.With(members).Delete("/memberships/{user}", s.deleteMembership)

	r.Get("/notifications", s.listNotifications)
	r.Post("/notifications/{notification}/read", s.readNotification)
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
		case "23505":
			status, message = 409, "That record already exists."
		case "23503":
			status, message = 400, "A referenced record is unavailable in this organization."
		case "23514", "22P02", "22007", "22008":
			status, message = 400, "One or more values are outside the permitted range."
		}
	}
	if status >= 500 {
		slog.ErrorContext(r.Context(), "core request failed", "path", r.URL.Path, "error", err.Error())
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

func text(value string, max int) string {
	value = strings.TrimSpace(value)
	if len(value) > max {
		return value[:max]
	}
	return value
}

func required(value string, min, max int, field string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) < min || len(value) > max {
		return "", fail(400, field+" is required and must be at most "+itoa(max)+" characters.")
	}
	return value, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

// Teams ---------------------------------------------------------------------

type Team struct {
	ID              string    `json:"id"`
	OrganizationID  string    `json:"organization_id"`
	AcademyID       *string   `json:"academy_id"`
	Name            string    `json:"name"`
	AgeGroup        string    `json:"age_group"`
	Level           string    `json:"level"`
	Season          string    `json:"season"`
	Formation       string    `json:"formation"`
	Philosophy      string    `json:"philosophy"`
	TrainingDays    []string  `json:"training_days"`
	DurationMinutes int       `json:"duration_minutes"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

const teamColumns = `id::text,organization_id::text,academy_id::text,name,age_group,level,season,formation,
 philosophy,training_days,duration_minutes,created_at,updated_at`

func scanTeam(row pgx.Row) (Team, error) {
	var t Team
	err := row.Scan(&t.ID, &t.OrganizationID, &t.AcademyID, &t.Name, &t.AgeGroup, &t.Level, &t.Season,
		&t.Formation, &t.Philosophy, &t.TrainingDays, &t.DurationMinutes, &t.CreatedAt, &t.UpdatedAt)
	return t, err
}

type teamInput struct {
	AcademyID       string   `json:"academy_id"`
	Name            string   `json:"name"`
	AgeGroup        string   `json:"age_group"`
	Level           string   `json:"level"`
	Season          string   `json:"season"`
	Formation       string   `json:"formation"`
	Philosophy      string   `json:"philosophy"`
	TrainingDays    []string `json:"training_days"`
	DurationMinutes int      `json:"duration_minutes"`
}

var weekdays = map[string]bool{"MONDAY": true, "TUESDAY": true, "WEDNESDAY": true, "THURSDAY": true, "FRIDAY": true, "SATURDAY": true, "SUNDAY": true}

func (in *teamInput) clean() error {
	var err error
	if in.Name, err = required(in.Name, 1, 160, "Team name"); err != nil {
		return err
	}
	if in.AgeGroup, err = required(in.AgeGroup, 1, 40, "Age group"); err != nil {
		return err
	}
	in.Level, in.Season, in.Formation = text(in.Level, 60), text(in.Season, 40), text(in.Formation, 40)
	in.Philosophy = text(in.Philosophy, 4000)
	if in.AcademyID != "" && !auth.ValidID(in.AcademyID) {
		return fail(400, "academy_id must be a valid identifier.")
	}
	if in.DurationMinutes == 0 {
		in.DurationMinutes = 75
	}
	if in.DurationMinutes < 20 || in.DurationMinutes > 300 {
		return fail(400, "Typical session duration must be between 20 and 300 minutes.")
	}
	seen := map[string]bool{}
	days := make([]string, 0, len(in.TrainingDays))
	for _, day := range in.TrainingDays {
		day = strings.ToUpper(strings.TrimSpace(day))
		if !weekdays[day] {
			return fail(400, "Training days must be weekday names such as TUESDAY.")
		}
		if !seen[day] {
			seen[day] = true
			days = append(days, day)
		}
	}
	in.TrainingDays = days
	return nil
}

func (s *Service) listTeams(w http.ResponseWriter, r *http.Request) {
	p := auth.Current(r.Context())
	items := make([]Team, 0)
	if s.run(w, r, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT `+teamColumns+` FROM teams t WHERE organization_id=$1
		 AND ($2 OR EXISTS(SELECT 1 FROM team_assignments a WHERE a.organization_id=t.organization_id AND a.team_id=t.id AND a.user_id=$3))
		 ORDER BY age_group,name,id LIMIT 500`, p.OrganizationID, auth.AllTeams(p), p.UserID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			team, err := scanTeam(rows)
			if err != nil {
				return err
			}
			items = append(items, team)
		}
		return rows.Err()
	}) {
		httpx.JSON(w, 200, map[string]any{"items": items})
	}
}

func (s *Service) createTeam(w http.ResponseWriter, r *http.Request) {
	var in teamInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if err := in.clean(); err != nil {
		respond(w, r, err)
		return
	}
	p := auth.Current(r.Context())
	var team Team
	if s.run(w, r, func(tx pgx.Tx) error {
		var err error
		team, err = scanTeam(tx.QueryRow(r.Context(),
			`INSERT INTO teams(id,organization_id,academy_id,name,age_group,level,season,formation,philosophy,training_days,duration_minutes)
			 VALUES($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING `+teamColumns,
			store.NewID(), p.OrganizationID, in.AcademyID, in.Name, in.AgeGroup, in.Level, in.Season,
			in.Formation, in.Philosophy, in.TrainingDays, in.DurationMinutes))
		if err != nil {
			return err
		}
		// The creating coach is assigned immediately; otherwise a head coach would lose their own team.
		if _, err = tx.Exec(r.Context(), `INSERT INTO team_assignments(organization_id,user_id,team_id) VALUES($1,$2,$3)
		 ON CONFLICT DO NOTHING`, p.OrganizationID, p.UserID, team.ID); err != nil {
			return err
		}
		return audit(r.Context(), tx, "team.created", "team", team.ID, map[string]any{"name": team.Name})
	}) {
		httpx.JSON(w, 201, team)
	}
}

func (s *Service) getTeam(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "team")
	p := auth.Current(r.Context())
	var team Team
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, id); err != nil {
			return err
		}
		var err error
		team, err = scanTeam(tx.QueryRow(r.Context(), `SELECT `+teamColumns+` FROM teams WHERE organization_id=$1 AND id=$2`, p.OrganizationID, id))
		return err
	}) {
		httpx.JSON(w, 200, team)
	}
}

func (s *Service) updateTeam(w http.ResponseWriter, r *http.Request) {
	var in teamInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if err := in.clean(); err != nil {
		respond(w, r, err)
		return
	}
	id := chi.URLParam(r, "team")
	p := auth.Current(r.Context())
	var team Team
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, id); err != nil {
			return err
		}
		var err error
		team, err = scanTeam(tx.QueryRow(r.Context(),
			`UPDATE teams SET academy_id=NULLIF($3,'')::uuid,name=$4,age_group=$5,level=$6,season=$7,formation=$8,
			 philosophy=$9,training_days=$10,duration_minutes=$11,updated_at=now()
			 WHERE organization_id=$1 AND id=$2 RETURNING `+teamColumns,
			p.OrganizationID, id, in.AcademyID, in.Name, in.AgeGroup, in.Level, in.Season, in.Formation,
			in.Philosophy, in.TrainingDays, in.DurationMinutes))
		if err != nil {
			return err
		}
		return audit(r.Context(), tx, "team.updated", "team", id, map[string]any{"name": team.Name})
	}) {
		httpx.JSON(w, 200, team)
	}
}

// Players -------------------------------------------------------------------

type Player struct {
	ID             string    `json:"id"`
	OrganizationID string    `json:"organization_id"`
	TeamID         string    `json:"team_id"`
	FirstName      string    `json:"first_name"`
	LastName       string    `json:"last_name"`
	DateOfBirth    *string   `json:"date_of_birth"`
	Position       string    `json:"position"`
	DominantFoot   string    `json:"dominant_foot"`
	ShirtNumber    *int      `json:"shirt_number"`
	Status         string    `json:"status"`
	Notes          string    `json:"notes"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

const playerColumns = `id::text,organization_id::text,team_id::text,first_name,last_name,
 to_char(date_of_birth,'YYYY-MM-DD'),position,dominant_foot,shirt_number,status,notes,created_at,updated_at`

func scanPlayer(row pgx.Row) (Player, error) {
	var p Player
	err := row.Scan(&p.ID, &p.OrganizationID, &p.TeamID, &p.FirstName, &p.LastName, &p.DateOfBirth,
		&p.Position, &p.DominantFoot, &p.ShirtNumber, &p.Status, &p.Notes, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

type playerInput struct {
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	DateOfBirth  string `json:"date_of_birth"`
	Position     string `json:"position"`
	DominantFoot string `json:"dominant_foot"`
	ShirtNumber  *int   `json:"shirt_number"`
	Status       string `json:"status"`
	Notes        string `json:"notes"`
}

var playerStatuses = map[string]bool{"AVAILABLE": true, "INJURED": true, "UNAVAILABLE": true, "REHABILITATION": true, "INACTIVE": true}

func (in *playerInput) clean() error {
	var err error
	if in.FirstName, err = required(in.FirstName, 1, 100, "First name"); err != nil {
		return err
	}
	in.LastName, in.Position, in.Notes = text(in.LastName, 100), text(in.Position, 40), text(in.Notes, 4000)
	if in.DominantFoot == "" {
		in.DominantFoot = "RIGHT"
	}
	if in.DominantFoot != "LEFT" && in.DominantFoot != "RIGHT" && in.DominantFoot != "BOTH" {
		return fail(400, "Dominant foot must be LEFT, RIGHT or BOTH.")
	}
	if in.Status == "" {
		in.Status = "AVAILABLE"
	}
	if !playerStatuses[in.Status] {
		return fail(400, "Player status must be AVAILABLE, INJURED, UNAVAILABLE, REHABILITATION or INACTIVE.")
	}
	if in.ShirtNumber != nil && (*in.ShirtNumber < 0 || *in.ShirtNumber > 999) {
		return fail(400, "Shirt number must be between 0 and 999.")
	}
	if in.DateOfBirth != "" {
		born, err := time.Parse("2006-01-02", in.DateOfBirth)
		if err != nil || born.After(time.Now()) || born.Year() < 1900 {
			return fail(400, "Date of birth must be a past date formatted YYYY-MM-DD.")
		}
	}
	return nil
}

func (s *Service) listPlayers(w http.ResponseWriter, r *http.Request) {
	teamID := chi.URLParam(r, "team")
	p := auth.Current(r.Context())
	items := make([]Player, 0)
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, teamID); err != nil {
			return err
		}
		rows, err := tx.Query(r.Context(), `SELECT `+playerColumns+` FROM players WHERE organization_id=$1 AND team_id=$2
		 ORDER BY shirt_number NULLS LAST,first_name,last_name,id LIMIT 500`, p.OrganizationID, teamID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			player, err := scanPlayer(rows)
			if err != nil {
				return err
			}
			items = append(items, player)
		}
		return rows.Err()
	}) {
		httpx.JSON(w, 200, map[string]any{"items": items})
	}
}

func (s *Service) createPlayer(w http.ResponseWriter, r *http.Request) {
	var in playerInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if err := in.clean(); err != nil {
		respond(w, r, err)
		return
	}
	teamID := chi.URLParam(r, "team")
	p := auth.Current(r.Context())
	var player Player
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, teamID); err != nil {
			return err
		}
		var err error
		player, err = scanPlayer(tx.QueryRow(r.Context(),
			`INSERT INTO players(id,organization_id,team_id,first_name,last_name,date_of_birth,position,dominant_foot,shirt_number,status,notes)
			 VALUES($1,$2,$3,$4,$5,NULLIF($6,'')::date,$7,$8,$9,$10,$11) RETURNING `+playerColumns,
			store.NewID(), p.OrganizationID, teamID, in.FirstName, in.LastName, in.DateOfBirth, in.Position,
			in.DominantFoot, in.ShirtNumber, in.Status, in.Notes))
		if err != nil {
			return err
		}
		return audit(r.Context(), tx, "player.created", "player", player.ID, map[string]any{"team_id": teamID})
	}) {
		httpx.JSON(w, 201, player)
	}
}

func (s *Service) loadPlayer(ctx context.Context, tx pgx.Tx, id string) (Player, error) {
	p := auth.Current(ctx)
	if !auth.ValidID(id) {
		return Player{}, fail(400, "Invalid player identifier.")
	}
	player, err := scanPlayer(tx.QueryRow(ctx, `SELECT `+playerColumns+` FROM players WHERE organization_id=$1 AND id=$2`, p.OrganizationID, id))
	if err != nil {
		return Player{}, err
	}
	return player, auth.CheckTeam(ctx, tx, player.TeamID)
}

func (s *Service) getPlayer(w http.ResponseWriter, r *http.Request) {
	var player Player
	if s.run(w, r, func(tx pgx.Tx) error {
		var err error
		player, err = s.loadPlayer(r.Context(), tx, chi.URLParam(r, "player"))
		return err
	}) {
		httpx.JSON(w, 200, player)
	}
}

func (s *Service) updatePlayer(w http.ResponseWriter, r *http.Request) {
	var in playerInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if err := in.clean(); err != nil {
		respond(w, r, err)
		return
	}
	id := chi.URLParam(r, "player")
	p := auth.Current(r.Context())
	var player Player
	if s.run(w, r, func(tx pgx.Tx) error {
		if _, err := s.loadPlayer(r.Context(), tx, id); err != nil {
			return err
		}
		var err error
		player, err = scanPlayer(tx.QueryRow(r.Context(),
			`UPDATE players SET first_name=$3,last_name=$4,date_of_birth=NULLIF($5,'')::date,position=$6,
			 dominant_foot=$7,shirt_number=$8,status=$9,notes=$10,updated_at=now()
			 WHERE organization_id=$1 AND id=$2 RETURNING `+playerColumns,
			p.OrganizationID, id, in.FirstName, in.LastName, in.DateOfBirth, in.Position, in.DominantFoot,
			in.ShirtNumber, in.Status, in.Notes))
		if err != nil {
			return err
		}
		return audit(r.Context(), tx, "player.updated", "player", id, map[string]any{"status": in.Status})
	}) {
		httpx.JSON(w, 200, player)
	}
}

// Resources -----------------------------------------------------------------

type Inventory struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Quantity  int    `json:"quantity"`
	Condition string `json:"condition"`
	Location  string `json:"location"`
}

func (s *Service) listEquipment(w http.ResponseWriter, r *http.Request) {
	p := auth.Current(r.Context())
	items := make([]Inventory, 0)
	if s.run(w, r, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT id::text,name,quantity,condition,location FROM equipment_inventory
		 WHERE organization_id=$1 ORDER BY name,id LIMIT 300`, p.OrganizationID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item Inventory
			if err := rows.Scan(&item.ID, &item.Name, &item.Quantity, &item.Condition, &item.Location); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	}) {
		httpx.JSON(w, 200, map[string]any{"items": items})
	}
}

func (s *Service) createEquipment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name      string `json:"name"`
		Quantity  int    `json:"quantity"`
		Condition string `json:"condition"`
		Location  string `json:"location"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	name, err := required(in.Name, 1, 80, "Equipment name")
	if err != nil {
		respond(w, r, err)
		return
	}
	if in.Quantity < 0 || in.Quantity > 100000 {
		respond(w, r, fail(400, "Quantity must be between 0 and 100000."))
		return
	}
	if in.Condition == "" {
		in.Condition = "GOOD"
	}
	if in.Condition != "GOOD" && in.Condition != "FAIR" && in.Condition != "BROKEN" {
		respond(w, r, fail(400, "Condition must be GOOD, FAIR or BROKEN."))
		return
	}
	p := auth.Current(r.Context())
	item := Inventory{ID: store.NewID(), Name: name, Quantity: in.Quantity, Condition: in.Condition, Location: text(in.Location, 120)}
	if s.run(w, r, func(tx pgx.Tx) error {
		_, err := tx.Exec(r.Context(), `INSERT INTO equipment_inventory(id,organization_id,name,quantity,condition,location)
		 VALUES($1,$2,$3,$4,$5,$6)`, item.ID, p.OrganizationID, item.Name, item.Quantity, item.Condition, item.Location)
		return err
	}) {
		httpx.JSON(w, 201, item)
	}
}

type Facility struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Location string `json:"location"`
	Capacity int    `json:"capacity"`
}

func (s *Service) listFacilities(w http.ResponseWriter, r *http.Request) {
	p := auth.Current(r.Context())
	items := make([]Facility, 0)
	if s.run(w, r, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT id::text,name,location,capacity FROM facilities WHERE organization_id=$1 ORDER BY name,id LIMIT 200`, p.OrganizationID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item Facility
			if err := rows.Scan(&item.ID, &item.Name, &item.Location, &item.Capacity); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	}) {
		httpx.JSON(w, 200, map[string]any{"items": items})
	}
}

func (s *Service) createFacility(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Location string `json:"location"`
		Capacity int    `json:"capacity"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	name, err := required(in.Name, 1, 120, "Facility name")
	if err != nil {
		respond(w, r, err)
		return
	}
	if in.Capacity == 0 {
		in.Capacity = 1
	}
	if in.Capacity < 1 || in.Capacity > 100 {
		respond(w, r, fail(400, "Capacity must be between 1 and 100 simultaneous sessions."))
		return
	}
	p := auth.Current(r.Context())
	item := Facility{ID: store.NewID(), Name: name, Location: text(in.Location, 200), Capacity: in.Capacity}
	if s.run(w, r, func(tx pgx.Tx) error {
		_, err := tx.Exec(r.Context(), `INSERT INTO facilities(id,organization_id,name,location,capacity) VALUES($1,$2,$3,$4,$5)`,
			item.ID, p.OrganizationID, item.Name, item.Location, item.Capacity)
		return err
	}) {
		httpx.JSON(w, 201, item)
	}
}

type Academy struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Location string `json:"location"`
}

func (s *Service) listAcademies(w http.ResponseWriter, r *http.Request) {
	p := auth.Current(r.Context())
	items := make([]Academy, 0)
	if s.run(w, r, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT id::text,name,location FROM academies WHERE organization_id=$1 ORDER BY name,id LIMIT 200`, p.OrganizationID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item Academy
			if err := rows.Scan(&item.ID, &item.Name, &item.Location); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	}) {
		httpx.JSON(w, 200, map[string]any{"items": items})
	}
}

func (s *Service) createAcademy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Location string `json:"location"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	name, err := required(in.Name, 1, 160, "Academy name")
	if err != nil {
		respond(w, r, err)
		return
	}
	p := auth.Current(r.Context())
	item := Academy{ID: store.NewID(), Name: name, Location: text(in.Location, 200)}
	if s.run(w, r, func(tx pgx.Tx) error {
		_, err := tx.Exec(r.Context(), `INSERT INTO academies(id,organization_id,name,location) VALUES($1,$2,$3,$4)`,
			item.ID, p.OrganizationID, item.Name, item.Location)
		return err
	}) {
		httpx.JSON(w, 201, item)
	}
}

// Memberships ---------------------------------------------------------------

type Membership struct {
	UserID      string   `json:"user_id"`
	Email       string   `json:"email"`
	Name        string   `json:"name"`
	Role        string   `json:"role"`
	Permissions []string `json:"permissions"`
	TeamIDs     []string `json:"team_ids"`
}

type membershipInput struct {
	Email       string   `json:"email"`
	Role        string   `json:"role"`
	Permissions []string `json:"permissions"`
	TeamIDs     []string `json:"team_ids"`
}

func (in *membershipInput) clean() error {
	if !auth.KnownRole(in.Role) {
		return fail(400, "Role must be one of the supported organization roles.")
	}
	for _, permission := range in.Permissions {
		if !auth.KnownPermission(permission) {
			return fail(400, "Unknown permission: "+permission)
		}
	}
	for _, team := range in.TeamIDs {
		if !auth.ValidID(team) {
			return fail(400, "Team assignments must be valid team identifiers.")
		}
	}
	if in.Permissions == nil {
		in.Permissions = []string{}
	}
	if in.TeamIDs == nil {
		in.TeamIDs = []string{}
	}
	return nil
}

func (s *Service) listMemberships(w http.ResponseWriter, r *http.Request) {
	p := auth.Current(r.Context())
	items := make([]Membership, 0)
	if s.run(w, r, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT m.user_id::text,u.email,u.name,m.role,m.permissions,
		 COALESCE(ARRAY(SELECT a.team_id::text FROM team_assignments a WHERE a.organization_id=m.organization_id AND a.user_id=m.user_id ORDER BY a.team_id),'{}')
		 FROM memberships m JOIN users u ON u.id=m.user_id WHERE m.organization_id=$1 ORDER BY u.name,m.user_id LIMIT 500`, p.OrganizationID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item Membership
			if err := rows.Scan(&item.UserID, &item.Email, &item.Name, &item.Role, &item.Permissions, &item.TeamIDs); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	}) {
		httpx.JSON(w, 200, map[string]any{"items": items})
	}
}

func (s *Service) saveAssignments(ctx context.Context, tx pgx.Tx, orgID, userID string, teams []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM team_assignments WHERE organization_id=$1 AND user_id=$2`, orgID, userID); err != nil {
		return err
	}
	for _, team := range teams {
		if _, err := tx.Exec(ctx, `INSERT INTO team_assignments(organization_id,user_id,team_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, orgID, userID, team); err != nil {
			return err
		}
	}
	return nil
}

// createMembership only links an existing account. Inviting a person who has never signed in
// would require an email delivery path this release does not implement.
func (s *Service) createMembership(w http.ResponseWriter, r *http.Request) {
	var in membershipInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if err := in.clean(); err != nil {
		respond(w, r, err)
		return
	}
	address, err := mail.ParseAddress(strings.ToLower(strings.TrimSpace(in.Email)))
	if err != nil {
		respond(w, r, fail(400, "Provide the email address of an account that has already signed in."))
		return
	}
	p := auth.Current(r.Context())
	var member Membership
	if s.run(w, r, func(tx pgx.Tx) error {
		var userID, name string
		err := tx.QueryRow(r.Context(), `SELECT id::text,name FROM users WHERE lower(email)=$1 ORDER BY created_at LIMIT 1`, address.Address).Scan(&userID, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			return fail(404, "No account with that email has signed in yet. Ask them to sign in once, then add them.")
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(r.Context(), `INSERT INTO memberships(organization_id,user_id,role,permissions) VALUES($1,$2,$3,$4)
		 ON CONFLICT(organization_id,user_id) DO UPDATE SET role=EXCLUDED.role,permissions=EXCLUDED.permissions`,
			p.OrganizationID, userID, in.Role, in.Permissions); err != nil {
			return err
		}
		if err = s.saveAssignments(r.Context(), tx, p.OrganizationID, userID, in.TeamIDs); err != nil {
			return err
		}
		member = Membership{UserID: userID, Email: address.Address, Name: name, Role: in.Role, Permissions: in.Permissions, TeamIDs: in.TeamIDs}
		return audit(r.Context(), tx, "membership.saved", "membership", userID, map[string]any{"role": in.Role})
	}) {
		httpx.JSON(w, 201, member)
	}
}

func (s *Service) updateMembership(w http.ResponseWriter, r *http.Request) {
	var in membershipInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if err := in.clean(); err != nil {
		respond(w, r, err)
		return
	}
	userID := chi.URLParam(r, "user")
	p := auth.Current(r.Context())
	if !auth.ValidID(userID) {
		respond(w, r, fail(400, "Invalid member identifier."))
		return
	}
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := s.protectLastOwner(r.Context(), tx, userID, in.Role); err != nil {
			return err
		}
		tag, err := tx.Exec(r.Context(), `UPDATE memberships SET role=$3,permissions=$4 WHERE organization_id=$1 AND user_id=$2`,
			p.OrganizationID, userID, in.Role, in.Permissions)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fail(404, "That member is not part of this organization.")
		}
		if err = s.saveAssignments(r.Context(), tx, p.OrganizationID, userID, in.TeamIDs); err != nil {
			return err
		}
		return audit(r.Context(), tx, "membership.updated", "membership", userID, map[string]any{"role": in.Role})
	}) {
		httpx.JSON(w, 200, map[string]any{"user_id": userID, "role": in.Role, "permissions": in.Permissions, "team_ids": in.TeamIDs})
	}
}

// protectLastOwner keeps at least one owner, so an organization cannot be locked out of itself.
func (s *Service) protectLastOwner(ctx context.Context, tx pgx.Tx, userID, newRole string) error {
	if newRole == "OWNER" {
		return nil
	}
	p := auth.Current(ctx)
	var owners int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM memberships WHERE organization_id=$1 AND role='OWNER'`, p.OrganizationID).Scan(&owners); err != nil {
		return err
	}
	var isOwner bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM memberships WHERE organization_id=$1 AND user_id=$2 AND role='OWNER')`, p.OrganizationID, userID).Scan(&isOwner); err != nil {
		return err
	}
	if isOwner && owners <= 1 {
		return fail(409, "Promote another owner before changing or removing the last owner.")
	}
	return nil
}

func (s *Service) deleteMembership(w http.ResponseWriter, r *http.Request) {
	userID := chi.URLParam(r, "user")
	p := auth.Current(r.Context())
	if !auth.ValidID(userID) {
		respond(w, r, fail(400, "Invalid member identifier."))
		return
	}
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := s.protectLastOwner(r.Context(), tx, userID, ""); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM team_assignments WHERE organization_id=$1 AND user_id=$2`, p.OrganizationID, userID); err != nil {
			return err
		}
		tag, err := tx.Exec(r.Context(), `DELETE FROM memberships WHERE organization_id=$1 AND user_id=$2`, p.OrganizationID, userID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fail(404, "That member is not part of this organization.")
		}
		return audit(r.Context(), tx, "membership.removed", "membership", userID, map[string]any{})
	}) {
		httpx.JSON(w, 200, map[string]bool{"removed": true})
	}
}

// Notifications -------------------------------------------------------------

type Notification struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Href      string     `json:"href"`
	ReadAt    *time.Time `json:"read_at"`
	CreatedAt time.Time  `json:"created_at"`
}

func (s *Service) listNotifications(w http.ResponseWriter, r *http.Request) {
	p := auth.Current(r.Context())
	items := make([]Notification, 0)
	if s.run(w, r, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT id::text,title,body,href,read_at,created_at FROM notifications
		 WHERE organization_id=$1 AND (user_id IS NULL OR user_id=$2) ORDER BY created_at DESC,id LIMIT 100`, p.OrganizationID, p.UserID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item Notification
			if err := rows.Scan(&item.ID, &item.Title, &item.Body, &item.Href, &item.ReadAt, &item.CreatedAt); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	}) {
		httpx.JSON(w, 200, map[string]any{"items": items})
	}
}

func (s *Service) readNotification(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "notification")
	p := auth.Current(r.Context())
	if !auth.ValidID(id) {
		respond(w, r, fail(400, "Invalid notification identifier."))
		return
	}
	if s.run(w, r, func(tx pgx.Tx) error {
		_, err := tx.Exec(r.Context(), `UPDATE notifications SET read_at=now() WHERE organization_id=$1 AND id=$2
		 AND (user_id IS NULL OR user_id=$3) AND read_at IS NULL`, p.OrganizationID, id, p.UserID)
		return err
	}) {
		httpx.JSON(w, 200, map[string]bool{"read": true})
	}
}
