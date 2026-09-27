package curriculum

import (
	"strings"
	"testing"
	"time"
)

func day(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(dateLayout, value)
	if err != nil {
		t.Fatalf("parse %s: %v", value, err)
	}
	return parsed
}

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	location, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("load %s: %v", name, err)
	}
	return location
}

func approved(id, load string) planSession {
	return planSession{TrainingID: id, Title: "Session " + id, Status: "APPROVED", Load: load, Duration: 75}
}

// baseRequest: Tuesday/Thursday training in Jakarta, two weekly blocks in October 2026, and a
// "now" well before the first block.
func baseRequest(t *testing.T) planRequest {
	jakarta := zone(t, "Asia/Jakarta")
	return planRequest{
		Location:     jakarta,
		Start:        clock{17, 30},
		TrainingDays: map[time.Weekday]bool{time.Tuesday: true, time.Thursday: true},
		SkipDates:    map[time.Time]bool{},
		MatchDays:    map[time.Time][]string{},
		Now:          time.Date(2026, 10, 1, 9, 0, 0, 0, jakarta),
		Blocks: []planBlock{
			{ID: "b1", Title: "Receiving", Sequence: 1, Start: day(t, "2026-10-05"), End: day(t, "2026-10-11")},
			{ID: "b2", Title: "Passing", Sequence: 2, Start: day(t, "2026-10-12"), End: day(t, "2026-10-18")},
		},
	}
}

func slotFor(t *testing.T, plan schedulePlan, id string) Slot {
	t.Helper()
	for _, slot := range plan.Slots {
		if slot.TrainingID == id {
			return slot
		}
	}
	t.Fatalf("no slot for %s in %+v", id, plan.Slots)
	return Slot{}
}

func unplacedFor(t *testing.T, plan schedulePlan, id string) Unplaced {
	t.Helper()
	for _, item := range plan.Unplaced {
		if item.TrainingID == id {
			return item
		}
	}
	t.Fatalf("no unplaced entry for %s in %+v", id, plan.Unplaced)
	return Unplaced{}
}

func TestParseClock(t *testing.T) {
	for _, value := range []string{"17:30", "07:05", "00:00", "23:59"} {
		if _, err := parseClock(value); err != nil {
			t.Errorf("%s should parse: %v", value, err)
		}
	}
	for _, value := range []string{"7:30", "24:00", "17:60", "17.30", "", "5pm", "17:30:00"} {
		if _, err := parseClock(value); err == nil {
			t.Errorf("%q should be rejected", value)
		}
	}
}

func TestSessionsFillTrainingDaysInsideTheirBlock(t *testing.T) {
	req := baseRequest(t)
	req.Blocks[0].Sessions = []planSession{approved("a", "MEDIUM"), approved("b", "LOW"), approved("c", "LOW")}
	req.Blocks[1].Sessions = []planSession{approved("d", "MEDIUM")}
	plan := buildSchedule(req)

	a := slotFor(t, plan, "a")
	if a.Date != "2026-10-06" || a.Weekday != "TUESDAY" || a.Status != "READY" {
		t.Fatalf("first session should take Tuesday 6 Oct, got %+v", a)
	}
	if got := a.StartsAt.Format(time.RFC3339); got != "2026-10-06T17:30:00+07:00" {
		t.Fatalf("start should be 17:30 Jakarta time, got %s", got)
	}
	if got := a.EndsAt.Sub(a.StartsAt); got != 75*time.Minute {
		t.Fatalf("slot should last the session's 75 minutes, got %s", got)
	}
	if b := slotFor(t, plan, "b"); b.Date != "2026-10-08" {
		t.Fatalf("second session should take Thursday 8 Oct, got %s", b.Date)
	}
	// Block 1 has only two training days; the third session must not spill into block 2.
	if c := unplacedFor(t, plan, "c"); c.Reason != "NO_TRAINING_DAY" {
		t.Fatalf("third session should be unplaced for lack of a day, got %+v", c)
	}
	if d := slotFor(t, plan, "d"); d.Date != "2026-10-13" || d.BlockSequence != 2 {
		t.Fatalf("block 2 should start on its own first training day, got %+v", d)
	}
}

