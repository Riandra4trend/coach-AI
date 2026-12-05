package curriculum

import (
	"fmt"
	"github.com/football-coach-ai/api/internal/messages"
	"sort"
	"strings"
	"time"
)

// clock is a wall-clock time in the organization's zone, such as 17:30.
type clock struct{ hour, minute int }

func parseClock(value string) (clock, error) {
	value = strings.TrimSpace(value)
	parsed, err := time.Parse("15:04", value)
	if err != nil || len(value) != 5 {
		return clock{}, fail(400, messages.CurriculumStartTimeMustBe24Hour)
	}
	return clock{parsed.Hour(), parsed.Minute()}, nil
}

func (c clock) String() string { return fmt.Sprintf("%02d:%02d", c.hour, c.minute) }

// at is the instant this clock time happens on a calendar date in a zone. time.Date resolves a
// time skipped by a DST change to a real instant, which the caller detects by comparing clocks.
func (c clock) at(day time.Time, location *time.Location) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), c.hour, c.minute, 0, 0, location)
}

// calendarEntry is an existing event the plan must respect.
type calendarEntry struct {
	ID         string
	Title      string
	Kind       string
	TrainingID string
	FacilityID string
	Location   string
	Starts     time.Time
	Ends       time.Time
	// Foreign marks another team's booking, shown only as busy time.
	Foreign bool
}

type planSession struct {
	TrainingID string
	Title      string
	Status     string
	Load       string
	Duration   int
	Event      *calendarEntry
}

type planBlock struct {
	ID       string
	Title    string
	Sequence int
	Start    time.Time
	End      time.Time
	Sessions []planSession
}

// planRequest is everything the date mapping needs, already read from the database, so the
// mapping itself is a pure function that tests can drive day by day.
type planRequest struct {
	Location          *time.Location
	Start             clock
	TrainingDays      map[time.Weekday]bool
	SkipDates         map[time.Time]bool
	MatchDays         map[time.Time][]string
	TeamEvents        []calendarEntry
	FacilityEvents    []calendarEntry
	FacilityID        string
	Venue             string
	IncludeUnapproved bool
	Now               time.Time
	Blocks            []planBlock
}

