package curriculum

import (
	"strings"
	"testing"
	"time"

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/training"
)

func validSessionPlan() training.Plan {
	return training.Plan{
		Title: "Receiving on the half-turn", PrimaryObjective: "Receive facing forward", DurationMinutes: 75,
		TrainingLoad: "MEDIUM", PlayerCount: 14, WhyThisSession: "Block 1 of the curriculum.",
		Activities: []training.Activity{{Title: "Rondo", DurationMinutes: 75, Objective: "Open body shape", Setup: "4v2 in 12x12m",
			Equipment: []training.Equipment{{Name: "cone", Quantity: 8}, {Name: "bibs", Quantity: 12}}}},
		Equipment: []training.Equipment{{Name: "cone", Quantity: 8}, {Name: "bibs", Quantity: 12}},
	}
}

func block(title, start, end string) blockInput {
	return blockInput{Title: title, StartDate: start, EndDate: end}
}

func cleaned(t *testing.T, blocks ...blockInput) []blockInput {
	t.Helper()
	for index := range blocks {
		if err := blocks[index].clean(index + 1); err != nil {
			t.Fatalf("block %d: %v", index+1, err)
		}
	}
	return blocks
}

func TestValidateStructure(t *testing.T) {
	start, end := day(t, "2026-10-05"), day(t, "2026-11-15")
	ok := cleaned(t, block("Receiving", "2026-10-05", "2026-10-11"), block("Passing", "2026-10-19", "2026-10-25"))
	if err := validateStructure(start, end, ok); err != nil {
		t.Fatalf("a gap week between blocks is allowed: %v", err)
	}
	outside := cleaned(t, block("Receiving", "2026-10-01", "2026-10-11"))
	if err := validateStructure(start, end, outside); err == nil || !strings.Contains(err.Error(), "outside the curriculum") {
		t.Fatalf("blocks must sit inside the curriculum, got %v", err)
	}
	overlapping := cleaned(t, block("Receiving", "2026-10-05", "2026-10-12"), block("Passing", "2026-10-12", "2026-10-18"))
	if err := validateStructure(start, end, overlapping); err == nil || !strings.Contains(err.Error(), "without overlapping") {
		t.Fatalf("blocks must not overlap, got %v", err)
	}
	reversed := cleaned(t, block("Passing", "2026-10-12", "2026-10-18"), block("Receiving", "2026-10-05", "2026-10-11"))
	if err := validateStructure(start, end, reversed); err == nil {
		t.Fatal("blocks must be in date order")
	}
	if err := validateStructure(start, start.AddDate(0, 0, 400), nil); err == nil || !strings.Contains(err.Error(), "53 weeks") {
		t.Fatalf("very long spans are rejected, got %v", err)
	}
	if err := validateStructure(end, start, nil); err == nil {
		t.Fatal("end before start is rejected")
	}
}

func TestBlockInputValidation(t *testing.T) {
	cases := map[string]blockInput{
		"title is required":  {StartDate: "2026-10-05", EndDate: "2026-10-11"},
		"ends before":        {Title: "x", StartDate: "2026-10-11", EndDate: "2026-10-05"},
		"YYYY-MM-DD":         {Title: "x", StartDate: "5 Oct", EndDate: "2026-10-11"},
		"training_load":      {Title: "x", StartDate: "2026-10-05", EndDate: "2026-10-11", SessionOutlines: []Outline{{Title: "s", TrainingLoad: "MAX"}}},
		"outline 1 title":    {Title: "x", StartDate: "2026-10-05", EndDate: "2026-10-11", SessionOutlines: []Outline{{TrainingLoad: "LOW"}}},
		"technical focus":    {Title: "x", StartDate: "2026-10-05", EndDate: "2026-10-11", TechnicalFocus: strings.Repeat("a", focusMax+1)},
		"success indicators": {Title: "x", StartDate: "2026-10-05", EndDate: "2026-10-11", SuccessIndicators: make13()},
	}
	for want, input := range cases {
		if err := input.clean(1); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("expected an error mentioning %q, got %v", want, err)
		}
	}
	good := blockInput{Title: " Receiving ", StartDate: "2026-10-05", EndDate: "2026-10-11",
		SessionOutlines: []Outline{{Title: "Half-turn", TrainingLoad: " low "}}, SuccessIndicators: []string{" ", "Scans before receiving"}}
	if err := good.clean(1); err != nil {
		t.Fatalf("valid block rejected: %v", err)
	}
	if good.Title != "Receiving" || good.SessionOutlines[0].TrainingLoad != "LOW" || len(good.SuccessIndicators) != 1 {
		t.Fatalf("block not normalised: %+v", good)
	}
}

func make13() []string {
	items := make([]string, 13)
	for index := range items {
		items[index] = "indicator"
	}
	return items
}

func principal(role string) auth.Principal {
	return auth.Principal{UserID: "11111111-1111-4111-8111-111111111111", OrganizationID: "22222222-2222-4222-8222-222222222222", Role: role}
}

