package ai

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"google.golang.org/genai"
)

func TestCurriculumLengthForMapsWeeksToGeneratorOptions(t *testing.T) {
	cases := []struct {
		weeks int
		code  string
		total int
		label string
	}{
		{-3, "4_WEEKS", 4, "4 weeks"}, {0, "4_WEEKS", 4, "4 weeks"}, {1, "2_WEEKS", 2, "2 weeks"}, {2, "2_WEEKS", 2, "2 weeks"},
		{3, "4_WEEKS", 4, "4 weeks"}, {4, "4_WEEKS", 4, "4 weeks"},
		{5, "6_WEEKS", 6, "6 weeks"}, {6, "6_WEEKS", 6, "6 weeks"},
		{7, "8_WEEKS", 8, "8 weeks"}, {8, "8_WEEKS", 8, "8 weeks"}, {9, "8_WEEKS", 8, "8 weeks"},
		{10, "12_WEEKS", 12, "12 weeks"}, {14, "12_WEEKS", 12, "12 weeks"},
		{15, "HALF_SEASON", 20, "half season (20 weeks)"}, {26, "HALF_SEASON", 20, "half season (20 weeks)"},
		{27, "FULL_SEASON", 40, "full season (40 weeks)"}, {52, "FULL_SEASON", 40, "full season (40 weeks)"},
	}
	for _, c := range cases {
		got := curriculumLengthFor(c.weeks)
		if got.code != c.code || got.weeks != c.total || got.label != c.label {
			t.Errorf("%d weeks: got %+v, want %s/%d/%q", c.weeks, got, c.code, c.total, c.label)
		}
	}
}

func TestNextMondayIsStrictlyAfterToday(t *testing.T) {
	cases := []struct {
		today, want string
	}{
		{"2026-09-21", "2026-09-28"}, // Monday: next week's Monday, never today
		{"2026-09-27", "2026-09-28"}, // Sunday: tomorrow
		{"2026-09-24", "2026-09-28"}, // Thursday
		{"2026-09-26", "2026-09-28"}, // Saturday
		{"2026-12-29", "2027-01-04"}, // Tuesday, across the year end
	}
	for _, c := range cases {
		today, err := time.Parse(dateLayout, c.today)
		if err != nil {
			t.Fatal(err)
		}
		if got := nextMonday(today.Add(23 * time.Hour)).Format(dateLayout); got != c.want {
			t.Errorf("%s (%s): got %s, want %s", c.today, today.Weekday(), got, c.want)
		}
	}
}

func TestSuggestCurriculumUsesTheAcademysDateAndTrainingDays(t *testing.T) {
	jakarta, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	// Sunday 27 September 2026 at 20:00 UTC is already Monday 28 September in Jakarta, so the
	// plan starts the Monday after.
	now := time.Date(2026, 9, 27, 20, 0, 0, 0, time.UTC)
	facts := teamFacts{location: jakarta, trainingDays: []string{"TUESDAY", "thursday", "TUESDAY", " Saturday ", "someday"}}
	got := suggestCurriculum(classification{WantsCurriculum: true, CurriculumWeeks: 8, CurriculumFocus: "  kelemahan \n dari pertandingan  "}, facts, now)
	if got.StartDate != "2026-10-05" || got.Length != "8_WEEKS" || got.Weeks != 8 || got.Label != "8 weeks" {
		t.Fatalf("suggestion %+v", got)
	}
	if got.SessionsPerWeek != 3 {
		t.Fatalf("sessions per week = %d, want the 3 distinct usual days", got.SessionsPerWeek)
	}
	if got.Focus != "kelemahan dari pertandingan" {
		t.Fatalf("focus %q", got.Focus)
	}
	if instruction := curriculumInstruction(got, true); !strings.Contains(instruction, "8 weeks") ||
		!strings.Contains(instruction, "Monday 5 October 2026") || !strings.Contains(instruction, "3 sessions per week") ||
		!strings.Contains(instruction, "do NOT write a week-by-week") || !strings.Contains(instruction, "will appear below") {
		t.Fatalf("instruction %q", instruction)
	}
	// A role that cannot draft is not promised a draft that the page will never start.
	if instruction := curriculumInstruction(got, false); strings.Contains(instruction, "will appear below") ||
		!strings.Contains(instruction, "Curriculum page") || !strings.Contains(instruction, "do NOT write a week-by-week") {
		t.Fatalf("instruction without planning rights %q", instruction)
	}
	if none := suggestCurriculum(classification{}, teamFacts{}, now); none.SessionsPerWeek != 0 || none.StartDate != "2026-09-28" ||
		none.Focus != defaultCurriculumFocus || none.Length != "4_WEEKS" {
		t.Fatalf("no training days, no zone, no focus: %+v", none)
	}
	if instruction := curriculumInstruction(suggestCurriculum(classification{}, teamFacts{}, now), true); strings.Contains(instruction, "sessions per week") {
		t.Fatalf("an unknown rhythm must not be stated: %q", instruction)
	}
}