type Conflict struct {
	Kind      string    `json:"kind"`
	EventID   string    `json:"event_id,omitempty"`
	Title     string    `json:"title"`
	EventType string    `json:"event_type"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
}

// Slot is one session placed on a day. READY slots can be confirmed as they are; CONFLICT and
// BLOCKED slots need the coach to act first; SCHEDULED and COMPLETED ones are already on the
// calendar and are shown, never re-planned.
type Slot struct {
	TrainingID      string     `json:"training_id"`
	Title           string     `json:"title"`
	BlockID         string     `json:"block_id"`
	BlockSequence   int        `json:"block_sequence"`
	BlockTitle      string     `json:"block_title"`
	TrainingStatus  string     `json:"training_status"`
	TrainingLoad    string     `json:"training_load"`
	DurationMinutes int        `json:"duration_minutes"`
	Date            string     `json:"date"`
	Weekday         string     `json:"weekday"`
	StartsAt        time.Time  `json:"starts_at"`
	EndsAt          time.Time  `json:"ends_at"`
	FacilityID      *string    `json:"facility_id"`
	Location        string     `json:"location"`
	Status          string     `json:"status"`
	EventID         *string    `json:"event_id"`
	Conflicts       []Conflict `json:"conflicts"`
	Warnings        []string   `json:"warnings"`
	Message         string     `json:"message"`
}

type Unplaced struct {
	TrainingID     string `json:"training_id"`
	Title          string `json:"title"`
	BlockID        string `json:"block_id"`
	BlockSequence  int    `json:"block_sequence"`
	BlockTitle     string `json:"block_title"`
	TrainingStatus string `json:"training_status"`
	Reason         string `json:"reason"`
	Message        string `json:"message"`
}

type SkippedDay struct {
	Date    string `json:"date"`
	Weekday string `json:"weekday"`
	Reason  string `json:"reason"`
	Detail  string `json:"detail"`
}

// MatchDay is a local date with a fixture, training day or not, so a coach placing sessions by
// hand sees every day that confirmation would refuse.
type MatchDay struct {
	Date    string `json:"date"`
	Weekday string `json:"weekday"`
	Detail  string `json:"detail"`
}

func matchDayList(days map[time.Time][]string) []MatchDay {
	items := make([]MatchDay, 0, len(days))
	for day, fixtures := range days {
		items = append(items, MatchDay{Date: formatDate(day), Weekday: weekdayName(day), Detail: strings.Join(fixtures, "; ")})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Date < items[j].Date })
	return items
}

type schedulePlan struct {
	Slots    []Slot
	Unplaced []Unplaced
	Skipped  []SkippedDay
}

func weekdayName(day time.Time) string { return strings.ToUpper(day.Weekday().String()) }

func overlaps(startA, endA, startB, endB time.Time) bool {
	return startA.Before(endB) && startB.Before(endA)
}

// buildSchedule walks the blocks in order and gives each linked session the next free team
// training day inside its block. Match days and skipped dates are never used; sessions already
// on the calendar keep their slot and their day; anything that cannot be placed is listed with
// the reason, so the preview never hides a session.
func buildSchedule(req planRequest) schedulePlan {
	plan := schedulePlan{Slots: []Slot{}, Unplaced: []Unplaced{}, Skipped: []SkippedDay{}}
	used := map[time.Time]bool{}
	for _, block := range req.Blocks {
		for _, session := range block.Sessions {
			if session.Event != nil {
				used[dateOf(session.Event.Starts, req.Location)] = true
			}
		}
	}
	skipped := map[time.Time]bool{}
	skip := func(day time.Time, reason, detail string) {
		if skipped[day] {
			return
		}
		skipped[day] = true
		plan.Skipped = append(plan.Skipped, SkippedDay{Date: formatDate(day), Weekday: weekdayName(day), Reason: reason, Detail: detail})
	}

	for _, block := range req.Blocks {
		var days []time.Time
		for day := block.Start; !day.After(block.End); day = day.AddDate(0, 0, 1) {
			if !req.TrainingDays[day.Weekday()] {
				continue
			}
			if req.SkipDates[day] {
				skip(day, "SKIP_DATE", "Skipped at your request.")
				continue
			}
			if fixtures := req.MatchDays[day]; len(fixtures) > 0 {
				skip(day, "MATCH_DAY", strings.Join(fixtures, "; "))
				continue
			}
			days = append(days, day)
		}
		unplaced := func(session planSession, reason, message string) {
			plan.Unplaced = append(plan.Unplaced, Unplaced{
				TrainingID: session.TrainingID, Title: session.Title, BlockID: block.ID, BlockSequence: block.Sequence,
				BlockTitle: block.Title, TrainingStatus: session.Status, Reason: reason, Message: message,
			})
		}
		cursor := 0
		for _, session := range block.Sessions {
			switch session.Status {
			case "SCHEDULED", "COMPLETED":
				if session.Event != nil {
					plan.Slots = append(plan.Slots, existingSlot(req, block, session))
				} else if session.Status == "COMPLETED" {
					unplaced(session, "COMPLETED", "Already delivered.")
				} else {
					unplaced(session, "UNAVAILABLE", "This session is marked scheduled but has no calendar event. Open it on the Training page.")
				}
				continue
			case "CANCELLED", "ARCHIVED":
				unplaced(session, "UNAVAILABLE", "This session is cancelled or archived. Unlink it or link a replacement.")
				continue
			case "DRAFT":
				if !req.IncludeUnapproved {
					unplaced(session, "NOT_APPROVED", "Approve this session on the Training page first.")
					continue
				}
			case "APPROVED":
			default:
				unplaced(session, "UNAVAILABLE", "This session cannot be scheduled in its current state.")
				continue
			}
			placed := false
			for cursor < len(days) {
				day := days[cursor]
				cursor++
				if used[day] || !req.Start.at(day, req.Location).After(req.Now) {
					continue
				}
				used[day] = true
				plan.Slots = append(plan.Slots, newSlot(req, block, session, day))
				placed = true
				break
			}
			if !placed {
				unplaced(session, "NO_TRAINING_DAY", fmt.Sprintf("No free training day is left in block %d (%s to %s). Add a training day, move a match or extend the block.",
					block.Sequence, humanDate(block.Start), humanDate(block.End)))
			}
		}
	}
	sort.SliceStable(plan.Slots, func(i, j int) bool { return plan.Slots[i].StartsAt.Before(plan.Slots[j].StartsAt) })
	sort.SliceStable(plan.Skipped, func(i, j int) bool { return plan.Skipped[i].Date < plan.Skipped[j].Date })
	return plan
}

func newSlot(req planRequest, block planBlock, session planSession, day time.Time) Slot {
	starts := req.Start.at(day, req.Location)
	ends := starts.Add(time.Duration(session.Duration) * time.Minute)
	slot := Slot{
		TrainingID: session.TrainingID, Title: session.Title, BlockID: block.ID, BlockSequence: block.Sequence,
		BlockTitle: block.Title, TrainingStatus: session.Status, TrainingLoad: session.Load, DurationMinutes: session.Duration,
		Date: formatDate(day), Weekday: weekdayName(day), StartsAt: starts, EndsAt: ends, Location: req.Venue,
		Conflicts: []Conflict{}, Warnings: []string{},
	}
	if req.FacilityID != "" {
		facility := req.FacilityID
		slot.FacilityID = &facility
	}
	if starts.Hour() != req.Start.hour || starts.Minute() != req.Start.minute {
		slot.Warnings = append(slot.Warnings, fmt.Sprintf("%s does not exist on %s because the clocks change; this slot starts at %s.",
			req.Start, humanDate(day), starts.Format("15:04")))
	}
	seen := map[string]bool{}
	for _, event := range req.TeamEvents {
		if event.TrainingID == session.TrainingID || !overlaps(starts, ends, event.Starts, event.Ends) {
			continue
		}
		seen[event.ID] = true
		slot.Conflicts = append(slot.Conflicts, Conflict{Kind: "TEAM_EVENT", EventID: event.ID, Title: event.Title,
			EventType: event.Kind, StartsAt: event.Starts.In(req.Location), EndsAt: event.Ends.In(req.Location)})
	}
	if req.FacilityID != "" {
		for _, event := range req.FacilityEvents {
			if seen[event.ID] || !overlaps(starts, ends, event.Starts, event.Ends) {
				continue
			}
			conflict := Conflict{Kind: "FACILITY", EventID: event.ID, Title: event.Title, EventType: event.Kind,
				StartsAt: event.Starts.In(req.Location), EndsAt: event.Ends.In(req.Location)}
			if event.Foreign {
				conflict.EventID, conflict.Title, conflict.EventType = "", otherTeamLabel, ""
			}
			slot.Conflicts = append(slot.Conflicts, conflict)
		}
	}
	slot.Warnings = append(slot.Warnings, loadWarnings(req, day, session.Load)...)
	switch {
	case session.Status != "APPROVED":
		slot.Status, slot.Message = "BLOCKED", "Approve this session on the Training page first."
	case len(slot.Conflicts) > 0:
		slot.Status, slot.Message = "CONFLICT", "This time overlaps existing bookings. Choose another time or day."
	default:
		slot.Status = "READY"
	}
	return slot
}

func existingSlot(req planRequest, block planBlock, session planSession) Slot {
	event := session.Event
	day := dateOf(event.Starts, req.Location)
	slot := Slot{
		TrainingID: session.TrainingID, Title: session.Title, BlockID: block.ID, BlockSequence: block.Sequence,
		BlockTitle: block.Title, TrainingStatus: session.Status, TrainingLoad: session.Load, DurationMinutes: session.Duration,
		Date: formatDate(day), Weekday: weekdayName(day), StartsAt: event.Starts.In(req.Location), EndsAt: event.Ends.In(req.Location),
		Location: event.Location, Status: session.Status, Conflicts: []Conflict{}, Warnings: []string{},
		Message: "Already on the calendar.",
	}
	id := event.ID
	slot.EventID = &id
	if event.FacilityID != "" {
		facility := event.FacilityID
		slot.FacilityID = &facility
	}
	if day.Before(block.Start) || day.After(block.End) {
		slot.Warnings = append(slot.Warnings, fmt.Sprintf("Scheduled outside this block's dates (%s to %s).", humanDate(block.Start), humanDate(block.End)))
	}
	slot.Warnings = append(slot.Warnings, loadWarnings(req, day, session.Load)...)
	return slot
}

// loadWarnings flags demanding sessions the day before a match; the coach decides.
func loadWarnings(req planRequest, day time.Time, load string) []string {
	if load != "HIGH" && load != "MEDIUM" {
		return nil
	}
	if fixtures := req.MatchDays[day.AddDate(0, 0, 1)]; len(fixtures) > 0 {
		return []string{fmt.Sprintf("%s load the day before a match (%s). Consider a lighter session.",
			strings.ToUpper(load[:1])+strings.ToLower(load[1:]), strings.Join(fixtures, "; "))}
	}
	return nil
}