func TestMatchDaysAreSkippedAndReported(t *testing.T) {
	req := baseRequest(t)
	req.MatchDays[day(t, "2026-10-08")] = []string{"MATCH vs Rivals"}
	req.Blocks[0].Sessions = []planSession{approved("a", "LOW"), approved("b", "LOW")}
	plan := buildSchedule(req)
	if a := slotFor(t, plan, "a"); a.Date != "2026-10-06" {
		t.Fatalf("expected Tuesday, got %s", a.Date)
	}
	if b := unplacedFor(t, plan, "b"); b.Reason != "NO_TRAINING_DAY" {
		t.Fatalf("the match day must not be used, got %+v", b)
	}
	if len(plan.Skipped) != 1 || plan.Skipped[0].Date != "2026-10-08" || plan.Skipped[0].Reason != "MATCH_DAY" ||
		!strings.Contains(plan.Skipped[0].Detail, "Rivals") {
		t.Fatalf("the skipped match day should be reported, got %+v", plan.Skipped)
	}
}

func TestSkipDatesAreRespected(t *testing.T) {
	req := baseRequest(t)
	req.SkipDates[day(t, "2026-10-06")] = true
	req.Blocks[0].Sessions = []planSession{approved("a", "LOW")}
	plan := buildSchedule(req)
	if a := slotFor(t, plan, "a"); a.Date != "2026-10-08" {
		t.Fatalf("a skipped holiday must move the session to the next training day, got %s", a.Date)
	}
	if len(plan.Skipped) != 1 || plan.Skipped[0].Reason != "SKIP_DATE" {
		t.Fatalf("expected the holiday in skipped days, got %+v", plan.Skipped)
	}
}

func TestDayBeforeMatchWarningDependsOnLoad(t *testing.T) {
	req := baseRequest(t)
	req.MatchDays[day(t, "2026-10-07")] = []string{"FRIENDLY vs Academy B"}
	req.MatchDays[day(t, "2026-10-09")] = []string{"MATCH vs Rivals"}
	req.Blocks[0].Sessions = []planSession{approved("heavy", "HIGH"), approved("light", "LOW")}
	plan := buildSchedule(req)
	heavy := slotFor(t, plan, "heavy")
	if len(heavy.Warnings) != 1 || !strings.Contains(heavy.Warnings[0], "day before a match") || !strings.Contains(heavy.Warnings[0], "Academy B") {
		t.Fatalf("a HIGH session before a match needs a warning, got %v", heavy.Warnings)
	}
	if light := slotFor(t, plan, "light"); len(light.Warnings) != 0 {
		t.Fatalf("a LOW session before a match is fine, got %v", light.Warnings)
	}
}

func TestMultiDayTournamentBlocksEveryDay(t *testing.T) {
	jakarta := zone(t, "Asia/Jakarta")
	days := matchDays([]fixture{{Kind: "TOURNAMENT", Title: "Autumn Cup",
		Starts: time.Date(2026, 10, 6, 8, 0, 0, 0, jakarta), Ends: time.Date(2026, 10, 8, 18, 0, 0, 0, jakarta)}}, jakarta)
	for _, value := range []string{"2026-10-06", "2026-10-07", "2026-10-08"} {
		if len(days[day(t, value)]) == 0 {
			t.Fatalf("%s is inside the tournament and must be a match day", value)
		}
	}
	if len(days[day(t, "2026-10-09")]) != 0 {
		t.Fatal("the day after the tournament is free")
	}
	// An event ending exactly at midnight does not block the next day.
	midnight := matchDays([]fixture{{Kind: "MATCH", Title: "Late kick-off",
		Starts: time.Date(2026, 10, 6, 20, 0, 0, 0, jakarta), Ends: time.Date(2026, 10, 7, 0, 0, 0, 0, jakarta)}}, jakarta)
	if len(midnight) != 1 {
		t.Fatalf("a match ending at midnight covers one day, got %v", midnight)
	}
}

// London leaves summer time at 02:00 on Sunday 25 October 2026. A 18:00 session must stay at
// 18:00 local time on both sides of the change, which means a different UTC instant.
func TestDaylightSavingChangeKeepsLocalStartTime(t *testing.T) {
	london := zone(t, "Europe/London")
	req := planRequest{
		Location: london, Start: clock{18, 0}, TrainingDays: map[time.Weekday]bool{time.Sunday: true},
		Now: time.Date(2026, 10, 1, 9, 0, 0, 0, london),
		Blocks: []planBlock{{ID: "b", Sequence: 1, Start: day(t, "2026-10-18"), End: day(t, "2026-10-31"),
			Sessions: []planSession{approved("before", "LOW"), approved("after", "LOW")}}},
	}
	plan := buildSchedule(req)
	before, after := slotFor(t, plan, "before"), slotFor(t, plan, "after")
	if before.StartsAt.Format(time.RFC3339) != "2026-10-18T18:00:00+01:00" {
		t.Fatalf("before the change: %s", before.StartsAt.Format(time.RFC3339))
	}
	if after.StartsAt.Format(time.RFC3339) != "2026-10-25T18:00:00Z" {
		t.Fatalf("after the change: %s", after.StartsAt.Format(time.RFC3339))
	}
	if after.StartsAt.Sub(before.StartsAt) != 7*24*time.Hour+time.Hour {
		t.Fatal("a week across the change is 169 hours of elapsed time")
	}
	if len(before.Warnings)+len(after.Warnings) != 0 {
		t.Fatalf("18:00 exists on both days, got warnings %v %v", before.Warnings, after.Warnings)
	}
}