func TestSuggestCurriculumFollowsWhatTheCoachStated(t *testing.T) {
	jakarta, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	// Friday 25 September 2026 in Jakarta, for a Tuesday and Thursday team.
	now := time.Date(2026, 9, 25, 3, 0, 0, 0, time.UTC)
	facts := teamFacts{location: jakarta, trainingDays: []string{"TUESDAY", "THURSDAY"}}
	got := suggestCurriculum(classification{CurriculumWeeks: 8, CurriculumSessionsPerWeek: 3, CurriculumStartDate: " 2026-11-01 "}, facts, now)
	if got.SessionsPerWeek != 3 || got.StartDate != "2026-11-01" {
		t.Fatalf("stated rhythm and start: %+v", got)
	}
	if instruction := curriculumInstruction(got, true); !strings.Contains(instruction, "Sunday 1 November 2026 with 3 sessions per week") {
		t.Fatalf("the answer must announce what the coach asked for: %q", instruction)
	}
	cases := []struct {
		sessions   int
		start      string
		wantPerDay int
		wantStart  string
	}{
		{0, "", 2, "2026-09-28"},            // nothing stated: training days, next Monday
		{12, "2026-09-25", 7, "2026-09-25"}, // more than seven a week is capped; today is allowed
		{-1, "2026-09-24", 2, "2026-09-28"}, // a negative count and a date already past fall back
		{1, "2027-09-26", 1, "2027-09-26"},  // 366 days ahead is the generator's last day
		{1, "2027-09-27", 1, "2026-09-28"},  // beyond that it falls back
		{2, "2026-02-30", 2, "2026-09-28"},  // not a real date
		{2, "1 November", 2, "2026-09-28"},  // not the requested format
	}
	for _, c := range cases {
		got := suggestCurriculum(classification{CurriculumSessionsPerWeek: c.sessions, CurriculumStartDate: c.start}, facts, now)
		if got.SessionsPerWeek != c.wantPerDay || got.StartDate != c.wantStart {
			t.Errorf("stated %d a week from %q: got %d from %s, want %d from %s", c.sessions, c.start,
				got.SessionsPerWeek, got.StartDate, c.wantPerDay, c.wantStart)
		}
	}
}

func TestTruncateNeverSplitsACharacter(t *testing.T) {
	cases := []struct {
		value string
		max   int
		want  string
	}{
		{"short", 60, "short"},
		{strings.Repeat("a", 59) + "é tail", 60, strings.Repeat("a", 59)}, // é is bytes 60 and 61
		{strings.Repeat("a", 58) + "é tail", 60, strings.Repeat("a", 58) + "é"},
		{"⚽⚽", 4, "⚽"},
		{"🙂", 3, ""},
	}
	for _, c := range cases {
		got := truncate(c.value, c.max)
		if got != c.want || !utf8.ValidString(got) || len(got) > c.max {
			t.Errorf("truncate(%q, %d) = %q, want %q", c.value, c.max, got, c.want)
		}
	}
}

