package analytics

import (
	"math"
	"sort"
	"strings"
	"time"
)

// Metric shapes. Every value is null when n is zero, so a chart can tell "no data" from zero.

// Average is a mean (or a single total) over n records.
type Average struct {
	Value *float64 `json:"value"`
	N     int      `json:"n"`
}

// Rate is numerator / denominator × 100 over n records that carried both values.
type Rate struct {
	Value       *float64 `json:"value"`
	N           int      `json:"n"`
	Numerator   int      `json:"numerator"`
	Denominator int      `json:"denominator"`
}

// Total is a sum over the n records that carried the value.
type Total struct {
	Value *int `json:"value"`
	N     int  `json:"n"`
}

func round(value float64, digits int) *float64 {
	scale := math.Pow(10, float64(digits))
	rounded := math.Round(value*scale) / scale
	return &rounded
}

func mean(values []float64, digits int) Average {
	if len(values) == 0 {
		return Average{N: 0}
	}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return Average{Value: round(sum/float64(len(values)), digits), N: len(values)}
}

func rate(numerator, denominator, n int) Rate {
	result := Rate{N: n, Numerator: numerator, Denominator: denominator}
	if denominator > 0 {
		result.Value = round(float64(numerator)*100/float64(denominator), 1)
	}
	return result
}

func total(values []*int) Total {
	sum, n := 0, 0
	for _, v := range values {
		if v != nil {
			sum += *v
			n++
		}
	}
	if n == 0 {
		return Total{}
	}
	return Total{Value: &sum, N: n}
}

// Matches ---------------------------------------------------------------------

type matchRow struct {
	ID                string
	StartsAt          time.Time
	Opponent          string
	Competition       string
	MatchType         string
	Location          string
	ScoreFor          int
	ScoreAgainst      int
	Possession        *float64
	Shots             *int
	ShotsOnTarget     *int
	XG                *float64
	Passes            *int
	PassesCompleted   *int
	ProgressivePasses *int
	FinalThirdEntries *int
	Turnovers         *int
	Recoveries        *int
	DuelsWon          *int
}

func result(scoreFor, scoreAgainst int) string {
	switch {
	case scoreFor > scoreAgainst:
		return "W"
	case scoreFor < scoreAgainst:
		return "L"
	}
	return "D"
}

func points(scoreFor, scoreAgainst int) int {
	switch result(scoreFor, scoreAgainst) {
	case "W":
		return 3
	case "D":
		return 1
	}
	return 0
}

// percentOf is part / whole × 100, null when either is missing or nothing was attempted (a
// match with zero passes has no pass completion, not 0%).
func percentOf(part, whole *int) *float64 {
	if part == nil || whole == nil || *whole <= 0 {
		return nil
	}
	return round(float64(*part)*100/float64(*whole), 1)
}

type Record struct {
	Played         int     `json:"played"`
	Won            int     `json:"won"`
	Drawn          int     `json:"drawn"`
	Lost           int     `json:"lost"`
	GoalsFor       int     `json:"goals_for"`
	GoalsAgainst   int     `json:"goals_against"`
	GoalDifference int     `json:"goal_difference"`
	CleanSheets    int     `json:"clean_sheets"`
	Points         int     `json:"points"`
	WinRate        Rate    `json:"win_rate"`
	PointsPerMatch Average `json:"points_per_match"`
}

func computeRecord(matches []matchRow) Record {
	var r Record
	for _, m := range matches {
		r.Played++
		switch result(m.ScoreFor, m.ScoreAgainst) {
		case "W":
			r.Won++
		case "D":
			r.Drawn++
		default:
			r.Lost++
		}
		r.GoalsFor += m.ScoreFor
		r.GoalsAgainst += m.ScoreAgainst
		r.Points += points(m.ScoreFor, m.ScoreAgainst)
		if m.ScoreAgainst == 0 {
			r.CleanSheets++
		}
	}
	r.GoalDifference = r.GoalsFor - r.GoalsAgainst
	r.WinRate = rate(r.Won, r.Played, r.Played)
	if r.Played > 0 {
		r.PointsPerMatch = Average{Value: round(float64(r.Points)/float64(r.Played), 2), N: r.Played}
	}
	return r
}

