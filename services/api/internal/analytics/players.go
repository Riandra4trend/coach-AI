package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/messages"
)

// PlayerAnalytics is one row of the squad table: match totals from the team's completed matches
// in the window, training attendance from per-player attendance records, and the latest assessment.
type PlayerAnalytics struct {
	Player playerRef `json:"player"`
	PlayerMatchSummary
	TrainingAttendance Rate       `json:"training_attendance"`
	LatestAssessmentAt *time.Time `json:"latest_assessment_at"`
}

func (s *Service) playerList(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	teamID := query.Get("team_id")
	if err := teamParam(teamID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := auth.Current(r.Context())
	var response map[string]any
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, teamID); err != nil {
			return err
		}
		team, err := loadTeam(r.Context(), tx, p.OrganizationID, teamID)
		if err != nil {
			return err
		}
		now := s.now()
		window, err := parseWindow(query.Get("from"), query.Get("to"), now, team.location)
		if err != nil {
			return err
		}
		items, recorded, err := loadPlayerTable(r.Context(), tx, p.OrganizationID, team, window, now)
		if err != nil {
			return err
		}
		response = map[string]any{"team": team, "window": window, "recorded_sessions": recorded, "items": items}
		return nil
	}) {
		httpx.JSON(w, 200, response)
	}
}

func loadPlayerTable(ctx context.Context, tx pgx.Tx, orgID string, team teamInfo, w Window, now time.Time) ([]PlayerAnalytics, int, error) {
	players, err := loadPlayers(ctx, tx, orgID, team.ID)
	if err != nil {
		return nil, 0, err
	}
	stats, err := queryStats(ctx, tx, `s.organization_id=$1 AND m.team_id=$2`, orgID, team.ID, w, now)
	if err != nil {
		return nil, 0, err
	}
	sessions, err := loadSessions(ctx, tx, orgID, team.ID, w, now)
	if err != nil {
		return nil, 0, err
	}
	attendance, recorded, err := loadAttendance(ctx, tx, orgID, programmeIDs(sessions))
	if err != nil {
		return nil, 0, err
	}
	latest := map[string]time.Time{}
	rows, err := tx.Query(ctx, `SELECT a.player_id::text,max(a.assessed_at) FROM player_assessments a
	 JOIN players p ON p.organization_id=a.organization_id AND p.id=a.player_id
	 WHERE a.organization_id=$1 AND p.team_id=$2 GROUP BY a.player_id`, orgID, team.ID)
	if err != nil {
		return nil, 0, err
	}
	for rows.Next() {
		var id string
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			rows.Close()
			return nil, 0, err
		}
		latest[id] = at
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	byPlayer := map[string][]statRow{}
	for _, row := range stats {
		byPlayer[row.PlayerID] = append(byPlayer[row.PlayerID], row)
	}
	items := make([]PlayerAnalytics, 0, len(players))
	for _, player := range players {
		item := PlayerAnalytics{Player: player, PlayerMatchSummary: summarizePlayer(byPlayer[player.ID]),
			TrainingAttendance: playerAttendance(player, attendance).Rate}
		if at, ok := latest[player.ID]; ok {
			item.LatestAssessmentAt = &at
		}
		items = append(items, item)
	}
	return items, recorded, nil
}

