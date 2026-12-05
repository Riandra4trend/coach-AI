package analytics

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/httpx"
)

type teamInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	AgeGroup string `json:"age_group"`
	Level    string `json:"level"`
	location *time.Location
}

type TrainingSummary struct {
	Sessions          int              `json:"sessions"`
	ByStatus          map[string]int   `json:"by_status"`
	ProgrammeSessions int              `json:"programme_sessions"`
	DeliveredSessions int              `json:"delivered_sessions"`
	FeedbackSessions  int              `json:"feedback_sessions"`
	FeedbackMissing   int              `json:"feedback_missing"`
	ObjectiveAchieved Rate             `json:"objective_achieved"`
	AverageRPE        Average          `json:"average_rpe"`
	LoadDistribution  LoadDistribution `json:"load_distribution"`
	WeeklyLoad        []WeekLoad       `json:"weekly_load"`
	WeeklyLoadAverage Average          `json:"weekly_srpe_average"`
	Attendance        Attendance       `json:"attendance"`
	TopObjectives     []ObjectiveCount `json:"top_objectives"`
	Balance           Balance          `json:"balance"`
}

type TeamAnalytics struct {
	Team        teamInfo           `json:"team"`
	Window      Window             `json:"window"`
	GeneratedAt time.Time          `json:"generated_at"`
	Record      Record             `json:"record"`
	Matches     []MatchPoint       `json:"matches"`
	Averages    map[string]Average `json:"averages"`
	Trend       Trend              `json:"trend"`
	Training    TrainingSummary    `json:"training"`
	Development DevelopmentFocus   `json:"development_focus"`
}

// teamData is everything the team computation needs, loaded once in one tenant transaction.
type teamData struct {
	team             teamInfo
	window           Window
	now              time.Time
	matches          []matchRow
	sessions         []sessionRow
	players          []playerRef
	attendance       []attendanceCount
	recordedSessions int
	blocks           []blockRow
}

func computeTeam(d teamData) TeamAnalytics {
	loc := d.team.location
	out := TeamAnalytics{
		Team: d.team, Window: d.window, GeneratedAt: d.now.UTC(),
		Record: computeRecord(d.matches), Matches: matchSeries(d.matches, loc),
		Averages: matchAverages(d.matches), Trend: computeTrend(d.matches, loc),
		Development: computeDevelopment(d.blocks, d.window),
	}
	training := TrainingSummary{ByStatus: map[string]int{}, TopObjectives: topObjectives(d.sessions, 8)}
	for _, status := range sessionStatuses {
		training.ByStatus[status] = 0
	}
	achieved, rpes := 0, make([]float64, 0)
	for _, session := range d.sessions {
		training.Sessions++
		training.ByStatus[session.Status]++
		if session.programme() {
			training.ProgrammeSessions++
		}
		if session.delivered() {
			training.DeliveredSessions++
		}
		if session.Feedback != nil {
			training.FeedbackSessions++
			rpes = append(rpes, float64(session.Feedback.RPE))
			if session.Feedback.ObjectiveAchieved {
				achieved++
			}
		} else if session.EventEnded && session.Status != "CANCELLED" && session.Status != "ARCHIVED" {
			training.FeedbackMissing++
		}
	}
	training.ObjectiveAchieved = rate(achieved, training.FeedbackSessions, training.FeedbackSessions)
	training.AverageRPE = mean(rpes, 1)
	training.LoadDistribution = loadDistribution(d.sessions)
	training.WeeklyLoad = weeklyLoad(d.sessions, d.window, loc)
	training.WeeklyLoadAverage = weeklyLoadAverage(training.WeeklyLoad)
	squad := 0
	for _, player := range d.players {
		if player.Status != "INACTIVE" {
			squad++
		}
	}
	training.Attendance = computeAttendance(d.sessions, squad, d.players, d.attendance, d.recordedSessions)
	training.Balance = computeBalance(d.sessions, loc)
	out.Training = training
	return out
}

func (s *Service) teamAnalytics(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	teamID := query.Get("team_id")
	if err := teamParam(teamID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := auth.Current(r.Context())
	var response TeamAnalytics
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
		data, err := loadTeamData(r.Context(), tx, p.OrganizationID, team, window, now)
		if err != nil {
			return err
		}
		response = computeTeam(data)
		return nil
	}) {
		httpx.JSON(w, 200, response)
	}
}

// loadTeam reads the team with its organization's timezone. The caller has already checked access.
func loadTeam(ctx context.Context, tx pgx.Tx, orgID, teamID string) (teamInfo, error) {
	team := teamInfo{ID: teamID}
	var timezone string
	err := tx.QueryRow(ctx, `SELECT t.name,t.age_group,t.level,o.timezone FROM teams t
	 JOIN organizations o ON o.id=t.organization_id WHERE t.organization_id=$1 AND t.id=$2`, orgID, teamID).
		Scan(&team.Name, &team.AgeGroup, &team.Level, &timezone)
	team.location = location(timezone)
	return team, err
}