type MatchPoint struct {
	ID                string    `json:"id"`
	Date              string    `json:"date"`
	StartsAt          time.Time `json:"starts_at"`
	Opponent          string    `json:"opponent"`
	Competition       string    `json:"competition"`
	MatchType         string    `json:"match_type"`
	ScoreFor          int       `json:"score_for"`
	ScoreAgainst      int       `json:"score_against"`
	Result            string    `json:"result"`
	Possession        *float64  `json:"possession"`
	Passes            *int      `json:"passes"`
	PassesCompleted   *int      `json:"passes_completed"`
	PassCompletion    *float64  `json:"pass_completion"`
	Shots             *int      `json:"shots"`
	ShotsOnTarget     *int      `json:"shots_on_target"`
	XG                *float64  `json:"xg"`
	ProgressivePasses *int      `json:"progressive_passes"`
	FinalThirdEntries *int      `json:"final_third_entries"`
	Turnovers         *int      `json:"turnovers"`
	Recoveries        *int      `json:"recoveries"`
	DuelsWon          *int      `json:"duels_won"`
}

func matchSeries(matches []matchRow, loc *time.Location) []MatchPoint {
	points := make([]MatchPoint, 0, len(matches))
	for _, m := range matches {
		points = append(points, MatchPoint{
			ID: m.ID, Date: m.StartsAt.In(loc).Format(time.DateOnly), StartsAt: m.StartsAt, Opponent: m.Opponent,
			Competition: m.Competition, MatchType: m.MatchType, ScoreFor: m.ScoreFor, ScoreAgainst: m.ScoreAgainst,
			Result: result(m.ScoreFor, m.ScoreAgainst), Possession: m.Possession, Passes: m.Passes,
			PassesCompleted: m.PassesCompleted, PassCompletion: percentOf(m.PassesCompleted, m.Passes),
			Shots: m.Shots, ShotsOnTarget: m.ShotsOnTarget, XG: m.XG, ProgressivePasses: m.ProgressivePasses,
			FinalThirdEntries: m.FinalThirdEntries, Turnovers: m.Turnovers, Recoveries: m.Recoveries, DuelsWon: m.DuelsWon,
		})
	}
	return points
}

// matchMetric is one team statistic the dashboard averages and trends. Pass completion is the
// one ratio: it is pooled (all completed passes / all attempted passes), so a match with few
// passes does not weigh as much as one with many.
type matchMetric struct {
	Key            string
	Label          string
	HigherIsBetter bool
	digits         int
	value          func(matchRow) *float64
	ratio          func(matchRow) (num, den *int)
}

func intValue(v *int) *float64 {
	if v == nil {
		return nil
	}
	f := float64(*v)
	return &f
}

var matchMetrics = []matchMetric{
	{Key: "goals_for", Label: "Goals for per match", HigherIsBetter: true, digits: 2,
		value: func(m matchRow) *float64 { return intValue(&m.ScoreFor) }},
	{Key: "goals_against", Label: "Goals against per match", HigherIsBetter: false, digits: 2,
		value: func(m matchRow) *float64 { return intValue(&m.ScoreAgainst) }},
	{Key: "points", Label: "Points per match", HigherIsBetter: true, digits: 2,
		value: func(m matchRow) *float64 { p := points(m.ScoreFor, m.ScoreAgainst); return intValue(&p) }},
	{Key: "possession", Label: "Possession %", HigherIsBetter: true, digits: 1,
		value: func(m matchRow) *float64 { return m.Possession }},
	{Key: "pass_completion", Label: "Pass completion %", HigherIsBetter: true, digits: 1,
		ratio: func(m matchRow) (*int, *int) { return m.PassesCompleted, m.Passes }},
	{Key: "shots", Label: "Shots per match", HigherIsBetter: true, digits: 1,
		value: func(m matchRow) *float64 { return intValue(m.Shots) }},
	{Key: "shots_on_target", Label: "Shots on target per match", HigherIsBetter: true, digits: 1,
		value: func(m matchRow) *float64 { return intValue(m.ShotsOnTarget) }},
	{Key: "xg", Label: "Expected goals (xG) per match", HigherIsBetter: true, digits: 2,
		value: func(m matchRow) *float64 { return m.XG }},
	{Key: "turnovers", Label: "Turnovers per match", HigherIsBetter: false, digits: 1,
		value: func(m matchRow) *float64 { return intValue(m.Turnovers) }},
	{Key: "final_third_entries", Label: "Final-third entries per match", HigherIsBetter: true, digits: 1,
		value: func(m matchRow) *float64 { return intValue(m.FinalThirdEntries) }},
	{Key: "recoveries", Label: "Ball recoveries per match", HigherIsBetter: true, digits: 1,
		value: func(m matchRow) *float64 { return intValue(m.Recoveries) }},
	{Key: "duels_won", Label: "Duels won per match", HigherIsBetter: true, digits: 1,
		value: func(m matchRow) *float64 { return intValue(m.DuelsWon) }},
	{Key: "progressive_passes", Label: "Progressive passes per match", HigherIsBetter: true, digits: 1,
		value: func(m matchRow) *float64 { return intValue(m.ProgressivePasses) }},
}

