package matches

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/store"
)

var (
	matchStatuses = map[string]bool{"SCHEDULED": true, "COMPLETED": true, "CANCELLED": true, "POSTPONED": true}
	matchTypes    = map[string]bool{"LEAGUE": true, "CUP": true, "FRIENDLY": true, "TOURNAMENT": true, "INTERNAL": true}
	venues        = map[string]bool{"": true, "HOME": true, "AWAY": true, "NEUTRAL": true}
)

// Pressing holds the optional pressing numbers a coach can count from video or the bench.
type Pressing struct {
	HighRegains         *int     `json:"high_regains,omitempty"`
	CounterpressRegains *int     `json:"counterpress_regains,omitempty"`
	PPDA                *float64 `json:"ppda,omitempty"`
}

func (p Pressing) empty() bool {
	return p.HighRegains == nil && p.CounterpressRegains == nil && p.PPDA == nil
}

// Match is a fixture or a result. Team statistics are nullable: NULL means "not recorded",
// which the AI review reports as a data gap instead of reading it as zero.
type Match struct {
	ID                string    `json:"id"`
	OrganizationID    string    `json:"organization_id"`
	TeamID            string    `json:"team_id"`
	Opponent          string    `json:"opponent"`
	Competition       string    `json:"competition"`
	MatchType         string    `json:"match_type"`
	Venue             string    `json:"venue"`
	StartsAt          time.Time `json:"starts_at"`
	Location          string    `json:"location"`
	Status            string    `json:"status"`
	ScoreFor          *int      `json:"score_for"`
	ScoreAgainst      *int      `json:"score_against"`
	Result            *string   `json:"result"`
	Formation         string    `json:"formation"`
	Possession        *float64  `json:"possession"`
	Shots             *int      `json:"shots"`
	ShotsOnTarget     *int      `json:"shots_on_target"`
	XG                *float64  `json:"xg"`
	Passes            *int      `json:"passes"`
	PassesCompleted   *int      `json:"passes_completed"`
	ProgressivePasses *int      `json:"progressive_passes"`
	FinalThirdEntries *int      `json:"final_third_entries"`
	Turnovers         *int      `json:"turnovers"`
	Recoveries        *int      `json:"recoveries"`
	DuelsWon          *int      `json:"duels_won"`
	PressingMetrics   Pressing  `json:"pressing_metrics"`
	Notes             string    `json:"notes"`
	VideoURL          string    `json:"video_url"`
	Version           int       `json:"version"`
	StatsVersion      int       `json:"stats_version"`
	PlayerStatCount   int       `json:"player_stat_count"`
	EventCount        int       `json:"event_count"`
	ObservationCount  int       `json:"observation_count"`
	ReviewCount       int       `json:"review_count"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

const matchColumns = `m.id::text,m.organization_id::text,m.team_id::text,m.opponent,m.competition,m.match_type,m.venue,
 m.starts_at,m.location,m.status,m.score_for,m.score_against,m.formation,m.possession::float8,m.shots,m.shots_on_target,
 m.xg::float8,m.passes,m.passes_completed,m.progressive_passes,m.final_third_entries,m.turnovers,m.recoveries,m.duels_won,
 m.pressing_metrics,m.notes,m.video_url,m.version,m.stats_version,m.created_at,m.updated_at,
 (SELECT count(*)::int FROM player_match_stats x WHERE x.organization_id=m.organization_id AND x.match_id=m.id),
 (SELECT count(*)::int FROM match_events x WHERE x.organization_id=m.organization_id AND x.match_id=m.id),
 (SELECT count(*)::int FROM coach_observations x WHERE x.organization_id=m.organization_id AND x.match_id=m.id),
 (SELECT count(*)::int FROM match_reviews x WHERE x.organization_id=m.organization_id AND x.match_id=m.id)`

func scanMatch(row pgx.Row) (Match, error) {
	var m Match
	var pressing []byte
	err := row.Scan(&m.ID, &m.OrganizationID, &m.TeamID, &m.Opponent, &m.Competition, &m.MatchType, &m.Venue,
		&m.StartsAt, &m.Location, &m.Status, &m.ScoreFor, &m.ScoreAgainst, &m.Formation, &m.Possession, &m.Shots,
		&m.ShotsOnTarget, &m.XG, &m.Passes, &m.PassesCompleted, &m.ProgressivePasses, &m.FinalThirdEntries,
		&m.Turnovers, &m.Recoveries, &m.DuelsWon, &pressing, &m.Notes, &m.VideoURL, &m.Version, &m.StatsVersion,
		&m.CreatedAt, &m.UpdatedAt, &m.PlayerStatCount, &m.EventCount, &m.ObservationCount, &m.ReviewCount)
	if err != nil {
		return m, err
	}
	// Rows written before this release may hold other keys; only the known metrics are exposed.
	_ = json.Unmarshal(pressing, &m.PressingMetrics)
	m.Result = result(m.Status, m.ScoreFor, m.ScoreAgainst)
	return m, nil
}

func result(status string, scored, conceded *int) *string {
	if status != "COMPLETED" || scored == nil || conceded == nil {
		return nil
	}
	outcome := "DRAW"
	if *scored > *conceded {
		outcome = "WIN"
	} else if *scored < *conceded {
		outcome = "LOSS"
	}
	return &outcome
}

// matchFields are the editable fields. A PATCH decodes onto the current values, so an absent
// key keeps its value and an explicit null clears a statistic (JSON merge-patch semantics).
type matchFields struct {
	Opponent          string   `json:"opponent"`
	Competition       string   `json:"competition"`
	MatchType         string   `json:"match_type"`
	Venue             string   `json:"venue"`
	StartsAt          string   `json:"starts_at"`
	Location          string   `json:"location"`
	Status            string   `json:"status"`
	ScoreFor          *int     `json:"score_for"`
	ScoreAgainst      *int     `json:"score_against"`
	Formation         string   `json:"formation"`
	Possession        *float64 `json:"possession"`
	Shots             *int     `json:"shots"`
	ShotsOnTarget     *int     `json:"shots_on_target"`
	XG                *float64 `json:"xg"`
	Passes            *int     `json:"passes"`
	PassesCompleted   *int     `json:"passes_completed"`
	ProgressivePasses *int     `json:"progressive_passes"`
	FinalThirdEntries *int     `json:"final_third_entries"`
	Turnovers         *int     `json:"turnovers"`
	Recoveries        *int     `json:"recoveries"`
	DuelsWon          *int     `json:"duels_won"`
	PressingMetrics   Pressing `json:"pressing_metrics"`
	Notes             string   `json:"notes"`
	VideoURL          string   `json:"video_url"`
}

type createInput struct {
	TeamID string `json:"team_id"`
	matchFields
}

type patchInput struct {
	matchFields
	Version int `json:"version"`
}

const maxCount = 10000

// kickOffAllowance covers clock differences between the coach's device and the server when
// something may only happen once the match has started.
const kickOffAllowance = 15 * time.Minute

func countField(value *int, max int, label string) error {
	if value != nil && (*value < 0 || *value > max) {
		return fail(400, label+" must be between 0 and "+strconv.Itoa(max)+".")
	}
	return nil
}

func completedWithin(done, attempted *int, doneLabel, attemptedLabel string) error {
	if done == nil {
		return nil
	}
	if attempted == nil {
		return fail(400, "Record "+attemptedLabel+" alongside "+doneLabel+".")
	}
	if *done > *attempted {
		return fail(400, strings.ToUpper(doneLabel[:1])+doneLabel[1:]+" cannot exceed "+attemptedLabel+".")
	}
	return nil
}

func round(value *float64, places int) *float64 {
	if value == nil {
		return nil
	}
	scale := math.Pow(10, float64(places))
	rounded := math.Round(*value*scale) / scale
	return &rounded
}

// clean normalises and validates the fields and returns the parsed kick-off time. The rules
// mirror football reality: a completed match has a score, completed actions never exceed attempts.
func (in *matchFields) clean(now time.Time) (time.Time, error) {
	var err error
	in.Opponent = strings.TrimSpace(in.Opponent)
	if in.Opponent == "" || tooLong(in.Opponent, 160) {
		return time.Time{}, fail(400, "Opponent is required and must be at most 160 characters.")
	}
	in.Competition, in.Location, in.Formation = text(in.Competition, 120), text(in.Location, 200), text(in.Formation, 40)
	in.Notes = text(in.Notes, 4000)
	in.MatchType = strings.ToUpper(strings.TrimSpace(in.MatchType))
	if in.MatchType == "" {
		in.MatchType = "LEAGUE"
	}
	if !matchTypes[in.MatchType] {
		return time.Time{}, fail(400, "Match type must be LEAGUE, CUP, FRIENDLY, TOURNAMENT or INTERNAL.")
	}
	in.Venue = strings.ToUpper(strings.TrimSpace(in.Venue))
	if !venues[in.Venue] {
		return time.Time{}, fail(400, "Venue must be HOME, AWAY or NEUTRAL, or empty when not recorded.")
	}
	in.Status = strings.ToUpper(strings.TrimSpace(in.Status))
	if in.Status == "" {
		in.Status = "SCHEDULED"
	}
	if !matchStatuses[in.Status] {
		return time.Time{}, fail(400, "Status must be SCHEDULED, COMPLETED, CANCELLED or POSTPONED.")
	}
	start, err := time.Parse(time.RFC3339, strings.TrimSpace(in.StartsAt))
	if err != nil {
		return time.Time{}, fail(400, "Kick-off (starts_at) must be an RFC 3339 date and time with a UTC offset, for example 2026-09-12T15:00:00+07:00.")
	}
	if start.Year() < 2000 || start.After(now.AddDate(3, 0, 0)) {
		return time.Time{}, fail(400, "Kick-off must be between the year 2000 and three years from now.")
	}
	in.StartsAt = start.Format(time.RFC3339)
	for _, score := range []*int{in.ScoreFor, in.ScoreAgainst} {
		if err = countField(score, 99, "Scores"); err != nil {
			return time.Time{}, err
		}
	}
	switch in.Status {
	case "COMPLETED":
		if in.ScoreFor == nil || in.ScoreAgainst == nil {
			return time.Time{}, fail(400, "A completed match needs both scores (score_for and score_against).")
		}
		if start.After(now.Add(kickOffAllowance)) {
			return time.Time{}, fail(400, "A match cannot be completed before its kick-off time. Check the date or keep it SCHEDULED.")
		}
	case "SCHEDULED", "POSTPONED":
		if in.ScoreFor != nil || in.ScoreAgainst != nil {
			return time.Time{}, fail(400, "Scores are recorded when the match is COMPLETED. Mark it completed or clear the scores.")
		}
	}
	if in.Possession != nil && (*in.Possession < 0 || *in.Possession > 100 || math.IsNaN(*in.Possession)) {
		return time.Time{}, fail(400, "Possession must be a percentage between 0 and 100.")
	}
	if in.XG != nil && (*in.XG < 0 || *in.XG > 20 || math.IsNaN(*in.XG)) {
		return time.Time{}, fail(400, "Expected goals (xg) must be between 0 and 20.")
	}
	in.Possession, in.XG = round(in.Possession, 1), round(in.XG, 2)
	counts := []struct {
		value *int
		label string
	}{
		{in.Shots, "Shots"}, {in.ShotsOnTarget, "Shots on target"}, {in.Passes, "Passes"},
		{in.PassesCompleted, "Passes completed"}, {in.ProgressivePasses, "Progressive passes"},
		{in.FinalThirdEntries, "Final third entries"}, {in.Turnovers, "Turnovers"}, {in.Recoveries, "Recoveries"},
		{in.DuelsWon, "Duels won"}, {in.PressingMetrics.HighRegains, "High regains"},
		{in.PressingMetrics.CounterpressRegains, "Counter-press regains"},
	}
	for _, count := range counts {
		if err = countField(count.value, maxCount, count.label); err != nil {
			return time.Time{}, err
		}
	}
	if err = completedWithin(in.ShotsOnTarget, in.Shots, "shots on target", "shots"); err != nil {
		return time.Time{}, err
	}
	if err = completedWithin(in.PassesCompleted, in.Passes, "passes completed", "passes"); err != nil {
		return time.Time{}, err
	}
	if ppda := in.PressingMetrics.PPDA; ppda != nil && (*ppda < 0 || *ppda > 100 || math.IsNaN(*ppda)) {
		return time.Time{}, fail(400, "PPDA must be between 0 and 100.")
	}
	in.PressingMetrics.PPDA = round(in.PressingMetrics.PPDA, 2)
	in.VideoURL = strings.TrimSpace(in.VideoURL)
	if in.VideoURL != "" {
		link, err := url.Parse(in.VideoURL)
		if err != nil || link.Scheme != "https" || link.Host == "" || link.User != nil || len(in.VideoURL) > 500 {
			return time.Time{}, fail(400, "Video link must be an https:// address of at most 500 characters.")
		}
	}
	return start, nil
}

func (in matchFields) pressingJSON() ([]byte, error) {
	if in.PressingMetrics.empty() {
		return []byte(`{}`), nil
	}
	return json.Marshal(in.PressingMetrics)
}

func (s *Service) loadMatch(ctx context.Context, tx pgx.Tx, id string, lock bool) (Match, error) {
	p := auth.Current(ctx)
	if !auth.ValidID(id) {
		return Match{}, fail(400, "Invalid match identifier.")
	}
	query := `SELECT ` + matchColumns + ` FROM matches m WHERE m.organization_id=$1 AND m.id=$2`
	if lock {
		query += " FOR UPDATE OF m"
	}
	match, err := scanMatch(tx.QueryRow(ctx, query, p.OrganizationID, id))
	if err != nil {
		return Match{}, err
	}
	return match, auth.CheckTeam(ctx, tx, match.TeamID)
}

// parseBound accepts an RFC 3339 instant, or a YYYY-MM-DD date in the academy's time zone. A date
// used as an upper bound includes that whole day.
func parseBound(value string, location *time.Location, upper bool) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	if instant, err := time.Parse(time.RFC3339, value); err == nil {
		return &instant, nil
	}
	day, err := time.ParseInLocation("2006-01-02", value, location)
	if err != nil {
		return nil, fail(400, "from and to must be YYYY-MM-DD dates or RFC 3339 date-times.")
	}
	if upper {
		day = day.AddDate(0, 0, 1)
	}
	return &day, nil
}

func (s *Service) listMatches(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	teamID := query.Get("team_id")
	if !auth.ValidID(teamID) {
		respond(w, r, fail(400, "team_id is required and must be a valid team identifier."))
		return
	}
	status := strings.ToUpper(strings.TrimSpace(query.Get("status")))
	if status != "" && !matchStatuses[status] {
		respond(w, r, fail(400, "status must be SCHEDULED, COMPLETED, CANCELLED or POSTPONED."))
		return
	}
	limit := 100
	if raw := query.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			respond(w, r, fail(400, "limit must be between 1 and 200."))
			return
		}
		limit = parsed
	}
	p := auth.Current(r.Context())
	items := make([]Match, 0)
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, teamID); err != nil {
			return err
		}
		location, err := organizationLocation(r.Context(), tx, p.OrganizationID)
		if err != nil {
			return err
		}
		from, err := parseBound(query.Get("from"), location, false)
		if err != nil {
			return err
		}
		to, err := parseBound(query.Get("to"), location, true)
		if err != nil {
			return err
		}
		if from != nil && to != nil && !to.After(*from) {
			return fail(400, "to must be after from.")
		}
		rows, err := tx.Query(r.Context(), `SELECT `+matchColumns+` FROM matches m
		 WHERE m.organization_id=$1 AND m.team_id=$2 AND ($3::timestamptz IS NULL OR m.starts_at>=$3)
		  AND ($4::timestamptz IS NULL OR m.starts_at<$4) AND ($5='' OR m.status=$5)
		 ORDER BY m.starts_at DESC,m.id LIMIT $6`, p.OrganizationID, teamID, from, to, status, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			match, err := scanMatch(rows)
			if err != nil {
				return err
			}
			items = append(items, match)
		}
		return rows.Err()
	}) {
		httpx.JSON(w, 200, map[string]any{"items": items})
	}
}

// notifyCompleted is the MATCH_COMPLETED trigger: it reminds the coach what makes a review
// useful. It never spends AI budget on the coach's behalf.
func notifyCompleted(ctx context.Context, tx pgx.Tx, match Match) error {
	p := auth.Current(ctx)
	body := "Result recorded against " + match.Opponent + ". Add player statistics, events and observations, then request an AI match review."
	_, err := tx.Exec(ctx, `INSERT INTO notifications(id,organization_id,user_id,title,body,href) VALUES($1,$2,$3,$4,$5,$6)`,
		store.NewID(), p.OrganizationID, p.UserID, "Match completed", body, "/matches/"+match.ID)
	return err
}

func (s *Service) createMatch(w http.ResponseWriter, r *http.Request) {
	var in createInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !auth.ValidID(in.TeamID) {
		respond(w, r, fail(400, "team_id is required and must be a valid team identifier."))
		return
	}
	start, err := in.clean(s.now())
	if err != nil {
		respond(w, r, err)
		return
	}
	pressing, err := in.pressingJSON()
	if err != nil {
		respond(w, r, err)
		return
	}
	p := auth.Current(r.Context())
	var match Match
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, in.TeamID); err != nil {
			return err
		}
		id := store.NewID()
		if _, err := tx.Exec(r.Context(), `INSERT INTO matches(id,organization_id,team_id,opponent,competition,match_type,venue,
		 starts_at,location,status,score_for,score_against,formation,possession,shots,shots_on_target,xg,passes,passes_completed,
		 progressive_passes,final_third_entries,turnovers,recoveries,duels_won,pressing_metrics,notes,video_url)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27)`,
			id, p.OrganizationID, in.TeamID, in.Opponent, in.Competition, in.MatchType, in.Venue, start, in.Location,
			in.Status, in.ScoreFor, in.ScoreAgainst, in.Formation, in.Possession, in.Shots, in.ShotsOnTarget, in.XG,
			in.Passes, in.PassesCompleted, in.ProgressivePasses, in.FinalThirdEntries, in.Turnovers, in.Recoveries,
			in.DuelsWon, pressing, in.Notes, in.VideoURL); err != nil {
			return err
		}
		var err error
		if match, err = s.loadMatch(r.Context(), tx, id, false); err != nil {
			return err
		}
		if match.Status == "COMPLETED" {
			if err = notifyCompleted(r.Context(), tx, match); err != nil {
				return err
			}
		}
		return audit(r.Context(), tx, "match.created", "match", id, map[string]any{"team_id": in.TeamID, "status": match.Status})
	}) {
		httpx.JSON(w, 201, match)
	}
}

// matchDetail is one match with everything recorded against it.
type matchDetail struct {
	Match
	PlayerStats  []PlayerStat   `json:"player_stats"`
	Events       []Event        `json:"events"`
	Observations []Observation  `json:"observations"`
	LatestReview *Review        `json:"latest_review"`
	EventSummary zoneSummaryOut `json:"event_summary"`
}

func (s *Service) getMatch(w http.ResponseWriter, r *http.Request) {
	var detail matchDetail
	if s.run(w, r, func(tx pgx.Tx) error {
		match, err := s.loadMatch(r.Context(), tx, chi.URLParam(r, "match"), false)
		if err != nil {
			return err
		}
		detail.Match = match
		if detail.PlayerStats, err = loadPlayerStats(r.Context(), tx, match.ID); err != nil {
			return err
		}
		if detail.Events, err = loadEvents(r.Context(), tx, match.ID); err != nil {
			return err
		}
		detail.EventSummary = summarise(match.ID, detail.Events)
		if detail.Observations, err = queryObservations(r.Context(), tx, observationFilter{TeamID: match.TeamID, MatchID: match.ID, Limit: 200}); err != nil {
			return err
		}
		reviews, err := s.queryReviews(r.Context(), tx, match, 1)
		if err != nil {
			return err
		}
		if len(reviews) > 0 {
			detail.LatestReview = &reviews[0]
		}
		return nil
	}) {
		httpx.JSON(w, 200, detail)
	}
}

// decodePatch applies the request body onto the current values with unknown keys rejected.
func decodePatch(body []byte, current Match) (patchInput, error) {
	var in patchInput
	base, err := json.Marshal(current)
	if err != nil {
		return in, err
	}
	// Starting from a copy of the stored match keeps every field the request does not mention.
	if err = json.Unmarshal(base, &in.matchFields); err != nil {
		return in, err
	}
	in.Version = 0
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&in); err != nil {
		return in, fail(400, "Invalid JSON request: "+err.Error())
	}
	return in, nil
}

func (s *Service) updateMatch(w http.ResponseWriter, r *http.Request) {
	var body json.RawMessage
	if !httpx.Decode(w, r, &body) {
		return
	}
	// Validate the shape and version before opening a transaction.
	probe, err := decodePatch(body, Match{})
	if err != nil {
		respond(w, r, err)
		return
	}
	if probe.Version < 1 {
		respond(w, r, fail(400, "Include the version you are editing."))
		return
	}
	id := chi.URLParam(r, "match")
	p := auth.Current(r.Context())
	var match Match
	if s.run(w, r, func(tx pgx.Tx) error {
		current, err := s.loadMatch(r.Context(), tx, id, true)
		if err != nil {
			return err
		}
		if current.Version != probe.Version {
			return fail(409, "This match changed since you opened it. Reload and reapply your edits.")
		}
		in, err := decodePatch(body, current)
		if err != nil {
			return err
		}
		start, err := in.clean(s.now())
		if err != nil {
			return err
		}
		if current.PlayerStatCount > 0 {
			if in.Status != "COMPLETED" {
				return fail(409, "This match has a player statistics sheet. Clear the sheet before changing the match from COMPLETED.")
			}
			var goals int
			if err := tx.QueryRow(r.Context(), `SELECT coalesce(sum(goals),0)::int FROM player_match_stats WHERE organization_id=$1 AND match_id=$2`,
				p.OrganizationID, id).Scan(&goals); err != nil {
				return err
			}
			if in.ScoreFor != nil && goals > *in.ScoreFor {
				return fail(400, "The player sheet records "+strconv.Itoa(goals)+" goals, more than the team's score. Correct the sheet first.")
			}
		}
		pressing, err := in.pressingJSON()
		if err != nil {
			return err
		}
		if _, err = tx.Exec(r.Context(), `UPDATE matches SET opponent=$3,competition=$4,match_type=$5,venue=$6,starts_at=$7,location=$8,
		 status=$9,score_for=$10,score_against=$11,formation=$12,possession=$13,shots=$14,shots_on_target=$15,xg=$16,passes=$17,
		 passes_completed=$18,progressive_passes=$19,final_third_entries=$20,turnovers=$21,recoveries=$22,duels_won=$23,
		 pressing_metrics=$24,notes=$25,video_url=$26,version=version+1,updated_at=now()
		 WHERE organization_id=$1 AND id=$2`,
			p.OrganizationID, id, in.Opponent, in.Competition, in.MatchType, in.Venue, start, in.Location, in.Status,
			in.ScoreFor, in.ScoreAgainst, in.Formation, in.Possession, in.Shots, in.ShotsOnTarget, in.XG, in.Passes,
			in.PassesCompleted, in.ProgressivePasses, in.FinalThirdEntries, in.Turnovers, in.Recoveries, in.DuelsWon,
			pressing, in.Notes, in.VideoURL); err != nil {
			return err
		}
		if match, err = s.loadMatch(r.Context(), tx, id, false); err != nil {
			return err
		}
		if current.Status != "COMPLETED" && match.Status == "COMPLETED" {
			if err = notifyCompleted(r.Context(), tx, match); err != nil {
				return err
			}
		}
		return audit(r.Context(), tx, "match.updated", "match", id, map[string]any{"version": match.Version, "status": match.Status})
	}) {
		httpx.JSON(w, 200, match)
	}
}

// deleteMatch removes a fixture entered by mistake. Anything with recorded football data is
// history: the coach cancels it instead, so reviews and observations never lose their match.
func (s *Service) deleteMatch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version int `json:"version"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Version < 1 {
		respond(w, r, fail(400, "Include the version you are deleting."))
		return
	}
	id := chi.URLParam(r, "match")
	p := auth.Current(r.Context())
	if s.run(w, r, func(tx pgx.Tx) error {
		current, err := s.loadMatch(r.Context(), tx, id, true)
		if err != nil {
			return err
		}
		if current.Version != in.Version {
			return fail(409, "This match changed since you opened it. Reload before deleting.")
		}
		if current.PlayerStatCount+current.EventCount+current.ObservationCount+current.ReviewCount > 0 {
			return fail(409, "This match has recorded statistics, events, observations or reviews. Set its status to CANCELLED instead.")
		}
		if _, err = tx.Exec(r.Context(), `DELETE FROM matches WHERE organization_id=$1 AND id=$2`, p.OrganizationID, id); err != nil {
			return err
		}
		return audit(r.Context(), tx, "match.deleted", "match", id, map[string]any{"opponent": current.Opponent, "team_id": current.TeamID})
	}) {
		httpx.JSON(w, 200, map[string]bool{"deleted": true})
	}
}