// New York skips 02:00-03:00 on Sunday 14 March 2027; a 02:30 slot that day cannot exist.
func TestNonexistentLocalTimeIsFlagged(t *testing.T) {
	newYork := zone(t, "America/New_York")
	req := planRequest{
		Location: newYork, Start: clock{2, 30}, TrainingDays: map[time.Weekday]bool{time.Sunday: true},
		Now: time.Date(2027, 3, 1, 9, 0, 0, 0, newYork),
		Blocks: []planBlock{{ID: "b", Sequence: 1, Start: day(t, "2027-03-14"), End: day(t, "2027-03-14"),
			Sessions: []planSession{approved("gap", "LOW")}}},
	}
	slot := slotFor(t, buildSchedule(req), "gap")
	if len(slot.Warnings) == 0 || !strings.Contains(slot.Warnings[0], "clocks change") {
		t.Fatalf("expected a clock-change warning, got %v", slot.Warnings)
	}
}

func TestConflictsWithTeamAndFacilityBookings(t *testing.T) {
	req := baseRequest(t)
	jakarta := req.Location
	req.FacilityID = "facility"
	req.TeamEvents = []calendarEntry{
		{ID: "meeting", Title: "Video review", Kind: "VIDEO_SESSION",
			Starts: time.Date(2026, 10, 6, 17, 0, 0, 0, jakarta), Ends: time.Date(2026, 10, 6, 18, 0, 0, 0, jakarta)},
		// The session's own event never conflicts with itself.
		{ID: "own", Title: "Session a", Kind: "TRAINING", TrainingID: "a",
			Starts: time.Date(2026, 10, 6, 17, 30, 0, 0, jakarta), Ends: time.Date(2026, 10, 6, 18, 45, 0, 0, jakarta)},
		// Touching end-to-start is not an overlap.
		{ID: "earlier", Title: "Warm-up talk", Kind: "TEAM_MEETING",
			Starts: time.Date(2026, 10, 8, 17, 0, 0, 0, jakarta), Ends: time.Date(2026, 10, 8, 17, 30, 0, 0, jakarta)},
	}
	req.FacilityEvents = []calendarEntry{
		{ID: "u14", Foreign: true, Starts: time.Date(2026, 10, 8, 18, 0, 0, 0, jakarta), Ends: time.Date(2026, 10, 8, 19, 30, 0, 0, jakarta)},
		{ID: "meeting", Title: "Video review", Starts: time.Date(2026, 10, 6, 17, 0, 0, 0, jakarta), Ends: time.Date(2026, 10, 6, 18, 0, 0, 0, jakarta)},
	}
	req.Blocks[0].Sessions = []planSession{approved("a", "LOW"), approved("b", "LOW")}
	plan := buildSchedule(req)
	a := slotFor(t, plan, "a")
	if a.Status != "CONFLICT" || len(a.Conflicts) != 1 || a.Conflicts[0].Kind != "TEAM_EVENT" || a.Conflicts[0].EventID != "meeting" {
		t.Fatalf("expected one team conflict (the facility copy is not repeated), got %+v", a.Conflicts)
	}
	if a.FacilityID == nil || *a.FacilityID != "facility" {
		t.Fatal("the requested facility should be proposed on the slot")
	}
	b := slotFor(t, plan, "b")
	if b.Status != "CONFLICT" || len(b.Conflicts) != 1 || b.Conflicts[0].Kind != "FACILITY" || b.Conflicts[0].Title != otherTeamLabel ||
		b.Conflicts[0].EventID != "" {
		t.Fatalf("expected a facility conflict with another team, got %+v", b.Conflicts)
	}
}