func (metric matchMetric) aggregate(matches []matchRow) Average {
	if metric.ratio != nil {
		num, den, n := 0, 0, 0
		for _, m := range matches {
			completed, attempted := metric.ratio(m)
			if completed == nil || attempted == nil || *attempted <= 0 {
				continue
			}
			num += *completed
			den += *attempted
			n++
		}
		if n == 0 {
			return Average{}
		}
		return Average{Value: round(float64(num)*100/float64(den), metric.digits), N: n}
	}
	values := make([]float64, 0, len(matches))
	for _, m := range matches {
		if v := metric.value(m); v != nil {
			values = append(values, *v)
		}
	}
	return mean(values, metric.digits)
}

func matchAverages(matches []matchRow) map[string]Average {
	averages := make(map[string]Average, len(matchMetrics))
	for _, metric := range matchMetrics {
		averages[metric.Key] = metric.aggregate(matches)
	}
	return averages
}

// Trend compares the most recent k completed matches in the window with the k before them,
// where k = min(5, floor(n/2)). Equal-sized groups keep the comparison fair; with fewer than two
// completed matches there is nothing to compare and the method says so.
type Trend struct {
	Method   string        `json:"method"`
	K        int           `json:"k"`
	Recent   *TrendSpan    `json:"recent"`
	Previous *TrendSpan    `json:"previous"`
	Metrics  []TrendMetric `json:"metrics"`
}

type TrendSpan struct {
	From string `json:"from"`
	To   string `json:"to"`
	N    int    `json:"n"`
}

type TrendMetric struct {
	Key            string   `json:"key"`
	Label          string   `json:"label"`
	HigherIsBetter bool     `json:"higher_is_better"`
	Recent         Average  `json:"recent"`
	Previous       Average  `json:"previous"`
	Change         *float64 `json:"change"`
}

const trendGroupSize = 5

// splitTrend returns the previous and recent groups from matches sorted oldest first.
func splitTrend(matches []matchRow) (previous, recent []matchRow) {
	k := len(matches) / 2
	if k > trendGroupSize {
		k = trendGroupSize
	}
	if k == 0 {
		return nil, nil
	}
	n := len(matches)
	return matches[n-2*k : n-k], matches[n-k:]
}

func computeTrend(matches []matchRow, loc *time.Location) Trend {
	previous, recent := splitTrend(matches)
	if len(recent) == 0 {
		return Trend{Method: "insufficient_data", Metrics: []TrendMetric{}}
	}
	span := func(group []matchRow) *TrendSpan {
		return &TrendSpan{
			From: group[0].StartsAt.In(loc).Format(time.DateOnly),
			To:   group[len(group)-1].StartsAt.In(loc).Format(time.DateOnly), N: len(group),
		}
	}
	trend := Trend{Method: "last_k_vs_previous_k", K: len(recent), Recent: span(recent), Previous: span(previous)}
	for _, metric := range matchMetrics {
		item := TrendMetric{Key: metric.Key, Label: metric.Label, HigherIsBetter: metric.HigherIsBetter,
			Recent: metric.aggregate(recent), Previous: metric.aggregate(previous)}
		if item.Recent.Value != nil && item.Previous.Value != nil {
			item.Change = round(*item.Recent.Value-*item.Previous.Value, metric.digits)
		}
		trend.Metrics = append(trend.Metrics, item)
	}
	return trend
}

// Training ----------------------------------------------------------------------

var sessionStatuses = []string{"DRAFT", "APPROVED", "SCHEDULED", "COMPLETED", "CANCELLED", "ARCHIVED"}
var trainingLoads = []string{"LOW", "MEDIUM", "HIGH", "RECOVERY"}