func organizationLocation(ctx context.Context, tx pgx.Tx, orgID string) (*time.Location, error) {
	var timezone string
	if err := tx.QueryRow(ctx, `SELECT timezone FROM organizations WHERE id=$1`, orgID).Scan(&timezone); err != nil {
		return nil, err
	}
	return location(timezone), nil
}

func loadTeamData(ctx context.Context, tx pgx.Tx, orgID string, team teamInfo, w Window, now time.Time) (teamData, error) {
	d := teamData{team: team, window: w, now: now}
	var err error
	if d.matches, err = loadMatches(ctx, tx, orgID, team.ID, w, now); err != nil {
		return d, err
	}
	if d.sessions, err = loadSessions(ctx, tx, orgID, team.ID, w, now); err != nil {
		return d, err
	}
	if d.players, err = loadPlayers(ctx, tx, orgID, team.ID); err != nil {
		return d, err
	}
	if d.attendance, d.recordedSessions, err = loadAttendance(ctx, tx, orgID, programmeIDs(d.sessions)); err != nil {
		return d, err
	}
	d.blocks, err = loadBlocks(ctx, tx, orgID, team.ID, w)
	return d, err
}

// completedMatch is the one definition of a played match: both scores recorded, kick-off not in
// the future, and neither cancelled nor postponed. Positional parameters: $3 window start, $4
// window end, $5 now.
const completedMatch = `m.starts_at>=$3 AND m.starts_at<$4 AND m.starts_at<=$5
 AND m.score_for IS NOT NULL AND m.score_against IS NOT NULL AND m.status NOT IN ('CANCELLED','POSTPONED')`