func existingBlocks() []Block {
	return []Block{
		{ID: "b1", Sequence: 1, Title: "Receiving", StartDate: "2026-10-05", EndDate: "2026-10-11",
			Sessions: []LinkedSession{{ID: "t1", Status: "SCHEDULED"}}},
		{ID: "b2", Sequence: 2, Title: "Passing", StartDate: "2026-10-12", EndDate: "2026-10-18",
			Sessions: []LinkedSession{{ID: "t2", Status: "APPROVED"}}},
	}
}

func curriculumIn(status string) Curriculum {
	return Curriculum{ID: "c", Title: "Autumn", Status: status, StartDate: "2026-10-05", EndDate: "2026-10-25", Version: 3}
}

func blocksPatch(blocks ...blockInput) *[]blockInput { return &blocks }

func text2(value string) *string { return &value }

func TestPlanEditLifecycleRules(t *testing.T) {
	keep := func() []blockInput {
		return []blockInput{
			{ID: "b1", Title: "Receiving", StartDate: "2026-10-05", EndDate: "2026-10-11"},
			{ID: "b2", Title: "Passing", StartDate: "2026-10-12", EndDate: "2026-10-18"},
		}
	}
	assistant, head := principal("ASSISTANT_COACH"), principal("HEAD_COACH")

	// Text edits on an active curriculum need only training:write.
	edits := keep()
	edits[1].Title = "Passing combinations"
	plan, err := planEdit(assistant, curriculumIn(statusActive), existingBlocks(), patchInput{Title: text2("Autumn plan"), Blocks: &edits})
	if err != nil || plan.structural {
		t.Fatalf("text edits are not structural: %v %+v", err, plan)
	}

	// Moving an unlocked block's dates is structural and needs training:approve.
	moved := keep()
	moved[1].EndDate = "2026-10-20"
	if _, err := planEdit(assistant, curriculumIn(statusActive), existingBlocks(), patchInput{Blocks: &moved}); err == nil || !strings.Contains(err.Error(), "training:approve") {
		t.Fatalf("an assistant cannot restructure an approved plan, got %v", err)
	}
	if plan, err := planEdit(head, curriculumIn(statusActive), existingBlocks(), patchInput{Blocks: &moved}); err != nil || !plan.structural {
		t.Fatalf("a head coach can, got %v", err)
	}

	// A block with a scheduled session keeps its dates while active and cannot be removed at all.
	locked := keep()
	locked[0].EndDate = "2026-10-10"
	if _, err := planEdit(head, curriculumIn(statusActive), existingBlocks(), patchInput{Blocks: &locked}); err == nil || !strings.Contains(err.Error(), "dates are fixed") {
		t.Fatalf("locked block dates are fixed while active, got %v", err)
	}
	if _, err := planEdit(head, curriculumIn(statusDraft), existingBlocks(), patchInput{Blocks: &locked}); err != nil {
		t.Fatalf("a draft may move any block: %v", err)
	}
	if _, err := planEdit(head, curriculumIn(statusDraft), existingBlocks(), patchInput{Blocks: blocksPatch(keep()[1])}); err == nil || !strings.Contains(err.Error(), "Unlink them") {
		t.Fatalf("a block with scheduled sessions cannot be removed, got %v", err)
	}
	plan, err = planEdit(assistant, curriculumIn(statusDraft), existingBlocks(), patchInput{Blocks: blocksPatch(keep()[0])})
	if err != nil || len(plan.removed) != 1 || plan.removed[0].ID != "b2" {
		t.Fatalf("an unlocked block can be removed from a draft: %v %+v", err, plan.removed)
	}

	// Adding a block to a draft is fine for training:write.
	added := append(keep(), blockInput{Title: "Application", StartDate: "2026-10-19", EndDate: "2026-10-25"})
	if plan, err := planEdit(assistant, curriculumIn(statusDraft), existingBlocks(), patchInput{Blocks: &added}); err != nil || !plan.structural {
		t.Fatalf("drafts accept new blocks: %v", err)
	}

	// Unknown or repeated block ids are rejected.
	foreign := keep()
	foreign[1].ID = "elsewhere"
	if _, err := planEdit(head, curriculumIn(statusDraft), existingBlocks(), patchInput{Blocks: &foreign}); err == nil || !strings.Contains(err.Error(), "not part of this curriculum") {
		t.Fatalf("expected an unknown block error, got %v", err)
	}

	// Curriculum dates must still contain every block.
	if _, err := planEdit(head, curriculumIn(statusDraft), existingBlocks(), patchInput{EndDate: text2("2026-10-15")}); err == nil || !strings.Contains(err.Error(), "outside the curriculum") {
		t.Fatalf("shrinking the curriculum past its blocks is rejected, got %v", err)
	}

	for _, status := range []string{statusCompleted, statusArchived} {
		if _, err := planEdit(head, curriculumIn(status), existingBlocks(), patchInput{Title: text2("x")}); err == nil || !strings.Contains(err.Error(), "history") {
			t.Fatalf("%s curricula are read-only, got %v", status, err)
		}
	}
}

