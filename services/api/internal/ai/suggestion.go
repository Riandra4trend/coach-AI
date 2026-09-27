package ai

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// A coach who asks for a plan over several weeks gets a short analysis in the chat and a
// suggestion for the curriculum generator instead of a long week-by-week text that the output
// cap cuts off. The web app posts the suggestion's length, focus, start_date, sessions_per_week
// and notes to POST /curricula/generate, so every one of those values is built to pass that
// endpoint's validation, and then links the stored draft back to the answer.

// Limits of the curriculum generator's request, which generateInput.clean in the curriculum
// package checks in bytes after trimming spaces. That package imports this one, so the values
// are mirrored rather than imported; keep them in step.
const (
	curriculumFocusMin = 3
	curriculumFocusMax = 500
	curriculumNotesMax = 2000 // curriculum.notesMax
	maxSessionsPerWeek = 7    // curriculum.maxSessionsPerWeek
	dateLayout         = "2006-01-02"
)

const (
	defaultCurriculumFocus = "Weaknesses identified in the team's recent matches, training and coach observations"
	curriculumNotesHeading = "Analysis from the AI coach conversation:\n"
)

// curriculumSuggestion is the curriculum_suggestion SSE event and message metadata. Weeks and
// label are for display only: POST /curricula/generate rejects unknown fields, so a client sends
// the other five with the team_id and a title. sessions_per_week 0 lets the generator follow the
// team's usual training days.
type curriculumSuggestion struct {
	Length          string `json:"length"`
	Weeks           int    `json:"weeks"`
	Label           string `json:"label"`
	Focus           string `json:"focus"`
	StartDate       string `json:"start_date"`
	SessionsPerWeek int    `json:"sessions_per_week"`
	Notes           string `json:"notes"`

	start time.Time
}

type curriculumLength struct {
	code  string
	weeks int
	label string
}

// curriculumLengthFor picks the generator's length option nearest to what the coach asked for.
// An unstated length gets four weeks, the shortest plan that still shows a progression; two
// weeks only when the coach asks for that little. Codes, weeks and labels mirror lengthOptions
// in the curriculum package.
func curriculumLengthFor(weeks int) curriculumLength {
	switch {
	case weeks >= 1 && weeks <= 2:
		return curriculumLength{"2_WEEKS", 2, "2 weeks"}
	case weeks <= 4:
		return curriculumLength{"4_WEEKS", 4, "4 weeks"}
	case weeks <= 6:
		return curriculumLength{"6_WEEKS", 6, "6 weeks"}
	case weeks <= 9:
		return curriculumLength{"8_WEEKS", 8, "8 weeks"}
	case weeks <= 14:
		return curriculumLength{"12_WEEKS", 12, "12 weeks"}
	case weeks <= 26:
		return curriculumLength{"HALF_SEASON", 20, "half season (20 weeks)"}
	default:
		return curriculumLength{"FULL_SEASON", 40, "full season (40 weeks)"}
	}
}

// nextMonday is the first Monday strictly after now's calendar date in now's location, so a
// plan never starts on a day that is already under way. Like curriculum dates, it is midnight
// UTC.
func nextMonday(now time.Time) time.Time {
	days := (int(time.Monday) - int(now.Weekday()) + 7) % 7
	if days == 0 {
		days = 7
	}
	return time.Date(now.Year(), now.Month(), now.Day()+days, 0, 0, 0, 0, time.UTC)
}

