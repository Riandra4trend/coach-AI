package analytics

import (
	"testing"
	"time"
)

func ip(v int) *int          { return &v }
func fp(v float64) *float64  { return &v }
func val(p *float64) float64 { return *p }
func day(d int) time.Time    { return time.Date(2026, 9, d, 9, 0, 0, 0, time.UTC) }
func isNull(p *float64) bool { return p == nil }
func intVal(p *int) (int, bool) {
	if p == nil {
		return 0, false
	}
	return *p, true
}

func TestResultAndRecord(t *testing.T) {
	if result(2, 1) != "W" || result(1, 1) != "D" || result(0, 3) != "L" || result(0, 0) != "D" {
		t.Fatal("result must be W/D/L from the team's perspective")
	}
	matches := []matchRow{
		{ScoreFor: 2, ScoreAgainst: 0},
		{ScoreFor: 1, ScoreAgainst: 1},
		{ScoreFor: 0, ScoreAgainst: 3},
		{ScoreFor: 3, ScoreAgainst: 2},
		{ScoreFor: 0, ScoreAgainst: 0},
	}
	r := computeRecord(matches)
	if r.Played != 5 || r.Won != 2 || r.Drawn != 2 || r.Lost != 1 {
		t.Fatalf("W/D/L wrong: %+v", r)
	}
	if r.GoalsFor != 6 || r.GoalsAgainst != 6 || r.GoalDifference != 0 || r.CleanSheets != 2 || r.Points != 8 {
		t.Fatalf("totals wrong: %+v", r)
	}
	if val(r.WinRate.Value) != 40 || r.WinRate.N != 5 || val(r.PointsPerMatch.Value) != 1.6 {
		t.Fatalf("rates wrong: %+v", r)
	}
	empty := computeRecord(nil)
	if empty.Played != 0 || empty.WinRate.Value != nil || empty.PointsPerMatch.Value != nil || empty.PointsPerMatch.N != 0 {
		t.Fatalf("no matches must give null rates, got %+v", empty)
	}
}

func TestPassCompletionHandlesMissingAndZeroPasses(t *testing.T) {
	if percentOf(ip(0), ip(0)) != nil {
		t.Fatal("zero passes attempted has no completion rate")
	}
	if percentOf(nil, ip(10)) != nil || percentOf(ip(5), nil) != nil {
		t.Fatal("missing passing data has no completion rate")
	}
	if got := val(percentOf(ip(2), ip(3))); got != 66.7 {
		t.Fatalf("2 of 3 = %v", got)
	}
	matches := []matchRow{
		{Passes: ip(0), PassesCompleted: ip(0)},     // excluded: nothing attempted
		{Passes: nil, PassesCompleted: nil},         // excluded: not recorded
		{Passes: ip(100), PassesCompleted: ip(80)},  // 80%
		{Passes: ip(300), PassesCompleted: ip(270)}, // 90%
	}
	avg := matchAverages(matches)["pass_completion"]
	// Pooled: 350 / 400 = 87.5%, not the mean of 80 and 90.
	if avg.N != 2 || val(avg.Value) != 87.5 {
		t.Fatalf("pooled pass completion: %+v", avg)
	}
	if none := matchAverages([]matchRow{{Passes: ip(0), PassesCompleted: ip(0)}})["pass_completion"]; none.Value != nil || none.N != 0 {
		t.Fatalf("only zero-pass matches must be null, got %+v", none)
	}
}

func TestAveragesSkipUnrecordedValues(t *testing.T) {
	matches := []matchRow{
		{ScoreFor: 1, Shots: ip(10), Possession: fp(55)},
		{ScoreFor: 3, Shots: nil, Possession: fp(45.5)},
		{ScoreFor: 2, Shots: ip(6)},
	}
	a := matchAverages(matches)
	if a["shots"].N != 2 || val(a["shots"].Value) != 8 {
		t.Fatalf("shots: %+v", a["shots"])
	}
	if a["possession"].N != 2 || val(a["possession"].Value) != 50.3 {
		t.Fatalf("possession: %+v", a["possession"])
	}
	if a["goals_for"].N != 3 || val(a["goals_for"].Value) != 2 {
		t.Fatalf("goals: %+v", a["goals_for"])
	}
	if a["xg"].Value != nil || a["xg"].N != 0 {
		t.Fatalf("xg never recorded must be null: %+v", a["xg"])
	}
}

func matchesWithGoals(goals ...int) []matchRow {
	rows := make([]matchRow, len(goals))
	for i, g := range goals {
		rows[i] = matchRow{ID: string(rune('a' + i)), StartsAt: day(1 + i), ScoreFor: g}
	}
	return rows
}

