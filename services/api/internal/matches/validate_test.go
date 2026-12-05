package matches

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/messages"
)

func intp(v int) *int           { return &v }
func floatp(v float64) *float64 { return &v }

var testNow = time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)

func played() matchFields {
	return matchFields{Opponent: "Persib U12", StartsAt: "2026-09-19T08:00:00+07:00", Status: "COMPLETED",
		ScoreFor: intp(2), ScoreAgainst: intp(1)}
}

func expectStatus(t *testing.T, err error, status int, fragment string) {
	t.Helper()
	api, ok := apperr.As(err)
	if !ok {
		t.Fatalf("expected an API error with status %d, got %v", status, err)
	}
	if api.Status() != status || !strings.Contains(api.Message, fragment) {
		t.Fatalf("expected %d containing %q, got %d %q", status, fragment, api.Status(), api.Message)
	}
}

func TestMatchFieldsDefaultsAndRounding(t *testing.T) {
	in := played()
	in.Status, in.ScoreFor, in.ScoreAgainst = "", nil, nil
	in.Possession, in.XG = floatp(55.26), floatp(1.234)
	in.Venue = "home"
	start, err := in.clean(testNow)
	if err != nil {
		t.Fatal(err)
	}
	if in.MatchType != "LEAGUE" || in.Status != "SCHEDULED" || in.Venue != "HOME" {
		t.Fatalf("defaults not applied: %+v", in)
	}
	if *in.Possession != 55.3 || *in.XG != 1.23 {
		t.Fatalf("rounding: possession %v xg %v", *in.Possession, *in.XG)
	}
	if !start.Equal(time.Date(2026, 9, 19, 1, 0, 0, 0, time.UTC)) {
		t.Fatalf("kick-off parsed as %v", start)
	}
}

func TestMatchFieldsRules(t *testing.T) {
	cases := []struct {
		name     string
		edit     func(*matchFields)
		fragment string
	}{
		{"opponent required", func(m *matchFields) { m.Opponent = "  " }, "Opponent"},
		{"completed needs both scores", func(m *matchFields) { m.ScoreAgainst = nil }, "both scores"},
		{"scheduled has no score", func(m *matchFields) { m.Status = "SCHEDULED" }, "COMPLETED"},
		{"postponed has no score", func(m *matchFields) { m.Status = "POSTPONED" }, "COMPLETED"},
		{"completed not in the future", func(m *matchFields) { m.StartsAt = "2026-09-25T08:00:00Z" }, "before its kick-off"},
		{"unknown status", func(m *matchFields) { m.Status = "LIVE" }, "Status"},
		{"unknown match type", func(m *matchFields) { m.MatchType = "LEAGUE_CUP" }, "Match type"},
		{"unknown venue", func(m *matchFields) { m.Venue = "ROAD" }, "Venue"},
		{"kick-off needs offset", func(m *matchFields) { m.StartsAt = "2026-09-19 08:00" }, "RFC 3339"},
		{"possession over 100", func(m *matchFields) { m.Possession = floatp(100.5) }, "Possession"},
		{"negative xg", func(m *matchFields) { m.XG = floatp(-0.1) }, "xg"},
		{"negative shots", func(m *matchFields) { m.Shots = intp(-1) }, "Shots"},
		{"on target exceeds shots", func(m *matchFields) { m.Shots, m.ShotsOnTarget = intp(3), intp(4) }, "cannot exceed shots"},
		{"completed passes need attempts", func(m *matchFields) { m.PassesCompleted = intp(100) }, "Record passes"},
		{"completed passes exceed attempts", func(m *matchFields) { m.Passes, m.PassesCompleted = intp(100), intp(101) }, "cannot exceed passes"},
		{"score out of range", func(m *matchFields) { m.ScoreFor = intp(100) }, "Scores"},
		{"video must be https", func(m *matchFields) { m.VideoURL = "http://video.example.com/match" }, "https://"},
		{"video must be a URL", func(m *matchFields) { m.VideoURL = "https://" }, "https://"},
		{"ppda range", func(m *matchFields) { m.PressingMetrics.PPDA = floatp(-2) }, "PPDA"},
		{"pressing counts non-negative", func(m *matchFields) { m.PressingMetrics.HighRegains = intp(-1) }, "High regains"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := played()
			c.edit(&in)
			_, err := in.clean(testNow)
			expectStatus(t, err, 400, c.fragment)
		})
	}
	ok := played()
	ok.VideoURL = "https://video.example.com/match/12"
	ok.Shots, ok.ShotsOnTarget, ok.Passes, ok.PassesCompleted = intp(9), intp(4), intp(300), intp(240)
	if _, err := ok.clean(testNow); err != nil {
		t.Fatalf("a valid result was rejected: %v", err)
	}
	cancelled := played()
	cancelled.Status = "CANCELLED"
	if _, err := cancelled.clean(testNow); err != nil {
		t.Fatalf("an abandoned match may keep its score: %v", err)
	}
}