func TestScheduledSessionsKeepTheirSlotAndDay(t *testing.T) {
	req := baseRequest(t)
	jakarta := req.Location
	scheduled := approved("done", "MEDIUM")
	scheduled.Status = "SCHEDULED"
	scheduled.Event = &calendarEntry{ID: "event-1", TrainingID: "done", Location: "Pitch 2",
		Starts: time.Date(2026, 10, 6, 16, 0, 0, 0, jakarta), Ends: time.Date(2026, 10, 6, 17, 15, 0, 0, jakarta)}
	req.Blocks[0].Sessions = []planSession{approved("new", "LOW"), scheduled}
	plan := buildSchedule(req)
	done := slotFor(t, plan, "done")
	if done.Status != "SCHEDULED" || done.EventID == nil || *done.EventID != "event-1" || done.Location != "Pitch 2" {
		t.Fatalf("a scheduled session should be shown as it is, got %+v", done)
	}
	// Its Tuesday is taken, so the new session goes to Thursday.
	if fresh := slotFor(t, plan, "new"); fresh.Date != "2026-10-08" {
		t.Fatalf("the scheduled day must not be reused, got %s", fresh.Date)
	}
	if plan.Slots[0].TrainingID != "done" {
		t.Fatal("slots are listed in date order")
	}
}

func TestUnapprovedSessions(t *testing.T) {
	draft := approved("draft", "LOW")
	draft.Status = "DRAFT"

	req := baseRequest(t)
	req.Blocks[0].Sessions = []planSession{draft, approved("ready", "LOW")}
	plan := buildSchedule(req)
	if item := unplacedFor(t, plan, "draft"); item.Reason != "NOT_APPROVED" {
		t.Fatalf("drafts are listed as needing approval, got %+v", item)
	}
	if ready := slotFor(t, plan, "ready"); ready.Date != "2026-10-06" {
		t.Fatalf("a draft must not hold a day by default, got %s", ready.Date)
	}

	req = baseRequest(t)
	req.IncludeUnapproved = true
	req.Blocks[0].Sessions = []planSession{draft, approved("ready", "LOW")}
	plan = buildSchedule(req)
	if blocked := slotFor(t, plan, "draft"); blocked.Status != "BLOCKED" || blocked.Date != "2026-10-06" ||
		!strings.Contains(blocked.Message, "Approve") {
		t.Fatalf("with include_unapproved the draft is placed but blocked, got %+v", blocked)
	}
	if ready := slotFor(t, plan, "ready"); ready.Date != "2026-10-08" {
		t.Fatalf("the approved session follows the draft, got %s", ready.Date)
	}
}

func TestPastDaysAreNotProposed(t *testing.T) {
	req := baseRequest(t)
	req.Now = time.Date(2026, 10, 8, 12, 0, 0, 0, req.Location)
	req.Blocks[0].Sessions = []planSession{approved("a", "LOW")}
	if a := slotFor(t, buildSchedule(req), "a"); a.Date != "2026-10-08" {
		t.Fatalf("Tuesday has passed; Thursday 17:30 is still ahead, got %s", a.Date)
	}
	req.Now = time.Date(2026, 10, 8, 17, 30, 0, 0, req.Location)
	if item := unplacedFor(t, buildSchedule(req), "a"); item.Reason != "NO_TRAINING_DAY" {
		t.Fatalf("a slot starting now is already too late, got %+v", item)
	}
}

func TestUnavailableSessionsAreListed(t *testing.T) {
	req := baseRequest(t)
	cancelled, archived, completed := approved("x", "LOW"), approved("y", "LOW"), approved("z", "LOW")
	cancelled.Status, archived.Status, completed.Status = "CANCELLED", "ARCHIVED", "COMPLETED"
	req.Blocks[0].Sessions = []planSession{cancelled, archived, completed}
	plan := buildSchedule(req)
	if len(plan.Slots) != 0 {
		t.Fatalf("nothing can be placed, got %+v", plan.Slots)
	}
	if unplacedFor(t, plan, "x").Reason != "UNAVAILABLE" || unplacedFor(t, plan, "y").Reason != "UNAVAILABLE" ||
		unplacedFor(t, plan, "z").Reason != "COMPLETED" {
		t.Fatalf("unexpected reasons %+v", plan.Unplaced)
	}
}

func TestEmptyPlanSerialisesAsLists(t *testing.T) {
	plan := buildSchedule(baseRequest(t))
	if plan.Slots == nil || plan.Unplaced == nil || plan.Skipped == nil {
		t.Fatal("empty results must be empty lists, not null")
	}
}