// queryStats reads player rows from completed matches in the window. The filter is one of two
// fixed predicates written in this file, never caller input.
func queryStats(ctx context.Context, tx pgx.Tx, filter, orgID, subject string, w Window, now time.Time, extra ...any) ([]statRow, error) {
	args := append([]any{orgID, subject, w.StartsAt, w.EndsAt, now}, extra...)
	rows, err := tx.Query(ctx, `SELECT s.player_id::text,m.id::text,m.team_id::text,m.starts_at,m.opponent,
	 m.score_for,m.score_against,s.started,s.minutes,s.goals,s.assists,s.passes,s.passes_completed,s.progressive_passes,
	 s.shots,s.shots_on_target,s.dribbles,s.successful_dribbles,s.duels,s.duels_won,s.recoveries,s.interceptions,
	 s.tackles,s.turnovers
	 FROM player_match_stats s JOIN matches m ON m.organization_id=s.organization_id AND m.id=s.match_id
	 WHERE `+filter+` AND `+completedMatch+`
	 ORDER BY m.starts_at,m.id,s.player_id LIMIT 20000`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]statRow, 0)
	for rows.Next() {
		var row statRow
		if err := rows.Scan(&row.PlayerID, &row.MatchID, &row.TeamID, &row.StartsAt, &row.Opponent, &row.ScoreFor,
			&row.ScoreAgainst, &row.Started, &row.Minutes, &row.Goals, &row.Assists, &row.Passes, &row.PassesCompleted,
			&row.ProgressivePasses, &row.Shots, &row.ShotsOnTarget, &row.Dribbles, &row.SuccessfulDribbles, &row.Duels,
			&row.DuelsWon, &row.Recoveries, &row.Interceptions, &row.Tackles, &row.Turnovers); err != nil {
			return nil, err
		}
		items = append(items, row)
	}
	return items, rows.Err()
}

// Player detail ---------------------------------------------------------------------------

type playerProfile struct {
	playerRef
	TeamID string `json:"team_id"`
}

type PlayerMatchPoint struct {
	MatchID            string    `json:"match_id"`
	TeamID             string    `json:"team_id"`
	Date               string    `json:"date"`
	StartsAt           time.Time `json:"starts_at"`
	Opponent           string    `json:"opponent"`
	ScoreFor           int       `json:"score_for"`
	ScoreAgainst       int       `json:"score_against"`
	Result             string    `json:"result"`
	Started            bool      `json:"started"`
	Minutes            int       `json:"minutes"`
	Goals              int       `json:"goals"`
	Assists            int       `json:"assists"`
	Passes             *int      `json:"passes"`
	PassesCompleted    *int      `json:"passes_completed"`
	PassCompletion     *float64  `json:"pass_completion"`
	ProgressivePasses  *int      `json:"progressive_passes"`
	Shots              *int      `json:"shots"`
	ShotsOnTarget      *int      `json:"shots_on_target"`
	Dribbles           *int      `json:"dribbles"`
	SuccessfulDribbles *int      `json:"successful_dribbles"`
	Duels              *int      `json:"duels"`
	DuelsWon           *int      `json:"duels_won"`
	DuelsWonPct        *float64  `json:"duels_won_pct"`
	Recoveries         *int      `json:"recoveries"`
	Interceptions      *int      `json:"interceptions"`
	Tackles            *int      `json:"tackles"`
	Turnovers          *int      `json:"turnovers"`
}

func playerSeries(rows []statRow, loc *time.Location) []PlayerMatchPoint {
	points := make([]PlayerMatchPoint, 0, len(rows))
	for _, row := range rows {
		points = append(points, PlayerMatchPoint{
			MatchID: row.MatchID, TeamID: row.TeamID, Date: row.StartsAt.In(loc).Format(time.DateOnly), StartsAt: row.StartsAt,
			Opponent: row.Opponent, ScoreFor: row.ScoreFor, ScoreAgainst: row.ScoreAgainst,
			Result: result(row.ScoreFor, row.ScoreAgainst), Started: row.Started, Minutes: row.Minutes, Goals: row.Goals,
			Assists: row.Assists, Passes: row.Passes, PassesCompleted: row.PassesCompleted,
			PassCompletion: percentOf(row.PassesCompleted, row.Passes), ProgressivePasses: row.ProgressivePasses,
			Shots: row.Shots, ShotsOnTarget: row.ShotsOnTarget, Dribbles: row.Dribbles, SuccessfulDribbles: row.SuccessfulDribbles,
			Duels: row.Duels, DuelsWon: row.DuelsWon, DuelsWonPct: percentOf(row.DuelsWon, row.Duels),
			Recoveries: row.Recoveries, Interceptions: row.Interceptions, Tackles: row.Tackles, Turnovers: row.Turnovers,
		})
	}
	return points
}

type Assessment struct {
	ID            string          `json:"id"`
	AssessedAt    time.Time       `json:"assessed_at"`
	AssessorName  string          `json:"assessor_name"`
	Technical     json.RawMessage `json:"technical"`
	Tactical      json.RawMessage `json:"tactical"`
	Physical      json.RawMessage `json:"physical"`
	Psychological json.RawMessage `json:"psychological"`
	Social        json.RawMessage `json:"social"`
	Notes         string          `json:"notes"`
}