func TestResultDerivation(t *testing.T) {
	cases := []struct {
		status   string
		for_, ag *int
		want     string
	}{
		{"COMPLETED", intp(2), intp(1), "WIN"}, {"COMPLETED", intp(1), intp(1), "DRAW"},
		{"COMPLETED", intp(0), intp(3), "LOSS"}, {"CANCELLED", intp(2), intp(0), ""}, {"COMPLETED", nil, intp(1), ""},
	}
	for _, c := range cases {
		got := result(c.status, c.for_, c.ag)
		if (got == nil && c.want != "") || (got != nil && *got != c.want) {
			t.Fatalf("%s %v-%v: got %v want %q", c.status, c.for_, c.ag, got, c.want)
		}
	}
}

func TestDecodePatchMergeSemantics(t *testing.T) {
	current := Match{Opponent: "Persija", MatchType: "CUP", Venue: "AWAY", Status: "COMPLETED", StartsAt: testNow.Add(-24 * time.Hour),
		ScoreFor: intp(1), ScoreAgainst: intp(0), Shots: intp(8), ShotsOnTarget: intp(3), Notes: "kept",
		PressingMetrics: Pressing{HighRegains: intp(4), PPDA: floatp(9.5)}}
	in, err := decodePatch([]byte(`{"version":3,"shots_on_target":null,"notes":"new","pressing_metrics":{"ppda":null}}`), current)
	if err != nil {
		t.Fatal(err)
	}
	if in.Version != 3 || in.Opponent != "Persija" || in.MatchType != "CUP" || in.Venue != "AWAY" {
		t.Fatalf("absent keys must keep their values: %+v", in)
	}
	if in.ShotsOnTarget != nil || *in.Shots != 8 || in.Notes != "new" {
		t.Fatalf("null must clear and values must replace: %+v", in)
	}
	if in.PressingMetrics.PPDA != nil || in.PressingMetrics.HighRegains == nil || *in.PressingMetrics.HighRegains != 4 {
		t.Fatalf("pressing metrics merge: %+v", in.PressingMetrics)
	}
	if *current.ShotsOnTarget != 3 {
		t.Fatal("decoding a patch must not mutate the stored match")
	}
	if _, err := in.clean(testNow); err != nil {
		t.Fatalf("merged match should validate: %v", err)
	}
	_, err = decodePatch([]byte(`{"version":3,"team_id":"b3c5e0e6-6a53-4a8c-9f55-4a0d4b7a9f10"}`), current)
	expectStatus(t, err, 400, "unknown field")
}

func TestParseBoundUsesAcademyDates(t *testing.T) {
	jakarta, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	from, err := parseBound("2026-09-01", jakarta, false)
	if err != nil || !from.Equal(time.Date(2026, 8, 31, 17, 0, 0, 0, time.UTC)) {
		t.Fatalf("from: %v %v", from, err)
	}
	to, err := parseBound("2026-09-30", jakarta, true)
	if err != nil || !to.Equal(time.Date(2026, 9, 30, 17, 0, 0, 0, time.UTC)) {
		t.Fatalf("an upper date bound includes the whole day: %v %v", to, err)
	}
	instant, err := parseBound("2026-09-01T10:00:00Z", jakarta, true)
	if err != nil || !instant.Equal(time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("instant: %v %v", instant, err)
	}
	if none, err := parseBound(" ", jakarta, false); none != nil || err != nil {
		t.Fatal("an empty bound is no bound")
	}
	_, err = parseBound("01/09/2026", jakarta, false)
	expectStatus(t, err, 400, "YYYY-MM-DD")
}