// suggestCurriculum follows what the coach stated, a start date or sessions per week, and falls
// back to the next Monday and the team's usual training days.
func suggestCurriculum(intent classification, facts teamFacts, now time.Time) curriculumSuggestion {
	location := facts.location
	if location == nil {
		location = time.UTC
	}
	length := curriculumLengthFor(intent.CurriculumWeeks)
	start := curriculumStart(intent.CurriculumStartDate, now.In(location))
	sessions := min(len(usualWeekdays(facts.trainingDays)), maxSessionsPerWeek)
	if intent.CurriculumSessionsPerWeek > 0 {
		sessions = min(intent.CurriculumSessionsPerWeek, maxSessionsPerWeek)
	}
	return curriculumSuggestion{
		Length: length.code, Weeks: length.weeks, Label: length.label,
		Focus:           curriculumFocus(intent.CurriculumFocus),
		StartDate:       start.Format(dateLayout),
		SessionsPerWeek: sessions,
		start:           start,
	}
}

// curriculumStart is the start date the coach stated when it is a real date from today to a year
// ahead on the academy's calendar, inside the generator's window, and otherwise the next Monday.
// A date already past is not kept: the web app moves such a date forward before drafting.
func curriculumStart(stated string, now time.Time) time.Time {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	start, err := time.Parse(dateLayout, strings.TrimSpace(stated))
	if err != nil || start.Before(today) || start.After(today.AddDate(0, 0, 366)) {
		return nextMonday(now)
	}
	return start
}

// curriculumInstruction is added to the coach's message for this turn only; the stored history
// keeps the message as the coach wrote it. Only a role that may write training plans gets a
// draft, so the answer promises one only to such a role.
func curriculumInstruction(suggestion curriculumSuggestion, canDraft bool) string {
	sessions := ""
	if suggestion.SessionsPerWeek > 0 {
		sessions = fmt.Sprintf(" with %d sessions per week", suggestion.SessionsPerWeek)
	}
	plan := fmt.Sprintf("a %s curriculum for this team starting %s%s", suggestion.Label,
		suggestion.start.Format("Monday 2 January 2006"), sessions)
	evidence := "So do NOT write a week-by-week or session-by-session plan. In at most about 250 words, state the evidence " +
		"(team data, coach observations, recent matches and training) and the focus the curriculum should target, then "
	if !canDraft {
		return "\n\nPlatform instruction for this answer: this plan becomes " + plan + ", which only a coach with " +
			"planning rights can draft; this coach's role cannot. " + evidence +
			"tell the coach that a coach with planning rights can draft the curriculum from this analysis on the Curriculum page."
	}
	return "\n\nPlatform instruction for this answer: right after your answer, the platform will draft " + plan +
		", which the coach reviews, approves and schedules. " + evidence +
		"tell the coach that a draft curriculum will appear below for review, approval and scheduling."
}

func curriculumFocus(focus string) string {
	focus = fitText(strings.Join(strings.Fields(focus), " "), curriculumFocusMax)
	if len(focus) < curriculumFocusMin {
		return defaultCurriculumFocus
	}
	return focus
}

// curriculumNotes hands the chat analysis to the generator, so the draft follows the evidence
// the coach has just read.
func curriculumNotes(answer string) string {
	answer = strings.TrimSpace(strings.TrimSuffix(answer, lengthLimitNote))
	return fitText(curriculumNotesHeading+answer, curriculumNotesMax)
}

// fitText makes model text safe for a length-checked field: valid UTF-8 without control
// characters other than line breaks and tabs (PostgreSQL rejects NUL), trimmed, and cut on a
// character boundary with a marker when it is longer than max bytes.
func fitText(value string, max int) string {
	value = strings.Map(func(letter rune) rune {
		if letter != '\n' && letter != '\t' && unicode.IsControl(letter) {
			return -1
		}
		return letter
	}, strings.ToValidUTF8(value, ""))
	value = strings.TrimSpace(value)
	if len(value) <= max {
		return value
	}
	return strings.TrimSpace(truncate(value, max-len("…"))) + "…"
}

// truncate cuts value to at most max bytes without splitting a character: PostgreSQL rejects
// text that is not valid UTF-8, so a byte cut through an é or an emoji would fail the whole write.
func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	for max > 0 && !utf8.RuneStart(value[max]) {
		max--
	}
	return value[:max]
}