type DevelopmentGoal struct {
	ID             string          `json:"id"`
	Title          string          `json:"title"`
	TargetDate     *string         `json:"target_date"`
	Status         string          `json:"status"`
	SuccessMetrics json.RawMessage `json:"success_metrics"`
	CreatedAt      time.Time       `json:"created_at"`
}

type CategoryCount struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}

type ObservationSummary struct {
	N          int             `json:"n"`
	ByCategory []CategoryCount `json:"by_category"`
}

type PlayerDetail struct {
	Player             playerProfile      `json:"player"`
	Window             Window             `json:"window"`
	GeneratedAt        time.Time          `json:"generated_at"`
	Summary            PlayerMatchSummary `json:"summary"`
	Matches            []PlayerMatchPoint `json:"matches"`
	TrainingAttendance PlayerAttendance   `json:"training_attendance"`
	Assessments        []Assessment       `json:"assessments"`
	DevelopmentGoals   []DevelopmentGoal  `json:"development_goals"`
	Observations       ObservationSummary `json:"observations"`
}

func (s *Service) playerDetail(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "player")
	if !auth.ValidID(id) {
		httpx.Fail(w, r, fail(400, messages.AnalyticsInvalidPlayerIdentifier))
		return
	}
	query := r.URL.Query()
	var detail PlayerDetail
	if s.run(w, r, func(tx pgx.Tx) error {
		var err error
		detail, err = loadPlayerDetail(r.Context(), tx, auth.Current(r.Context()), id, query.Get("from"), query.Get("to"), s.now())
		return err
	}) {
		httpx.JSON(w, 200, detail)
	}
}

func loadPlayerProfile(ctx context.Context, tx pgx.Tx, orgID, id string) (playerProfile, error) {
	var player playerProfile
	err := tx.QueryRow(ctx, `SELECT id::text,team_id::text,first_name,last_name,shirt_number,position,status
	 FROM players WHERE organization_id=$1 AND id=$2`, orgID, id).Scan(&player.ID, &player.TeamID, &player.FirstName,
		&player.LastName, &player.ShirtNumber, &player.Position, &player.Status)
	return player, err
}

// accessibleTeam limits a player's history to teams the caller may read: a player who moved up
// an age group keeps their earlier matches, but only for staff who can see that team. $1 is
// always the organization; all and user name the positions of the all-teams flag and user id.
func accessibleTeam(column string, all, user int) string {
	return fmt.Sprintf(`($%d OR EXISTS(SELECT 1 FROM team_assignments ta WHERE ta.organization_id=$1 AND ta.team_id=%s AND ta.user_id=$%d))`,
		all, column, user)
}

func loadPlayerDetail(ctx context.Context, tx pgx.Tx, p auth.Principal, id, fromRaw, toRaw string, now time.Time) (PlayerDetail, error) {
	player, err := loadPlayerProfile(ctx, tx, p.OrganizationID, id)
	if err != nil {
		return PlayerDetail{}, err
	}
	if err := auth.CheckTeam(ctx, tx, player.TeamID); err != nil {
		return PlayerDetail{}, err
	}
	loc, err := organizationLocation(ctx, tx, p.OrganizationID)
	if err != nil {
		return PlayerDetail{}, err
	}
	window, err := parseWindow(fromRaw, toRaw, now, loc)
	if err != nil {
		return PlayerDetail{}, err
	}
	return playerDetailFor(ctx, tx, p, player, loc, window, now)
}