func line(player string, minutes int) statInput {
	return statInput{PlayerID: player, Minutes: intp(minutes)}
}

func TestValidateSheet(t *testing.T) {
	a, b := "0b3a8c1e-5f7d-4e44-9a55-000000000001", "0b3a8c1e-5f7d-4e44-9a55-000000000002"
	sheet := sheetInput{StatsVersion: intp(0), Items: []statInput{line(a, 90), line(b, 30)}}
	if err := validateSheet(&sheet); err != nil {
		t.Fatal(err)
	}
	if *sheet.Items[0].Goals != 0 || *sheet.Items[1].Assists != 0 {
		t.Fatal("goals and assists default to zero")
	}
	cases := []struct {
		name     string
		sheet    sheetInput
		fragment string
	}{
		{"version required", sheetInput{Items: []statInput{line(a, 90)}}, "stats_version"},
		{"items required", sheetInput{StatsVersion: intp(1)}, "Include items"},
		{"duplicate player", sheetInput{StatsVersion: intp(1), Items: []statInput{line(a, 90), line(a, 10)}}, "Line 2: this player"},
		{"minutes range", sheetInput{StatsVersion: intp(1), Items: []statInput{line(a, 151)}}, "Line 1: minutes"},
		{"minutes required", sheetInput{StatsVersion: intp(1), Items: []statInput{{PlayerID: a}}}, "minutes"},
		{"bad player id", sheetInput{StatsVersion: intp(1), Items: []statInput{line("nope", 90)}}, "player_id"},
		{"dribbles", sheetInput{StatsVersion: intp(1), Items: []statInput{{PlayerID: a, Minutes: intp(60), Dribbles: intp(2), SuccessfulDribbles: intp(3)}}}, "Line 1: Successful dribbles cannot exceed dribbles"},
		{"duels need attempts", sheetInput{StatsVersion: intp(1), Items: []statInput{{PlayerID: a, Minutes: intp(60), DuelsWon: intp(3)}}}, "Record duels"},
		{"negative turnovers", sheetInput{StatsVersion: intp(1), Items: []statInput{{PlayerID: a, Minutes: intp(60), Turnovers: intp(-1)}}}, "turnovers"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			expectStatus(t, validateSheet(&c.sheet), 400, c.fragment)
		})
	}
	starters := sheetInput{StatsVersion: intp(0)}
	for i := 0; i < 12; i++ {
		starters.Items = append(starters.Items, statInput{PlayerID: fmt.Sprintf("0b3a8c1e-5f7d-4e44-9a55-%012d", i+1), Minutes: intp(90), Started: true})
	}
	expectStatus(t, validateSheet(&starters), 400, "11 players")
}

func TestEventInput(t *testing.T) {
	valid := eventInput{Minute: intp(34), Period: "first_half", EventType: "turnover", Zone: "mid_centre", Note: "  lost under back pressure "}
	if err := valid.clean(); err != nil {
		t.Fatal(err)
	}
	if valid.EventType != "TURNOVER" || valid.Zone != "MID_CENTRE" || valid.Period != "FIRST_HALF" || valid.Note != "lost under back pressure" {
		t.Fatalf("event not normalised: %+v", valid)
	}
	cases := []struct {
		in       eventInput
		fragment string
	}{
		{eventInput{EventType: "GOAL"}, "Minute"},
		{eventInput{Minute: intp(151), EventType: "GOAL"}, "Minute"},
		{eventInput{Minute: intp(10), EventType: "OFFSIDE"}, "Event type"},
		{eventInput{Minute: intp(10), EventType: "GOAL", Zone: "BOX"}, "Zone"},
		{eventInput{Minute: intp(10), EventType: "GOAL", Period: "THIRD_HALF"}, "Period"},
		{eventInput{Minute: intp(10), EventType: "GOAL", PlayerID: "12"}, "player_id"},
		{eventInput{Minute: intp(10), EventType: "NOTE", Note: strings.Repeat("x", 281)}, "280"},
	}
	for _, c := range cases {
		expectStatus(t, c.in.clean(), 400, c.fragment)
	}
}