func TestTrendSplit(t *testing.T) {
	cases := []struct {
		n, k int
	}{{0, 0}, {1, 0}, {2, 1}, {3, 1}, {7, 3}, {10, 5}, {14, 5}}
	for _, tc := range cases {
		goals := make([]int, tc.n)
		previous, recent := splitTrend(matchesWithGoals(goals...))
		if len(previous) != tc.k || len(recent) != tc.k {
			t.Fatalf("n=%d: got %d vs %d, want %d each", tc.n, len(previous), len(recent), tc.k)
		}
	}
	// With 12 matches the last five are compared with the five before them; the oldest two are unused.
	matches := matchesWithGoals(9, 9, 0, 0, 0, 0, 0, 2, 2, 2, 2, 2)
	previous, recent := splitTrend(matches)
	if previous[0].ID != matches[2].ID || recent[0].ID != matches[7].ID || recent[4].ID != matches[11].ID {
		t.Fatal("trend groups must be the most recent five and the five before them")
	}
	trend := computeTrend(matches, time.UTC)
	if trend.Method != "last_k_vs_previous_k" || trend.K != 5 || trend.Recent.From != "2026-09-08" || trend.Previous.To != "2026-09-07" {
		t.Fatalf("trend spans: %+v %+v %+v", trend, trend.Recent, trend.Previous)
	}
	var goals TrendMetric
	for _, m := range trend.Metrics {
		if m.Key == "goals_for" {
			goals = m
		}
	}
	if val(goals.Recent.Value) != 2 || val(goals.Previous.Value) != 0 || val(goals.Change) != 2 || !goals.HigherIsBetter {
		t.Fatalf("goals trend: %+v", goals)
	}
	for _, m := range trend.Metrics {
		if m.Key == "xg" && (m.Change != nil || m.Recent.Value != nil) {
			t.Fatalf("unrecorded xg must have null trend: %+v", m)
		}
	}
	if single := computeTrend(matchesWithGoals(1), time.UTC); single.Method != "insufficient_data" || single.Recent != nil || len(single.Metrics) != 0 {
		t.Fatalf("one match cannot have a trend: %+v", single)
	}
}

func TestWeeklyLoadBucketsByISOWeekInOrganizationTimezone(t *testing.T) {
	jakarta := mustLocation(t, "Asia/Jakarta")
	w, err := parseWindow("2026-09-07", "2026-09-20", time.Date(2026, 9, 22, 0, 0, 0, 0, time.UTC), jakarta)
	if err != nil {
		t.Fatal(err)
	}
	sessions := []sessionRow{
		// Sunday 13 Sep 20:00 UTC = Monday 14 Sep 03:00 in Jakarta: week 38, not 37.
		{ID: "a", Status: "COMPLETED", Load: "HIGH", At: time.Date(2026, 9, 13, 20, 0, 0, 0, time.UTC),
			Feedback: &feedbackRow{Attendance: 14, ActualDuration: 90, RPE: 7}},
		{ID: "b", Status: "COMPLETED", Load: "MEDIUM", At: time.Date(2026, 9, 8, 10, 0, 0, 0, time.UTC),
			Feedback: &feedbackRow{Attendance: 16, ActualDuration: 60, RPE: 5}},
		{ID: "c", Status: "SCHEDULED", Load: "LOW", At: time.Date(2026, 9, 16, 10, 0, 0, 0, time.UTC)},
		{ID: "d", Status: "DRAFT", Load: "LOW", At: time.Date(2026, 9, 17, 10, 0, 0, 0, time.UTC)},
	}
	weeks := weeklyLoad(sessions, w, jakarta)
	if len(weeks) != 2 || weeks[0].Week != "2026-W37" || weeks[1].Week != "2026-W38" || weeks[1].WeekStart != "2026-09-14" {
		t.Fatalf("weeks: %+v", weeks)
	}
	if v, ok := intVal(weeks[0].SRPELoad); !ok || v != 300 || weeks[0].FeedbackSessions != 1 {
		t.Fatalf("week 37 load: %+v", weeks[0])
	}
	if v, ok := intVal(weeks[1].SRPELoad); !ok || v != 630 || *weeks[1].Minutes != 90 || val(weeks[1].AverageRPE.Value) != 7 {
		t.Fatalf("week 38 load: %+v", weeks[1])
	}
	if weeks[1].ProgrammeSessions != 2 {
		t.Fatalf("week 38 programme sessions (feedback + scheduled, not draft): %+v", weeks[1])
	}
	avg := weeklyLoadAverage(weeks)
	if avg.N != 2 || val(avg.Value) != 465 {
		t.Fatalf("weekly average: %+v", avg)
	}
	// A week without feedback is null, and it does not pull the average towards zero.
	w2, _ := parseWindow("2026-09-07", "2026-09-27", time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC), jakarta)
	weeks = weeklyLoad(sessions, w2, jakarta)
	if len(weeks) != 3 || weeks[2].SRPELoad != nil || weeks[2].Minutes != nil || weeks[2].AverageRPE.Value != nil {
		t.Fatalf("empty week must be null: %+v", weeks[2])
	}
	if avg := weeklyLoadAverage(weeks); avg.N != 2 || val(avg.Value) != 465 {
		t.Fatalf("average must ignore unrecorded weeks: %+v", avg)
	}
}