func TestConfirmInputValidation(t *testing.T) {
	slot := func(id, start, end string) confirmSlot {
		return confirmSlot{TrainingID: id, StartsAt: start, EndsAt: end}
	}
	a, b := "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	ok := confirmInput{Version: 2, Slots: []confirmSlot{
		slot(a, "2026-10-06T17:30:00+07:00", "2026-10-06T18:45:00+07:00"),
		slot(b, "2026-10-08T17:30:00+07:00", "2026-10-08T18:45:00+07:00"),
	}}
	if err := ok.clean(); err != nil {
		t.Fatalf("valid confirmation rejected: %v", err)
	}
	if _, _, clash := firstOverlap(ok.Slots); clash {
		t.Fatal("separate days do not overlap")
	}
	cases := map[string]confirmInput{
		"version":         {Slots: ok.Slots},
		"between 1":       {Version: 2},
		"repeats":         {Version: 2, Slots: []confirmSlot{ok.Slots[0], ok.Slots[0]}},
		"RFC3339":         {Version: 2, Slots: []confirmSlot{slot(a, "2026-10-06 17:30", "2026-10-06T18:45:00+07:00")}},
		"end after":       {Version: 2, Slots: []confirmSlot{slot(a, "2026-10-06T18:45:00+07:00", "2026-10-06T17:30:00+07:00")}},
		"five hours":      {Version: 2, Slots: []confirmSlot{slot(a, "2026-10-06T08:00:00+07:00", "2026-10-06T18:00:00+07:00")}},
		"training_id":     {Version: 2, Slots: []confirmSlot{slot("x", "2026-10-06T17:30:00+07:00", "2026-10-06T18:45:00+07:00")}},
		"facility_id":     {Version: 2, Slots: []confirmSlot{{TrainingID: a, StartsAt: "2026-10-06T17:30:00+07:00", EndsAt: "2026-10-06T18:45:00+07:00", FacilityID: "pitch"}}},
		"explicit offset": {Version: 2, Slots: []confirmSlot{slot(a, "2026-10-06T17:30:00", "2026-10-06T18:45:00")}},
	}
	for want, input := range cases {
		if err := input.clean(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("expected an error mentioning %q, got %v", want, err)
		}
	}
	clashing := confirmInput{Version: 1, Slots: []confirmSlot{
		slot(a, "2026-10-06T17:30:00+07:00", "2026-10-06T18:45:00+07:00"),
		slot(b, "2026-10-06T11:00:00Z", "2026-10-06T12:00:00Z"), // 18:00 Jakarta time
	}}
	if err := clashing.clean(); err != nil {
		t.Fatal(err)
	}
	if first, second, clash := firstOverlap(clashing.Slots); !clash || first != 0 || second != 1 {
		t.Fatalf("overlap across offsets must be found, got %d %d %t", first, second, clash)
	}
}

func TestChooseCurriculum(t *testing.T) {
	past := Curriculum{ID: "past", StartDate: "2026-01-01", EndDate: "2026-06-30"}
	current := Curriculum{ID: "current", StartDate: "2026-09-01", EndDate: "2026-12-31"}
	next := Curriculum{ID: "next", StartDate: "2027-01-01", EndDate: "2027-06-30"}
	later := Curriculum{ID: "later", StartDate: "2027-07-01", EndDate: "2027-12-31"}
	draft := Curriculum{ID: "draft"}
	if chosen, isDraft := chooseCurriculum([]Curriculum{past, current, next}, &draft, "2026-10-01"); chosen.ID != "current" || isDraft {
		t.Fatalf("the running plan wins, got %s", chosen.ID)
	}
	if chosen, _ := chooseCurriculum([]Curriculum{later, past, next}, nil, "2026-10-01"); chosen.ID != "next" {
		t.Fatalf("otherwise the next to start, got %s", chosen.ID)
	}
	if chosen, _ := chooseCurriculum([]Curriculum{past}, nil, "2026-10-01"); chosen.ID != "past" {
		t.Fatalf("otherwise the most recent, got %s", chosen.ID)
	}
	if chosen, isDraft := chooseCurriculum(nil, &draft, "2026-10-01"); chosen.ID != "draft" || !isDraft {
		t.Fatal("a draft is only a flagged fallback")
	}
	if chosen, _ := chooseCurriculum(nil, nil, "2026-10-01"); chosen != nil {
		t.Fatal("nothing to choose")
	}
}

func TestDefaultSessionsPerWeek(t *testing.T) {
	if got := defaultSessionsPerWeek([]string{"TUESDAY", "thursday", "TUESDAY", "someday"}); got != 2 {
		t.Fatalf("distinct valid days count, got %d", got)
	}
	if got := defaultSessionsPerWeek(nil); got != defaultPerWeek {
		t.Fatalf("no training days falls back to %d, got %d", defaultPerWeek, got)
	}
	days := trainingWeekdays([]string{"monday", "SUNDAY"})
	if !days[time.Monday] || !days[time.Sunday] || len(days) != 2 {
		t.Fatalf("weekday parsing wrong: %v", days)
	}
}