// playerDetailFor assembles the profile for a player whose team the caller has already been
// authorized for.
func playerDetailFor(ctx context.Context, tx pgx.Tx, p auth.Principal, player playerProfile, loc *time.Location, window Window, now time.Time) (PlayerDetail, error) {
	id := player.ID
	detail := PlayerDetail{Player: player, Window: window, GeneratedAt: now.UTC(),
		Assessments: []Assessment{}, DevelopmentGoals: []DevelopmentGoal{}, Observations: ObservationSummary{ByCategory: []CategoryCount{}}}
	all := auth.AllTeams(p)

	stats, err := queryStats(ctx, tx, `s.organization_id=$1 AND s.player_id=$2 AND `+accessibleTeam("m.team_id", 6, 7),
		p.OrganizationID, id, window, now, all, p.UserID)
	if err != nil {
		return detail, err
	}
	detail.Summary, detail.Matches = summarizePlayer(stats), playerSeries(stats, loc)

	counts := make([]attendanceCount, 0)
	rows, err := tx.Query(ctx, `SELECT a.status,count(*)::int FROM training_attendance a
	 JOIN training_sessions s ON s.organization_id=a.organization_id AND s.id=a.training_id
	 CROSS JOIN LATERAL (SELECT `+sessionDate+` AS at) d
	 WHERE a.organization_id=$1 AND a.player_id=$2 AND s.status IN ('APPROVED','SCHEDULED','COMPLETED')
	  AND d.at>=$3 AND d.at<$4 AND `+accessibleTeam("s.team_id", 5, 6)+`
	 GROUP BY a.status`, p.OrganizationID, id, window.StartsAt, window.EndsAt, all, p.UserID)
	if err != nil {
		return detail, err
	}
	for rows.Next() {
		c := attendanceCount{PlayerID: id}
		if err := rows.Scan(&c.Status, &c.Count); err != nil {
			rows.Close()
			return detail, err
		}
		counts = append(counts, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return detail, err
	}
	detail.TrainingAttendance = playerAttendance(player.playerRef, counts)

	// Assessments and goals are the player's development record, so they are not cut to the window.
	rows, err = tx.Query(ctx, `SELECT a.id::text,a.assessed_at,COALESCE(u.name,''),a.technical,a.tactical,a.physical,
	 a.psychological,a.social,a.notes FROM player_assessments a LEFT JOIN users u ON u.id=a.assessor_id
	 WHERE a.organization_id=$1 AND a.player_id=$2 ORDER BY a.assessed_at DESC,a.id LIMIT 50`, p.OrganizationID, id)
	if err != nil {
		return detail, err
	}
	for rows.Next() {
		var a Assessment
		if err := rows.Scan(&a.ID, &a.AssessedAt, &a.AssessorName, &a.Technical, &a.Tactical, &a.Physical,
			&a.Psychological, &a.Social, &a.Notes); err != nil {
			rows.Close()
			return detail, err
		}
		detail.Assessments = append(detail.Assessments, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return detail, err
	}

	rows, err = tx.Query(ctx, `SELECT id::text,title,to_char(target_date,'YYYY-MM-DD'),status,success_metrics,created_at
	 FROM player_development_goals WHERE organization_id=$1 AND player_id=$2
	 ORDER BY (status='ACTIVE') DESC,target_date NULLS LAST,created_at DESC,id LIMIT 100`, p.OrganizationID, id)
	if err != nil {
		return detail, err
	}
	for rows.Next() {
		var g DevelopmentGoal
		if err := rows.Scan(&g.ID, &g.Title, &g.TargetDate, &g.Status, &g.SuccessMetrics, &g.CreatedAt); err != nil {
			rows.Close()
			return detail, err
		}
		detail.DevelopmentGoals = append(detail.DevelopmentGoals, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return detail, err
	}

	rows, err = tx.Query(ctx, `SELECT o.category,count(*)::int FROM coach_observations o
	 WHERE o.organization_id=$1 AND o.player_id=$2 AND o.created_at>=$3 AND o.created_at<$4
	  AND `+accessibleTeam("o.team_id", 5, 6)+`
	 GROUP BY o.category ORDER BY count(*) DESC,o.category`, p.OrganizationID, id, window.StartsAt, window.EndsAt, all, p.UserID)
	if err != nil {
		return detail, err
	}
	defer rows.Close()
	for rows.Next() {
		var c CategoryCount
		if err := rows.Scan(&c.Category, &c.Count); err != nil {
			return detail, err
		}
		detail.Observations.N += c.Count
		detail.Observations.ByCategory = append(detail.Observations.ByCategory, c)
	}
	return detail, rows.Err()
}