func TestLoadDistributionCountsProgrammeSessionsOnly(t *testing.T) {
	d := loadDistribution([]sessionRow{
		{Status: "COMPLETED", Load: "HIGH", Duration: 90},
		{Status: "SCHEDULED", Load: "HIGH", Duration: 75},
		{Status: "APPROVED", Load: "RECOVERY", Duration: 45},
		{Status: "DRAFT", Load: "LOW", Duration: 60},
		{Status: "CANCELLED", Load: "LOW", Duration: 60},
	})
	if d.N != 3 {
		t.Fatalf("n: %+v", d)
	}
	byLoad := map[string]LoadShare{}
	for _, item := range d.Items {
		byLoad[item.Load] = item
	}
	if byLoad["HIGH"].Sessions != 2 || byLoad["HIGH"].Minutes != 165 || val(byLoad["HIGH"].Share) != 66.7 {
		t.Fatalf("HIGH: %+v", byLoad["HIGH"])
	}
	if byLoad["LOW"].Sessions != 0 || val(byLoad["LOW"].Share) != 0 {
		t.Fatalf("LOW: %+v", byLoad["LOW"])
	}
	if empty := loadDistribution(nil); empty.N != 0 || empty.Items[0].Share != nil {
		t.Fatalf("no sessions must give null shares: %+v", empty)
	}
}

func TestBalanceSharesSumToHundredAndRecentCounts(t *testing.T) {
	sessions := []sessionRow{
		{ID: "1", Status: "COMPLETED", Title: "Build-up", At: day(1)},
		{ID: "2", Status: "COMPLETED", Title: "Build-up and finishing", At: day(2)},
		{ID: "3", Status: "SCHEDULED", Title: "Tuesday session", At: day(3)},
		{ID: "4", Status: "APPROVED", Title: "Rondo", At: day(4)},
		{ID: "5", Status: "DRAFT", Title: "Finishing", At: day(5)},
	}
	b := computeBalance(sessions, time.UTC)
	if b.Method != "keyword" || b.N != 4 || b.Classified != 3 || b.Unclassified != 1 {
		t.Fatalf("balance counts: %+v", b)
	}
	sum := 0.0
	shares := map[string]ThemeShare{}
	for _, theme := range b.Themes {
		shares[theme.Theme] = theme
		if theme.Share != nil {
			sum += *theme.Share
		}
	}
	if sum < 99.9 || sum > 100.1 {
		t.Fatalf("shares must sum to 100, got %v", sum)
	}
	if shares["BUILD_UP"].Sessions != 3 || shares["BUILD_UP"].WeightedSessions != 2.5 || val(shares["BUILD_UP"].Share) != 83.3 {
		t.Fatalf("build-up: %+v", shares["BUILD_UP"])
	}
	if shares["FINISHING"].Sessions != 1 || val(shares["FINISHING"].Share) != 16.7 {
		t.Fatalf("finishing (draft excluded): %+v", shares["FINISHING"])
	}
	if len(b.Recent) != 4 || b.Recent[0].TrainingID != "4" || b.RecentCounts["BUILD_UP"] != 3 || b.RecentCounts["FINISHING"] != 1 {
		t.Fatalf("recent sessions newest first: %+v %+v", b.Recent, b.RecentCounts)
	}
	if empty := computeBalance(nil, time.UTC); empty.N != 0 || empty.Themes[0].Share != nil || len(empty.Recent) != 0 {
		t.Fatalf("no sessions: %+v", empty)
	}
}