type feedbackRow struct {
	Attendance        int
	ActualDuration    int
	RPE               int
	ObjectiveAchieved bool
}

// sessionRow is one training session dated by when it happens: its active calendar event, else
// its first feedback, else when it was created (DateBasis says which).
type sessionRow struct {
	ID         string
	Title      string
	Objective  string
	Load       string
	Status     string
	Duration   int
	At         time.Time
	DateBasis  string
	EventEnded bool
	Feedback   *feedbackRow
}

// programme sessions are the ones the team committed to; drafts are ideas and cancelled or
// archived sessions did not happen.
func (s sessionRow) programme() bool {
	return s.Status == "APPROVED" || s.Status == "SCHEDULED" || s.Status == "COMPLETED"
}

func (s sessionRow) delivered() bool { return s.Status == "COMPLETED" || s.Feedback != nil }

type LoadShare struct {
	Load     string   `json:"load"`
	Sessions int      `json:"sessions"`
	Minutes  int      `json:"planned_minutes"`
	Share    *float64 `json:"share_pct"`
}

type LoadDistribution struct {
	N     int         `json:"n"`
	Items []LoadShare `json:"items"`
}

func loadDistribution(sessions []sessionRow) LoadDistribution {
	counts := map[string]*LoadShare{}
	items := make([]LoadShare, len(trainingLoads))
	for index, load := range trainingLoads {
		items[index] = LoadShare{Load: load}
		counts[load] = &items[index]
	}
	n := 0
	for _, session := range sessions {
		if !session.programme() {
			continue
		}
		if item, ok := counts[session.Load]; ok {
			item.Sessions++
			item.Minutes += session.Duration
			n++
		}
	}
	for index := range items {
		if n > 0 {
			items[index].Share = round(float64(items[index].Sessions)*100/float64(n), 1)
		}
	}
	return LoadDistribution{N: n, Items: items}
}

// WeekLoad is session-RPE load (RPE × actual minutes, from each session's latest feedback)
// bucketed by ISO week in the organization's timezone.
type WeekLoad struct {
	Week              string  `json:"week"`
	WeekStart         string  `json:"week_start"`
	ProgrammeSessions int     `json:"programme_sessions"`
	FeedbackSessions  int     `json:"feedback_sessions"`
	Minutes           *int    `json:"minutes"`
	SRPELoad          *int    `json:"srpe_load"`
	AverageRPE        Average `json:"average_rpe"`
}

func weeklyLoad(sessions []sessionRow, w Window, loc *time.Location) []WeekLoad {
	weeks := make([]WeekLoad, 0, w.Days/7+2)
	index := map[string]int{}
	rpes := map[string][]float64{}
	_, cursor := isoWeek(w.StartsAt, loc)
	for cursor.Before(w.EndsAt) {
		label, monday := isoWeek(cursor, loc)
		index[label] = len(weeks)
		weeks = append(weeks, WeekLoad{Week: label, WeekStart: monday.Format(time.DateOnly)})
		cursor = time.Date(monday.Year(), monday.Month(), monday.Day()+7, 0, 0, 0, 0, loc)
	}
	for _, session := range sessions {
		label, _ := isoWeek(session.At, loc)
		position, ok := index[label]
		if !ok {
			continue
		}
		week := &weeks[position]
		if session.programme() {
			week.ProgrammeSessions++
		}
		if session.Feedback == nil {
			continue
		}
		f := session.Feedback
		week.FeedbackSessions++
		if week.Minutes == nil {
			week.Minutes, week.SRPELoad = new(int), new(int)
		}
		*week.Minutes += f.ActualDuration
		*week.SRPELoad += f.RPE * f.ActualDuration
		rpes[label] = append(rpes[label], float64(f.RPE))
	}
	for position := range weeks {
		weeks[position].AverageRPE = mean(rpes[weeks[position].Week], 1)
	}
	return weeks
}

// weeklyLoadAverage averages sRPE over the weeks that have feedback, so an unrecorded week does
// not drag the average towards zero.
func weeklyLoadAverage(weeks []WeekLoad) Average {
	values := make([]float64, 0, len(weeks))
	for _, week := range weeks {
		if week.SRPELoad != nil {
			values = append(values, float64(*week.SRPELoad))
		}
	}
	return mean(values, 0)
}