func TestSummariseTags(t *testing.T) {
	summary := summariseTags([]tagged{
		{"TURNOVER", "MID_CENTRE"}, {"TURNOVER", "MID_CENTRE"}, {"TURNOVER", "DEF_LEFT"}, {"RECOVERY", "ATT_RIGHT"},
		{"TURNOVER", ""}, {"LEGACY_TYPE", ""},
	})
	if summary.Total != 6 || summary.Unzoned != 2 {
		t.Fatalf("totals: %+v", summary)
	}
	if summary.ByType[0] != (typeCount{"TURNOVER", 4}) || summary.ByType[1] != (typeCount{"RECOVERY", 1}) || summary.ByType[2] != (typeCount{"LEGACY_TYPE", 1}) {
		t.Fatalf("by type follows the vocabulary, legacy values last: %+v", summary.ByType)
	}
	if summary.Cells[0] != (cellCount{"TURNOVER", "MID_CENTRE", 2}) {
		t.Fatalf("cells sorted by count: %+v", summary.Cells)
	}
	if summary.ByZone[0] != (zoneCount{"DEF_LEFT", 1}) || len(summary.ByZone) != 3 {
		t.Fatalf("zones in grid order: %+v", summary.ByZone)
	}
	empty := summariseTags(nil)
	if empty.ByType == nil || empty.Cells == nil || empty.ByZone == nil {
		t.Fatal("empty summaries serialise as arrays, not null")
	}
}

func TestObservationInput(t *testing.T) {
	in := observationInput{TeamID: "0b3a8c1e-5f7d-4e44-9a55-000000000001", Category: "tactical",
		Observation: "Midfielders rarely scan before receiving.", Tags: []string{"Build up", "build_up", " Scanning ", "--", "Penerimaan bola"}}
	if err := in.clean(); err != nil {
		t.Fatal(err)
	}
	if in.Category != "TACTICAL" || in.Severity != "NORMAL" {
		t.Fatalf("normalisation: %+v", in)
	}
	if strings.Join(in.Tags, ",") != "build_up,scanning,penerimaan_bola" {
		t.Fatalf("tags: %v", in.Tags)
	}
	bad := []observationInput{
		{TeamID: "x", Category: "TACTICAL", Observation: "abc"},
		{TeamID: in.TeamID, Category: "BUILD_UP", Observation: "abc"},
		{TeamID: in.TeamID, Category: "TACTICAL", Observation: "ab"},
		{TeamID: in.TeamID, Category: "TACTICAL", Observation: "abc", Severity: "URGENT"},
		{TeamID: in.TeamID, Category: "TACTICAL", Observation: "abc", MatchID: "not-an-id"},
		{TeamID: in.TeamID, Category: "TACTICAL", Observation: "abc", Tags: strings.Split("a,b,c,d,e,f,g,h,i,j,k,l,m", ",")},
	}
	for index, item := range bad {
		if err := item.clean(); err == nil {
			t.Fatalf("case %d should be rejected", index)
		}
	}
}

func TestCanDeleteObservation(t *testing.T) {
	org, user := "0b3a8c1e-5f7d-4e44-9a55-000000000001", "0b3a8c1e-5f7d-4e44-9a55-000000000002"
	principal := func(role string) auth.Principal { return auth.Principal{UserID: user, OrganizationID: org, Role: role} }
	if !canDeleteObservation(principal("HEAD_COACH"), "someone-else") {
		t.Fatal("team:write may remove any observation")
	}
	if !canDeleteObservation(principal("ASSISTANT_COACH"), user) || canDeleteObservation(principal("ASSISTANT_COACH"), "someone-else") {
		t.Fatal("an assistant coach may remove only their own observations")
	}
	if canDeleteObservation(principal("PARENT"), user) || canDeleteObservation(principal("TEAM_MANAGER"), user) {
		t.Fatal("roles without match:write or team:write cannot delete")
	}
}