func TestAttendance(t *testing.T) {
	players := []playerRef{{ID: "p1", FirstName: "Dimas"}, {ID: "p2", FirstName: "Budi"}, {ID: "p3", FirstName: "Rizky"}}
	counts := []attendanceCount{
		{PlayerID: "p1", Status: "PRESENT", Count: 3}, {PlayerID: "p1", Status: "LATE", Count: 1},
		{PlayerID: "p2", Status: "PRESENT", Count: 2}, {PlayerID: "p2", Status: "EXCUSED", Count: 1}, {PlayerID: "p2", Status: "ABSENT", Count: 1},
	}
	sessions := []sessionRow{
		{Feedback: &feedbackRow{Attendance: 16}}, {Feedback: &feedbackRow{Attendance: 14}}, {},
	}
	a := computeAttendance(sessions, 20, players, counts, 4)
	if a.SquadSize != 20 || a.AveragePresent.N != 2 || val(a.AveragePresent.Value) != 15 || val(a.Rate.Value) != 75 || a.SessionsAboveSquad != 0 {
		t.Fatalf("squad attendance: %+v", a)
	}
	if len(a.Players) != 3 {
		t.Fatalf("players: %+v", a.Players)
	}
	if p := a.Players[0]; p.Recorded != 4 || p.Present != 3 || p.Late != 1 || val(p.Rate.Value) != 100 {
		t.Fatalf("late counts as attended: %+v", p)
	}
	if p := a.Players[1]; p.Recorded != 4 || p.Excused != 1 || val(p.Rate.Value) != 50 {
		t.Fatalf("excused is reported but not attended: %+v", p)
	}
	if p := a.Players[2]; p.Recorded != 0 || p.Rate.Value != nil {
		t.Fatalf("no records must be null: %+v", p)
	}
	// No per-player records at all: the list is empty rather than a table of nulls.
	if none := computeAttendance(sessions, 0, players, nil, 0); len(none.Players) != 0 || none.Rate.Value != nil || none.AveragePresent.N != 2 {
		t.Fatalf("no squad or player records: %+v", none)
	}
	// More players present than the registered squad is reported, not hidden by a cap.
	if over := computeAttendance(sessions, 15, players, counts, 4); over.SessionsAboveSquad != 1 || val(over.Rate.Value) != 100 {
		t.Fatalf("above squad: %+v", over)
	}
}

func TestDevelopmentFocusWeightsByOverlap(t *testing.T) {
	w, _ := parseWindow("2026-09-01", "2026-09-30", time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.UTC)
	date := func(s string) time.Time { v, _ := time.Parse(time.DateOnly, s); return v }
	blocks := []blockRow{
		// 20 days inside the window (Sep 11-30), technical + tactical.
		{CurriculumID: "c1", Start: date("2026-09-11"), End: date("2026-10-20"), Technical: "Receiving on the half turn", Tactical: "Width in build-up"},
		// 10 days inside (Sep 1-10), physical only.
		{CurriculumID: "c1", Start: date("2026-08-01"), End: date("2026-09-10"), Physical: "Aerobic base", Social: "  "},
		// Outside the window.
		{CurriculumID: "c2", Start: date("2026-10-05"), End: date("2026-10-30"), Psychological: "Resilience"},
	}
	f := computeDevelopment(blocks, w)
	if f.N != 2 || f.Curricula != 1 {
		t.Fatalf("counts: %+v", f)
	}
	shares := map[string]DomainShare{}
	for _, d := range f.Domains {
		shares[d.Domain] = d
	}
	if shares["TECHNICAL"].OverlapDays != 20 || val(shares["TECHNICAL"].Share) != 40 || shares["TECHNICAL"].Examples[0] != "Receiving on the half turn" {
		t.Fatalf("technical: %+v", shares["TECHNICAL"])
	}
	if val(shares["PHYSICAL"].Share) != 20 || shares["SOCIAL"].Blocks != 0 || val(shares["SOCIAL"].Share) != 0 {
		t.Fatalf("physical/social: %+v %+v", shares["PHYSICAL"], shares["SOCIAL"])
	}
	if empty := computeDevelopment(nil, w); empty.N != 0 || !isNull(empty.Domains[0].Share) {
		t.Fatalf("no blocks: %+v", empty)
	}
}