func loadMatches(ctx context.Context, tx pgx.Tx, orgID, teamID string, w Window, now time.Time) ([]matchRow, error) {
	rows, err := tx.Query(ctx, `SELECT m.id::text,m.starts_at,m.opponent,m.competition,m.match_type,m.location,
	 m.score_for,m.score_against,m.possession::float8,m.shots,m.shots_on_target,m.xg::float8,m.passes,m.passes_completed,
	 m.progressive_passes,m.final_third_entries,m.turnovers,m.recoveries,m.duels_won
	 FROM matches m WHERE m.organization_id=$1 AND m.team_id=$2 AND `+completedMatch+`
	 ORDER BY m.starts_at,m.id LIMIT 1000`, orgID, teamID, w.StartsAt, w.EndsAt, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]matchRow, 0)
	for rows.Next() {
		var m matchRow
		if err := rows.Scan(&m.ID, &m.StartsAt, &m.Opponent, &m.Competition, &m.MatchType, &m.Location,
			&m.ScoreFor, &m.ScoreAgainst, &m.Possession, &m.Shots, &m.ShotsOnTarget, &m.XG, &m.Passes,
			&m.PassesCompleted, &m.ProgressivePasses, &m.FinalThirdEntries, &m.Turnovers, &m.Recoveries, &m.DuelsWon); err != nil {
			return nil, err
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

// sessionDate dates a training session by its active calendar event, else its first feedback,
// else its creation. Training plans have no date of their own until they are scheduled.
const sessionDate = `COALESCE(
 (SELECT e.starts_at FROM calendar_events e WHERE e.organization_id=s.organization_id AND e.training_id=s.id
   AND e.status<>'CANCELLED' ORDER BY e.starts_at DESC LIMIT 1),
 (SELECT min(f.created_at) FROM training_feedback f WHERE f.organization_id=s.organization_id AND f.training_id=s.id),
 s.created_at)`

func loadSessions(ctx context.Context, tx pgx.Tx, orgID, teamID string, w Window, now time.Time) ([]sessionRow, error) {
	rows, err := tx.Query(ctx, `SELECT s.id::text,s.title,s.primary_objective,s.training_load,s.status,s.duration_minutes,
	 d.at,CASE WHEN ev.starts_at IS NOT NULL THEN 'CALENDAR' WHEN d.at<>s.created_at THEN 'FEEDBACK' ELSE 'CREATED' END,
	 COALESCE(ev.ends_at<=$5,false),lf.attendance,lf.actual_duration,lf.rpe,lf.objective_achieved
	 FROM training_sessions s
	 LEFT JOIN LATERAL (SELECT e.starts_at,e.ends_at FROM calendar_events e WHERE e.organization_id=s.organization_id
	   AND e.training_id=s.id AND e.status<>'CANCELLED' ORDER BY e.starts_at DESC LIMIT 1) ev ON true
	 LEFT JOIN LATERAL (SELECT f.attendance,f.actual_duration,f.rpe,f.objective_achieved FROM training_feedback f
	   WHERE f.organization_id=s.organization_id AND f.training_id=s.id ORDER BY f.created_at DESC,f.id DESC LIMIT 1) lf ON true
	 CROSS JOIN LATERAL (SELECT `+sessionDate+` AS at) d
	 WHERE s.organization_id=$1 AND s.team_id=$2 AND d.at>=$3 AND d.at<$4
	 ORDER BY d.at,s.id LIMIT 3000`, orgID, teamID, w.StartsAt, w.EndsAt, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]sessionRow, 0)
	for rows.Next() {
		var item sessionRow
		var attendance, duration, rpe *int
		var achieved *bool
		if err := rows.Scan(&item.ID, &item.Title, &item.Objective, &item.Load, &item.Status, &item.Duration,
			&item.At, &item.DateBasis, &item.EventEnded, &attendance, &duration, &rpe, &achieved); err != nil {
			return nil, err
		}
		if attendance != nil && duration != nil && rpe != nil && achieved != nil {
			item.Feedback = &feedbackRow{Attendance: *attendance, ActualDuration: *duration, RPE: *rpe, ObjectiveAchieved: *achieved}
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func programmeIDs(sessions []sessionRow) []string {
	ids := make([]string, 0, len(sessions))
	for _, session := range sessions {
		if session.programme() {
			ids = append(ids, session.ID)
		}
	}
	return ids
}

func loadPlayers(ctx context.Context, tx pgx.Tx, orgID, teamID string) ([]playerRef, error) {
	rows, err := tx.Query(ctx, `SELECT id::text,first_name,last_name,shirt_number,position,status FROM players
	 WHERE organization_id=$1 AND team_id=$2 ORDER BY shirt_number NULLS LAST,first_name,last_name,id LIMIT 500`, orgID, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]playerRef, 0)
	for rows.Next() {
		var p playerRef
		if err := rows.Scan(&p.ID, &p.FirstName, &p.LastName, &p.ShirtNumber, &p.Position, &p.Status); err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

// loadAttendance returns per-player status counts and how many of the sessions carry any
// per-player attendance rows at all.
func loadAttendance(ctx context.Context, tx pgx.Tx, orgID string, sessionIDs []string) ([]attendanceCount, int, error) {
	items := make([]attendanceCount, 0)
	if len(sessionIDs) == 0 {
		return items, 0, nil
	}
	var recorded int
	if err := tx.QueryRow(ctx, `SELECT count(DISTINCT training_id)::int FROM training_attendance
	 WHERE organization_id=$1 AND training_id=ANY($2::text[]::uuid[])`, orgID, sessionIDs).Scan(&recorded); err != nil {
		return nil, 0, err
	}
	rows, err := tx.Query(ctx, `SELECT player_id::text,status,count(*)::int FROM training_attendance
	 WHERE organization_id=$1 AND training_id=ANY($2::text[]::uuid[]) GROUP BY player_id,status`, orgID, sessionIDs)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var c attendanceCount
		if err := rows.Scan(&c.PlayerID, &c.Status, &c.Count); err != nil {
			return nil, 0, err
		}
		items = append(items, c)
	}
	return items, recorded, rows.Err()
}

// loadBlocks reads curriculum blocks overlapping the window from curricula the staff committed to.
// Drafts are left out: generated curricula are stored as unreviewed drafts, and several can cover
// the same dates, so counting them would describe ideas rather than the team's programme.
func loadBlocks(ctx context.Context, tx pgx.Tx, orgID, teamID string, w Window) ([]blockRow, error) {
	rows, err := tx.Query(ctx, `SELECT b.curriculum_id::text,b.start_date,b.end_date,b.technical_focus,b.tactical_focus,
	 b.physical_focus,b.psychological_focus,b.social_focus
	 FROM curriculum_blocks b JOIN curricula c ON c.organization_id=b.organization_id AND c.id=b.curriculum_id
	 WHERE b.organization_id=$1 AND c.team_id=$2 AND c.status IN ('ACTIVE','COMPLETED')
	  AND b.start_date<=$4::date AND b.end_date>=$3::date
	 ORDER BY b.start_date,b.curriculum_id,b.sequence LIMIT 500`, orgID, teamID, w.From, w.To)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]blockRow, 0)
	for rows.Next() {
		var b blockRow
		if err := rows.Scan(&b.CurriculumID, &b.Start, &b.End, &b.Technical, &b.Tactical, &b.Physical,
			&b.Psychological, &b.Social); err != nil {
			return nil, err
		}
		items = append(items, b)
	}
	return items, rows.Err()
}