func TestValidateReview(t *testing.T) {
	offered := map[string]bool{"src-1": true}
	content := ReviewContent{
		Summary:   "  Controlled possession but lost the ball centrally. ",
		Strengths: []string{"Pass completion of 80%", " "},
		Patterns: []Pattern{{Finding: "Losses in central midfield", Evidence: []string{"TURNOVER in MID_CENTRE: 7", ""},
			Confidence: "medium"}},
		RecommendedTrainingFocus: []Focus{{Objective: "Receiving under pressure", Why: "Turnovers centrally"}},
		SourceIDs:                []string{"src-1", "invented", "src-1"},
	}
	if err := validateReview(&content, false, offered); err != nil {
		t.Fatal(err)
	}
	if content.Summary != "Controlled possession but lost the ball centrally." || len(content.Strengths) != 1 {
		t.Fatalf("lists and text are trimmed: %+v", content)
	}
	if content.Patterns[0].Confidence != "MEDIUM" || len(content.Patterns[0].Evidence) != 1 {
		t.Fatalf("pattern normalised: %+v", content.Patterns[0])
	}
	if strings.Join(content.SourceIDs, ",") != "src-1" {
		t.Fatalf("only offered, distinct source ids survive: %v", content.SourceIDs)
	}
	if content.DevelopmentAreas == nil || content.DataGaps == nil {
		t.Fatal("empty lists serialise as arrays")
	}

	sparse := content
	sparse.Patterns = []Pattern{{Finding: "x", Evidence: []string{"score 1-0"}, Confidence: "LOW"}}
	if err := validateReview(&sparse, true, offered); err != nil || len(sparse.Patterns) != 0 {
		t.Fatalf("a sparse record keeps no patterns: %v %+v", err, sparse.Patterns)
	}
	// Patterns are discarded for a sparse record, so a malformed one must not fail the review.
	sparse.Patterns = []Pattern{{Finding: "Solid defence", Confidence: "LOW"}}
	if err := validateReview(&sparse, true, offered); err != nil || sparse.Patterns == nil || len(sparse.Patterns) != 0 {
		t.Fatalf("a discarded pattern cannot reject a sparse review: %v %+v", err, sparse.Patterns)
	}

	rejected := []ReviewContent{
		{Summary: " "},
		{Summary: "ok", Patterns: []Pattern{{Finding: "Losses", Evidence: []string{" "}, Confidence: "LOW"}}},
		{Summary: "ok", Patterns: []Pattern{{Finding: "Losses", Evidence: []string{"turnovers: 20"}, Confidence: "CERTAIN"}}},
		{Summary: "ok", Patterns: []Pattern{{Evidence: []string{"turnovers: 20"}, Confidence: "LOW"}}},
		{Summary: "ok", RecommendedTrainingFocus: []Focus{{Objective: "Pressing"}}},
	}
	for index, item := range rejected {
		if err := validateReview(&item, false, offered); err == nil {
			t.Fatalf("case %d should be rejected", index)
		}
	}
}

func TestMergeGapsAndFriendly(t *testing.T) {
	merged := mergeGaps([]string{"No events.", "No sheet."}, []string{"no events.", "Video missing.", ""})
	if strings.Join(merged, "|") != "No events.|No sheet.|Video missing." {
		t.Fatalf("merge keeps computed gaps first and drops duplicates: %v", merged)
	}
	timedOut := apperr.Wrap(apperr.KindUpstream, messages.ModelTimeout, errors.New("context deadline exceeded"))
	if got := apperr.From(reviewFailure(fmt.Errorf("round 1: %w", timedOut))); got.Message != messages.ModelTimeout || got.Status() != 502 {
		t.Fatalf("the assistant's own sentence is kept: %q %d", got.Message, got.Status())
	}
	if got := apperr.From(reviewFailure(errors.New("pq: connection reset"))); got.Message != messages.ReviewFailed ||
		strings.Contains(got.Message, "reset") {
		t.Fatalf("raw causes are not shown to coaches: %q", got.Message)
	}
}