type ObjectiveCount struct {
	Objective string `json:"objective"`
	Sessions  int    `json:"sessions"`
}

// topObjectives groups programme sessions by objective ignoring case and spacing, keeping the
// most recent wording for display.
func topObjectives(sessions []sessionRow, limit int) []ObjectiveCount {
	type group struct {
		display string
		count   int
		latest  time.Time
	}
	groups := map[string]*group{}
	for _, session := range sessions {
		if !session.programme() {
			continue
		}
		key := strings.Join(strings.Fields(strings.ToLower(session.Objective)), " ")
		if key == "" {
			continue
		}
		g, ok := groups[key]
		if !ok {
			g = &group{}
			groups[key] = g
		}
		g.count++
		if !session.At.Before(g.latest) {
			g.latest, g.display = session.At, strings.TrimSpace(session.Objective)
		}
	}
	items := make([]ObjectiveCount, 0, len(groups))
	for _, g := range groups {
		items = append(items, ObjectiveCount{Objective: g.display, Sessions: g.count})
	}
	sort.Slice(items, func(a, b int) bool {
		if items[a].Sessions != items[b].Sessions {
			return items[a].Sessions > items[b].Sessions
		}
		return items[a].Objective < items[b].Objective
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items
}

// Training balance ----------------------------------------------------------------

type ThemeShare struct {
	Theme            string   `json:"theme"`
	Label            string   `json:"label"`
	Sessions         int      `json:"sessions"`
	WeightedSessions float64  `json:"weighted_sessions"`
	Share            *float64 `json:"share_pct"`
}

type ClassifiedSession struct {
	TrainingID string   `json:"training_id"`
	Date       string   `json:"date"`
	DateBasis  string   `json:"date_basis"`
	Title      string   `json:"title"`
	Themes     []string `json:"themes"`
}

// Balance counts, for each theme, the programme sessions that mention it. A session in k themes
// adds 1/k to each theme's weighted count, so share_pct sums to 100 across themes while
// "sessions" still answers "how many sessions touched this theme".
type Balance struct {
	Method       string              `json:"method"`
	N            int                 `json:"n"`
	Classified   int                 `json:"classified"`
	Unclassified int                 `json:"unclassified"`
	Themes       []ThemeShare        `json:"themes"`
	Recent       []ClassifiedSession `json:"recent_sessions"`
	RecentCounts map[string]int      `json:"recent_counts"`
}

const recentBalanceSessions = 8

func computeBalance(sessions []sessionRow, loc *time.Location) Balance {
	balance := Balance{Method: "keyword", Themes: make([]ThemeShare, len(themes)), Recent: []ClassifiedSession{}, RecentCounts: map[string]int{}}
	position := map[string]int{}
	for index, theme := range themes {
		balance.Themes[index] = ThemeShare{Theme: theme.Key, Label: theme.Label}
		position[theme.Key] = index
		balance.RecentCounts[theme.Key] = 0
	}
	classified := make([]ClassifiedSession, 0, len(sessions))
	for _, session := range sessions {
		if !session.programme() {
			continue
		}
		balance.N++
		keys := classify(session.Title, session.Objective)
		classified = append(classified, ClassifiedSession{
			TrainingID: session.ID, Date: session.At.In(loc).Format(time.DateOnly), DateBasis: session.DateBasis,
			Title: session.Title, Themes: keys,
		})
		if len(keys) == 0 {
			balance.Unclassified++
			continue
		}
		balance.Classified++
		weight := 1 / float64(len(keys))
		for _, key := range keys {
			item := &balance.Themes[position[key]]
			item.Sessions++
			item.WeightedSessions += weight
		}
	}
	for index := range balance.Themes {
		item := &balance.Themes[index]
		item.WeightedSessions = *round(item.WeightedSessions, 2)
		if balance.Classified > 0 {
			item.Share = round(item.WeightedSessions*100/float64(balance.Classified), 1)
		}
	}
	// Sessions arrive oldest first; the recent list is newest first, like a coach reads a log.
	for index := len(classified) - 1; index >= 0 && len(balance.Recent) < recentBalanceSessions; index-- {
		balance.Recent = append(balance.Recent, classified[index])
		for _, key := range classified[index].Themes {
			balance.RecentCounts[key]++
		}
	}
	return balance
}

// Attendance ------------------------------------------------------------------------

type attendanceCount struct {
	PlayerID string
	Status   string
	Count    int
}

type playerRef struct {
	ID          string `json:"id"`
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	ShirtNumber *int   `json:"shirt_number"`
	Position    string `json:"position"`
	Status      string `json:"status"`
}

type PlayerAttendance struct {
	Player   playerRef `json:"player"`
	Recorded int       `json:"recorded"`
	Present  int       `json:"present"`
	Late     int       `json:"late"`
	Excused  int       `json:"excused"`
	Absent   int       `json:"absent"`
	Rate     Rate      `json:"rate"`
}

// playerAttendance: attended = PRESENT + LATE; an excused absence is still an absence, but it is
// reported separately so the coach can see why.
func playerAttendance(player playerRef, counts []attendanceCount) PlayerAttendance {
	item := PlayerAttendance{Player: player}
	for _, c := range counts {
		if c.PlayerID != player.ID {
			continue
		}
		switch c.Status {
		case "PRESENT":
			item.Present += c.Count
		case "LATE":
			item.Late += c.Count
		case "EXCUSED":
			item.Excused += c.Count
		case "ABSENT":
			item.Absent += c.Count
		}
	}
	item.Recorded = item.Present + item.Late + item.Excused + item.Absent
	item.Rate = rate(item.Present+item.Late, item.Recorded, item.Recorded)
	return item
}

type Attendance struct {
	SquadSize          int                `json:"squad_size"`
	AveragePresent     Average            `json:"average_present"`
	Rate               Average            `json:"rate_pct"`
	SessionsAboveSquad int                `json:"sessions_above_squad"`
	RecordedSessions   int                `json:"recorded_sessions"`
	Players            []PlayerAttendance `json:"players"`
}

// computeAttendance compares the head count in session feedback with the current active squad
// (players not INACTIVE). The squad size is today's, not a historical roster, so the rate is not
// capped: sessions_above_squad counts feedback reporting more players than the registered squad,
// which usually means the squad list in the app is incomplete.
func computeAttendance(sessions []sessionRow, squadSize int, players []playerRef, counts []attendanceCount, recordedSessions int) Attendance {
	present := make([]float64, 0)
	rates := make([]float64, 0)
	aboveSquad := 0
	for _, session := range sessions {
		if session.Feedback == nil {
			continue
		}
		present = append(present, float64(session.Feedback.Attendance))
		if session.Feedback.Attendance > squadSize {
			aboveSquad++
		}
		if squadSize > 0 {
			rates = append(rates, float64(session.Feedback.Attendance)*100/float64(squadSize))
		}
	}
	result := Attendance{SquadSize: squadSize, AveragePresent: mean(present, 1), Rate: mean(rates, 1),
		SessionsAboveSquad: aboveSquad, RecordedSessions: recordedSessions, Players: make([]PlayerAttendance, 0, len(players))}
	if recordedSessions == 0 {
		return result
	}
	for _, player := range players {
		result.Players = append(result.Players, playerAttendance(player, counts))
	}
	return result
}

// Development focus -------------------------------------------------------------------

type blockRow struct {
	CurriculumID  string
	Start         time.Time
	End           time.Time
	Technical     string
	Tactical      string
	Physical      string
	Psychological string
	Social        string
}

type DomainShare struct {
	Domain      string   `json:"domain"`
	Label       string   `json:"label"`
	Blocks      int      `json:"blocks"`
	OverlapDays int      `json:"overlap_days"`
	Share       *float64 `json:"share_pct"`
	Examples    []string `json:"examples"`
}

// DevelopmentFocus weights each curriculum block's non-empty focus fields by the days the block
// overlaps the window, so a block that barely touches the range does not count as much as one
// that covers it.
type DevelopmentFocus struct {
	N         int           `json:"n"`
	Curricula int           `json:"curricula"`
	Domains   []DomainShare `json:"domains"`
}

var developmentDomains = []struct{ key, label string }{
	{"TECHNICAL", "Technical"}, {"TACTICAL", "Tactical"}, {"PHYSICAL", "Physical"},
	{"PSYCHOLOGICAL", "Psychological"}, {"SOCIAL", "Social"},
}

func computeDevelopment(blocks []blockRow, w Window) DevelopmentFocus {
	focus := DevelopmentFocus{Domains: make([]DomainShare, len(developmentDomains))}
	for index, domain := range developmentDomains {
		focus.Domains[index] = DomainShare{Domain: domain.key, Label: domain.label, Examples: []string{}}
	}
	from, _ := time.Parse(time.DateOnly, w.From)
	to, _ := time.Parse(time.DateOnly, w.To)
	curricula := map[string]bool{}
	totalDays := 0
	for _, block := range blocks {
		start, end := block.Start, block.End
		if start.Before(from) {
			start = from
		}
		if end.After(to) {
			end = to
		}
		if end.Before(start) {
			continue
		}
		overlap := daysBetween(start, end) + 1
		focus.N++
		curricula[block.CurriculumID] = true
		for index, text := range []string{block.Technical, block.Tactical, block.Physical, block.Psychological, block.Social} {
			text = strings.TrimSpace(text)
			if text == "" {
				continue
			}
			domain := &focus.Domains[index]
			domain.Blocks++
			domain.OverlapDays += overlap
			totalDays += overlap
			if len(domain.Examples) < 3 && !contains(domain.Examples, text) {
				domain.Examples = append(domain.Examples, text)
			}
		}
	}
	focus.Curricula = len(curricula)
	for index := range focus.Domains {
		if totalDays > 0 {
			focus.Domains[index].Share = round(float64(focus.Domains[index].OverlapDays)*100/float64(totalDays), 1)
		}
	}
	return focus
}

func contains(items []string, value string) bool {
	for _, item := range items {
		if strings.EqualFold(item, value) {
			return true
		}
	}
	return false
}

// Players ---------------------------------------------------------------------------

type statRow struct {
	PlayerID           string
	MatchID            string
	TeamID             string
	StartsAt           time.Time
	Opponent           string
	ScoreFor           int
	ScoreAgainst       int
	Started            bool
	Minutes            int
	Goals              int
	Assists            int
	Passes             *int
	PassesCompleted    *int
	ProgressivePasses  *int
	Shots              *int
	ShotsOnTarget      *int
	Dribbles           *int
	SuccessfulDribbles *int
	Duels              *int
	DuelsWon           *int
	Recoveries         *int
	Interceptions      *int
	Tackles            *int
	Turnovers          *int
}

type PlayerMatchSummary struct {
	MatchesRecorded int   `json:"matches_recorded"`
	Appearances     int   `json:"appearances"`
	Starts          int   `json:"starts"`
	Minutes         int   `json:"minutes"`
	Goals           int   `json:"goals"`
	Assists         int   `json:"assists"`
	PassCompletion  Rate  `json:"pass_completion"`
	Shots           Total `json:"shots"`
	ShotsOnTarget   Total `json:"shots_on_target"`
	DuelsWon        Rate  `json:"duels_won_pct"`
	Turnovers       Total `json:"turnovers"`
	Recoveries      Total `json:"recoveries"`
}

// summarizePlayer totals a player's rows. A row with zero minutes and no start is an unused
// substitute: recorded, but not an appearance.
func summarizePlayer(rows []statRow) PlayerMatchSummary {
	var summary PlayerMatchSummary
	passes, completed, passN := 0, 0, 0
	duels, won, duelN := 0, 0, 0
	var shots, onTarget, turnovers, recoveries []*int
	for _, row := range rows {
		summary.MatchesRecorded++
		if row.Minutes > 0 || row.Started {
			summary.Appearances++
		}
		if row.Started {
			summary.Starts++
		}
		summary.Minutes += row.Minutes
		summary.Goals += row.Goals
		summary.Assists += row.Assists
		if row.Passes != nil && row.PassesCompleted != nil && *row.Passes > 0 {
			passes += *row.Passes
			completed += *row.PassesCompleted
			passN++
		}
		if row.Duels != nil && row.DuelsWon != nil && *row.Duels > 0 {
			duels += *row.Duels
			won += *row.DuelsWon
			duelN++
		}
		shots = append(shots, row.Shots)
		onTarget = append(onTarget, row.ShotsOnTarget)
		turnovers = append(turnovers, row.Turnovers)
		recoveries = append(recoveries, row.Recoveries)
	}
	summary.PassCompletion = rate(completed, passes, passN)
	summary.DuelsWon = rate(won, duels, duelN)
	summary.Shots, summary.ShotsOnTarget = total(shots), total(onTarget)
	summary.Turnovers, summary.Recoveries = total(turnovers), total(recoveries)
	return summary
}