// The web app posts length, focus, start_date, sessions_per_week and notes to POST
// /curricula/generate under that request's field names; weeks and label are for display only.
func TestCurriculumSuggestionJSONMatchesTheContract(t *testing.T) {
	raw, err := json.Marshal(curriculumSuggestion{Length: "8_WEEKS", Weeks: 8, Label: "8 weeks", Focus: "passing",
		StartDate: "2026-09-28", SessionsPerWeek: 2, Notes: "n", start: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	want := []string{"length", "weeks", "label", "focus", "start_date", "sessions_per_week", "notes"}
	if len(fields) != len(want) {
		t.Fatalf("fields %v", fields)
	}
	for _, key := range want {
		if _, ok := fields[key]; !ok {
			t.Fatalf("missing %s in %s", key, raw)
		}
	}
}

// generatorAccepts mirrors text() in the curriculum package: trimmed, then at most max bytes.
func generatorAccepts(value string, max int) bool {
	return strings.TrimSpace(value) == value && len(value) <= max && utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

func TestCurriculumNotesAlwaysPassTheGeneratorsLimit(t *testing.T) {
	short := curriculumNotes("  ## Evidence\n- Turnovers in build-up [source:abc]\n")
	if short != curriculumNotesHeading+"## Evidence\n- Turnovers in build-up [source:abc]" {
		t.Fatalf("short notes changed: %q", short)
	}
	answers := []string{
		strings.Repeat("a", 5000),
		strings.Repeat("é", 3000),                     // two bytes each: a cut can land mid-character
		strings.Repeat("⚽", 1000),                     // three bytes each
		strings.Repeat("x", 1958) + "🙂🙂🙂" + "tail",    // four-byte character across the limit
		strings.Repeat("word ", 400) + "\x00\x01\x7f", // control characters PostgreSQL or the UI reject
		strings.Repeat("y", 1990) + "     \n\n   z",   // whitespace just before the cut
		"answer" + lengthLimitNote,
		"bad \xff\xfe utf-8",
	}
	for index, answer := range answers {
		notes := curriculumNotes(answer)
		if !generatorAccepts(notes, curriculumNotesMax) {
			t.Errorf("answer %d: notes of %d bytes would be rejected: %q…", index, len(notes), notes[:min(len(notes), 60)])
		}
		if !strings.HasPrefix(notes, curriculumNotesHeading) {
			t.Errorf("answer %d: heading missing", index)
		}
		if strings.ContainsFunc(notes, func(letter rune) bool { return letter < 0x20 && letter != '\n' && letter != '\t' || letter == 0x7f }) {
			t.Errorf("answer %d: control characters kept", index)
		}
		if len(answer) > curriculumNotesMax && !strings.HasSuffix(notes, "…") {
			t.Errorf("answer %d: a cut must be marked", index)
		}
	}
	if notes := curriculumNotes("answer" + lengthLimitNote); strings.Contains(notes, "length limit") {
		t.Fatalf("the chat's truncation note is not analysis: %q", notes)
	}
}

func TestCurriculumFocusFitsTheGeneratorOrFallsBack(t *testing.T) {
	for _, focus := range []string{"", "  ", "ab", " \n a "} {
		if got := curriculumFocus(focus); got != defaultCurriculumFocus {
			t.Errorf("%q: got %q, want the default", focus, got)
		}
	}
	long := curriculumFocus(strings.Repeat("pressing ", 100))
	if !generatorAccepts(long, curriculumFocusMax) || len(long) < curriculumFocusMin || !strings.HasSuffix(long, "…") {
		t.Fatalf("long focus of %d bytes: %q", len(long), long)
	}
	if got := curriculumFocus("  finishing\tunder   pressure "); got != "finishing under pressure" {
		t.Fatalf("got %q", got)
	}
	if !generatorAccepts(defaultCurriculumFocus, curriculumFocusMax) {
		t.Fatal("the default focus must pass too")
	}
}

func TestFromFirstUserTurnDropsLeadingModelTurns(t *testing.T) {
	turn := func(role, text string) *genai.Content {
		return &genai.Content{Role: role, Parts: []*genai.Part{{Text: text}}}
	}
	history := fromFirstUserTurn([]*genai.Content{turn("model", "a1"), turn("model", "a2"), turn("user", "q3"), turn("model", "a3")})
	if len(history) != 2 || history[0].Parts[0].Text != "q3" || history[1].Parts[0].Text != "a3" {
		t.Fatalf("history %v", history)
	}
	if got := fromFirstUserTurn([]*genai.Content{turn("model", "a1")}); len(got) != 0 {
		t.Fatalf("only answers left: %v", got)
	}
	if got := fromFirstUserTurn(nil); len(got) != 0 {
		t.Fatal("empty history stays empty")
	}
	whole := []*genai.Content{turn("user", "q1"), turn("model", "a1")}
	if got := fromFirstUserTurn(whole); len(got) != 2 {
		t.Fatalf("a history that opens with the coach is kept: %v", got)
	}
}

// loadHistory takes the newest rows with newestMessageFirst and replays them with messageOrder,
// so the two must be exact reverses of each other.
func TestNewestMessageFirstReversesMessageOrder(t *testing.T) {
	forward := strings.Split(messageOrder, ",")
	reverse := strings.Split(newestMessageFirst, ",")
	if len(forward) != len(reverse) || !strings.Contains(messageOrder, "WHEN 'user' THEN 0") {
		t.Fatalf("%q vs %q", messageOrder, newestMessageFirst)
	}
	for index := range forward {
		if reverse[index] != forward[index]+" DESC" {
			t.Fatalf("term %d: %q is not the reverse of %q", index, reverse[index], forward[index])
		}
	}
}