func TestKnowledgeQueryFollowsTheProblem(t *testing.T) {
	data := reviewData{
		match: Match{ID: "m"},
		events: []Event{
			{EventType: "TURNOVER", Zone: "MID_CENTRE"}, {EventType: "TURNOVER", Zone: "MID_CENTRE"},
			{EventType: "RECOVERY", Zone: "ATT_LEFT"}, {EventType: "RECOVERY", Zone: "ATT_LEFT"}, {EventType: "RECOVERY", Zone: "ATT_LEFT"},
		},
		matchObservations: []Observation{{Tags: []string{"scanning", "build_up"}}},
		teamObservations:  []Observation{{Tags: []string{"scanning"}}},
	}
	query := knowledgeQuery(data, "")
	if !strings.Contains(query, "reducing turnovers in central midfield") || !strings.Contains(query, "scanning build up") {
		t.Fatalf("query should target the most frequent problem and the coach's tags: %q", query)
	}
	if fallback := knowledgeQuery(reviewData{match: Match{ID: "m"}}, ""); fallback == "" {
		t.Fatal("a query is always produced")
	}
	if withQuestion := knowledgeQuery(data, "Kenapa kita sering kehilangan bola?"); !strings.HasPrefix(withQuestion, "Kenapa kita") {
		t.Fatalf("the coach's question leads the search: %q", withQuestion)
	}
}

func TestReviewSchemaAndPrompt(t *testing.T) {
	schema := reviewSchema()
	for _, field := range []string{"summary", "strengths", "patterns", "development_areas", "recommended_training_focus", "data_gaps", "source_ids"} {
		if schema.Properties[field] == nil {
			t.Fatalf("schema lacks %s", field)
		}
	}
	data := reviewData{location: time.UTC, match: Match{ID: "m", Opponent: "Persib", Status: "COMPLETED", StartsAt: testNow,
		ScoreFor: intp(0), ScoreAgainst: intp(0), Result: result("COMPLETED", intp(0), intp(0))}}
	gaps := dataGaps(data)
	if len(gaps) != 6 || !data.sparse() {
		t.Fatalf("a result-only record reports every gap and is sparse: %v", gaps)
	}
	if texts := gapTexts(gaps, "id"); !strings.HasPrefix(texts[0], "Statistik tim") {
		t.Fatalf("gaps are localised: %v", texts)
	}
	raw, err := data.matchData(gapTexts(gaps, "en"))
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	match := decoded["match"].(map[string]any)
	if _, recorded := match["team_stats"]; recorded {
		t.Fatal("unrecorded statistics must be absent, never zero")
	}
	prompt := reviewPrompt(raw, nil, reviewRequest{Language: "id"}, true)
	for _, fragment := range []string{"MATCH DATA", "None matched", "empty patterns list", "Indonesian"} {
		if !strings.Contains(prompt, fragment) {
			t.Fatalf("prompt lacks %q", fragment)
		}
	}
}

func TestReviewRequest(t *testing.T) {
	in := reviewRequest{Language: " ID "}
	if err := in.clean(); err != nil || in.Language != "id" {
		t.Fatalf("language normalised: %v %q", err, in.Language)
	}
	defaults := reviewRequest{}
	if err := defaults.clean(); err != nil || defaults.Language != "en" {
		t.Fatal("English by default")
	}
	expectStatus(t, (&reviewRequest{Language: "fr"}).clean(), 400, "language")
	expectStatus(t, (&reviewRequest{Question: strings.Repeat("?", 301)}).clean(), 400, "300")
}

func TestToolsDeclared(t *testing.T) {
	tools := (&Service{}).Tools()
	names := map[string]bool{}
	for _, tool := range tools {
		if tool.Parameters == nil || tool.Run == nil || tool.Description == "" {
			t.Fatalf("tool %s is incomplete", tool.Name)
		}
		names[tool.Name] = true
	}
	for _, name := range []string{"get_match_detail", "get_match_event_summary", "get_player_match_stats"} {
		if !names[name] {
			t.Fatalf("missing tool %s", name)
		}
	}
	if names["get_recent_matches"] {
		t.Fatal("get_recent_matches belongs to the chat's built-in tools")
	}
	if likePattern(`50%_off\`) != `%50\%\_off\\%` {
		t.Fatalf("like escaping: %s", likePattern(`50%_off\`))
	}
}