func TestSummarizePlayer(t *testing.T) {
	rows := []statRow{
		{Started: true, Minutes: 70, Goals: 1, Assists: 0, Passes: ip(30), PassesCompleted: ip(24), Shots: ip(3), ShotsOnTarget: ip(2), Duels: ip(10), DuelsWon: ip(6), Turnovers: ip(4)},
		{Started: false, Minutes: 20, Goals: 0, Assists: 1, Passes: ip(0), PassesCompleted: ip(0), Shots: nil, Duels: ip(0), DuelsWon: ip(0), Recoveries: ip(3)},
		{Started: false, Minutes: 0}, // unused substitute
	}
	s := summarizePlayer(rows)
	if s.MatchesRecorded != 3 || s.Appearances != 2 || s.Starts != 1 || s.Minutes != 90 || s.Goals != 1 || s.Assists != 1 {
		t.Fatalf("counts: %+v", s)
	}
	if s.PassCompletion.N != 1 || val(s.PassCompletion.Value) != 80 || s.PassCompletion.Denominator != 30 {
		t.Fatalf("pass completion ignores zero-pass rows: %+v", s.PassCompletion)
	}
	if s.DuelsWon.N != 1 || val(s.DuelsWon.Value) != 60 {
		t.Fatalf("duels: %+v", s.DuelsWon)
	}
	if v, ok := intVal(s.Shots.Value); !ok || v != 3 || s.Shots.N != 1 {
		t.Fatalf("shots: %+v", s.Shots)
	}
	if v, ok := intVal(s.Recoveries.Value); !ok || v != 3 || s.Recoveries.N != 1 {
		t.Fatalf("recoveries: %+v", s.Recoveries)
	}
	empty := summarizePlayer(nil)
	if empty.PassCompletion.Value != nil || empty.Shots.Value != nil || empty.Turnovers.N != 0 {
		t.Fatalf("no rows must be null: %+v", empty)
	}
}

func TestTopObjectivesGroupsIgnoringCase(t *testing.T) {
	items := topObjectives([]sessionRow{
		{Status: "COMPLETED", Objective: "Play through the press", At: day(1)},
		{Status: "COMPLETED", Objective: "play  through the PRESS ", At: day(3)},
		{Status: "APPROVED", Objective: "Finishing", At: day(2)},
		{Status: "DRAFT", Objective: "Finishing", At: day(4)},
	}, 8)
	if len(items) != 2 || items[0].Sessions != 2 || items[0].Objective != "play  through the PRESS" || items[1].Sessions != 1 {
		t.Fatalf("objectives: %+v", items)
	}
}

func TestComputeTeamCountsTrainingStates(t *testing.T) {
	w, _ := parseWindow("2026-09-01", "2026-09-30", time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.UTC)
	d := teamData{
		team: teamInfo{ID: "t", location: time.UTC}, window: w, now: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		sessions: []sessionRow{
			{ID: "1", Status: "COMPLETED", Load: "HIGH", At: day(2), Feedback: &feedbackRow{Attendance: 2, ActualDuration: 80, RPE: 6, ObjectiveAchieved: true}},
			{ID: "2", Status: "SCHEDULED", Load: "MEDIUM", At: day(9), EventEnded: true},
			{ID: "3", Status: "DRAFT", Load: "LOW", At: day(10)},
			{ID: "4", Status: "COMPLETED", Load: "LOW", At: day(12), Feedback: &feedbackRow{Attendance: 1, ActualDuration: 60, RPE: 4}},
		},
		players: []playerRef{{ID: "a", Status: "AVAILABLE"}, {ID: "b", Status: "INJURED"}, {ID: "c", Status: "INACTIVE"}},
	}
	out := computeTeam(d)
	tr := out.Training
	if tr.Sessions != 4 || tr.ProgrammeSessions != 3 || tr.DeliveredSessions != 2 || tr.FeedbackSessions != 2 || tr.FeedbackMissing != 1 {
		t.Fatalf("training counts: %+v", tr)
	}
	if tr.ByStatus["DRAFT"] != 1 || tr.ByStatus["COMPLETED"] != 2 || tr.ByStatus["ARCHIVED"] != 0 {
		t.Fatalf("by status: %+v", tr.ByStatus)
	}
	if val(tr.ObjectiveAchieved.Value) != 50 || val(tr.AverageRPE.Value) != 5 {
		t.Fatalf("feedback rates: %+v %+v", tr.ObjectiveAchieved, tr.AverageRPE)
	}
	if tr.Attendance.SquadSize != 2 || val(tr.Attendance.Rate.Value) != 75 || val(tr.Attendance.AveragePresent.Value) != 1.5 {
		t.Fatalf("squad excludes inactive players: %+v", tr.Attendance)
	}
	if out.Record.Played != 0 || out.Trend.Method != "insufficient_data" || len(out.Matches) != 0 {
		t.Fatalf("no matches: %+v", out.Record)
	}
	for key, avg := range out.Averages {
		if avg.Value != nil || avg.N != 0 {
			t.Fatalf("average %s must be null without matches: %+v", key, avg)
		}
	}
}
