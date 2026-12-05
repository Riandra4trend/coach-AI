package curriculum

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/calendar"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/messages"
)

const (
	maxSlots        = 200
	maxSkipDates    = 366
	maxSlotMinutes  = 300
	otherTeamLabel  = "Booked by another team"
	scheduleWindowX = 2 // days after the curriculum's end that still matter (day-before-match checks)
)

type previewInput struct {
	StartTime         string   `json:"start_time"`
	FacilityID        string   `json:"facility_id"`
	Location          string   `json:"location"`
	SkipDates         []string `json:"skip_dates"`
	IncludeUnapproved bool     `json:"include_unapproved"`
}

type Preview struct {
	CurriculumID     string       `json:"curriculum_id"`
	Version          int          `json:"version"`
	CurriculumStatus string       `json:"curriculum_status"`
	Timezone         string       `json:"timezone"`
	StartTime        string       `json:"start_time"`
	FacilityID       *string      `json:"facility_id"`
	Location         string       `json:"location"`
	CanConfirm       bool         `json:"can_confirm"`
	Notice           string       `json:"notice"`
	Slots            []Slot       `json:"slots"`
	Unplaced         []Unplaced   `json:"unplaced"`
	SkippedDays      []SkippedDay `json:"skipped_days"`
	MatchDays        []MatchDay   `json:"match_days"`
}

// scheduleData is the database state both preview and confirm check against.
type scheduleData struct {
	location     *time.Location
	trainingDays []string
	blocks       []planBlock
	matchDays    map[time.Time][]string
	from, to     time.Time
}

func (s *Service) loadScheduleData(ctx context.Context, tx pgx.Tx, c Curriculum) (scheduleData, error) {
	var data scheduleData
	var err error
	if data.location, err = organizationLocation(ctx, tx); err != nil {
		return data, err
	}
	if err := tx.QueryRow(ctx, `SELECT training_days FROM teams WHERE organization_id=$1 AND id=$2`,
		c.OrganizationID, c.TeamID).Scan(&data.trainingDays); err != nil {
		return data, err
	}
	start, err := parseDate(c.StartDate, "start_date")
	if err != nil {
		return data, err
	}
	end, err := parseDate(c.EndDate, "end_date")
	if err != nil {
		return data, err
	}
	data.from, data.to = dayBounds(start, end.AddDate(0, 0, scheduleWindowX-1), data.location)
	if data.blocks, err = loadPlanBlocks(ctx, tx, c); err != nil {
		return data, err
	}
	fixtures, err := loadFixtures(ctx, tx, c.OrganizationID, c.TeamID, data.from, data.to)
	if err != nil {
		return data, err
	}
	data.matchDays = matchDays(fixtures, data.location)
	return data, nil
}

// loadPlanBlocks reads blocks in order with their linked sessions and any live calendar event.
func loadPlanBlocks(ctx context.Context, tx pgx.Tx, c Curriculum) ([]planBlock, error) {
	rows, err := tx.Query(ctx, `SELECT b.id::text,b.sequence,b.title,b.start_date::text,b.end_date::text,
	 t.id::text,t.title,t.status,t.training_load,t.duration_minutes,
	 e.id::text,e.title,e.event_type,e.facility_id::text,e.location,e.starts_at,e.ends_at
	 FROM curriculum_blocks b
	 LEFT JOIN curriculum_session_templates l ON l.organization_id=b.organization_id AND l.block_id=b.id
	 LEFT JOIN training_sessions t ON t.organization_id=l.organization_id AND t.id=l.training_id
	 LEFT JOIN calendar_events e ON e.organization_id=t.organization_id AND e.training_id=t.id AND e.status<>'CANCELLED'
	 WHERE b.organization_id=$1 AND b.curriculum_id=$2
	 ORDER BY b.sequence,l.outline_index NULLS LAST,l.created_at,t.id`, c.OrganizationID, c.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	blocks := make([]planBlock, 0)
	for rows.Next() {
		var block planBlock
		var startDate, endDate string
		var trainingID, title, status, load, eventID, eventTitle, eventType, facilityID, venue *string
		var duration *int
		var starts, ends *time.Time
		if err := rows.Scan(&block.ID, &block.Sequence, &block.Title, &startDate, &endDate, &trainingID, &title, &status,
			&load, &duration, &eventID, &eventTitle, &eventType, &facilityID, &venue, &starts, &ends); err != nil {
			return nil, err
		}
		if len(blocks) == 0 || blocks[len(blocks)-1].ID != block.ID {
			if block.Start, err = parseDate(startDate, "block start_date"); err != nil {
				return nil, err
			}
			if block.End, err = parseDate(endDate, "block end_date"); err != nil {
				return nil, err
			}
			blocks = append(blocks, block)
		}
		if trainingID == nil {
			continue
		}
		session := planSession{TrainingID: *trainingID, Title: *title, Status: *status, Load: *load, Duration: *duration}
		if eventID != nil {
			session.Event = &calendarEntry{ID: *eventID, Title: *eventTitle, Kind: *eventType, TrainingID: *trainingID,
				FacilityID: value(facilityID), Location: value(venue), Starts: *starts, Ends: *ends}
		}
		current := &blocks[len(blocks)-1]
		current.Sessions = append(current.Sessions, session)
	}
	return blocks, rows.Err()
}

func value(pointer *string) string {
	if pointer == nil {
		return ""
	}
	return *pointer
}

// loadEvents returns live events that overlap the window: the team's own, or those booking a
// facility. Another team's booking is shown only as a busy time, never by its title.
func loadEvents(ctx context.Context, tx pgx.Tx, c Curriculum, facilityID string, from, to time.Time) ([]calendarEntry, error) {
	rows, err := tx.Query(ctx, `SELECT id::text,CASE WHEN team_id=$2 THEN title ELSE '' END,CASE WHEN team_id=$2 THEN event_type ELSE '' END,
	 COALESCE(training_id::text,''),COALESCE(facility_id::text,''),CASE WHEN team_id=$2 THEN location ELSE '' END,starts_at,ends_at,team_id<>$2
	 FROM calendar_events WHERE organization_id=$1 AND status<>'CANCELLED' AND starts_at<$4 AND ends_at>$3
	  AND (($5='' AND team_id=$2) OR facility_id=NULLIF($5,'')::uuid)
	 ORDER BY starts_at,id LIMIT 2000`, c.OrganizationID, c.TeamID, from, to, facilityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]calendarEntry, 0)
	for rows.Next() {
		var item calendarEntry
		if err := rows.Scan(&item.ID, &item.Title, &item.Kind, &item.TrainingID, &item.FacilityID, &item.Location, &item.Starts, &item.Ends, &item.Foreign); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func facilityExists(ctx context.Context, tx pgx.Tx, orgID, id string) error {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM facilities WHERE organization_id=$1 AND id=$2)`, orgID, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return fail(404, messages.CurriculumFacilityNotFound)
	}
	return nil
}

func (in *previewInput) clean() (clock, map[time.Time]bool, error) {
	start, err := parseClock(in.StartTime)
	if err != nil {
		return clock{}, nil, err
	}
	in.FacilityID = strings.TrimSpace(in.FacilityID)
	if in.FacilityID != "" && !auth.ValidID(in.FacilityID) {
		return clock{}, nil, fail(400, messages.CurriculumFacilityIDMustBeFacilityIdentifier)
	}
	if in.Location, err = text(in.Location, 1000, "Location", false); err != nil {
		return clock{}, nil, err
	}
	if len(in.SkipDates) > maxSkipDates {
		return clock{}, nil, fail(400, messages.CurriculumListAtMost366DatesTo)
	}
	skips := map[time.Time]bool{}
	for _, raw := range in.SkipDates {
		day, err := parseDate(raw, "Each skip date")
		if err != nil {
			return clock{}, nil, err
		}
		skips[day] = true
	}
	return start, skips, nil
}

func (s *Service) previewSchedule(w http.ResponseWriter, r *http.Request) {
	var in previewInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	start, skips, err := in.clean()
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var preview Preview
	if s.run(w, r, func(tx pgx.Tx) error {
		ctx := r.Context()
		c, err := loadCurriculum(ctx, tx, chi.URLParam(r, "curriculum"), false)
		if err != nil {
			return err
		}
		if c.Status != statusDraft && c.Status != statusActive {
			return fail(409, messages.CurriculumCompletedAndArchivedCurriculaCannotBe)
		}
		if in.FacilityID != "" {
			if err := facilityExists(ctx, tx, c.OrganizationID, in.FacilityID); err != nil {
				return err
			}
		}
		data, err := s.loadScheduleData(ctx, tx, c)
		if err != nil {
			return err
		}
		days := trainingWeekdays(data.trainingDays)
		if len(days) == 0 {
			return fail(409, messages.CurriculumSetThisTeamSTrainingDays)
		}
		teamEvents, err := loadEvents(ctx, tx, c, "", data.from, data.to)
		if err != nil {
			return err
		}
		var facilityEvents []calendarEntry
		if in.FacilityID != "" {
			if facilityEvents, err = loadEvents(ctx, tx, c, in.FacilityID, data.from, data.to); err != nil {
				return err
			}
		}
		plan := buildSchedule(planRequest{
			Location: data.location, Start: start, TrainingDays: days, SkipDates: skips, MatchDays: data.matchDays,
			TeamEvents: teamEvents, FacilityEvents: facilityEvents, FacilityID: in.FacilityID, Venue: in.Location,
			IncludeUnapproved: in.IncludeUnapproved, Now: s.now(), Blocks: data.blocks,
		})
		preview = Preview{
			CurriculumID: c.ID, Version: c.Version, CurriculumStatus: c.Status, Timezone: data.location.String(),
			StartTime: start.String(), Location: in.Location, Slots: plan.Slots, Unplaced: plan.Unplaced, SkippedDays: plan.Skipped,
			MatchDays: matchDayList(data.matchDays),
		}
		if in.FacilityID != "" {
			preview.FacilityID = &in.FacilityID
		}
		// A CONFLICT slot is an approved session the coach can still move to a free time before
		// confirming, so it counts as schedulable; only its proposed time is taken.
		ready, clashing := 0, 0
		for _, slot := range plan.Slots {
			switch slot.Status {
			case "READY":
				ready++
			case "CONFLICT":
				clashing++
			}
		}
		switch {
		case c.Status != statusActive:
			preview.Notice = "Approve this curriculum before scheduling it. The preview shows how its sessions would fall."
		case ready == 0 && clashing > 0:
			preview.Notice = "Every proposed time overlaps an existing booking. Move the sessions to a free time or day, or choose another start time."
		case ready == 0:
			preview.Notice = "No session is ready to schedule. Link sessions to the blocks and approve them on the Training page."
		}
		preview.CanConfirm = c.Status == statusActive && ready+clashing > 0
		return nil
	}) {
		httpx.JSON(w, 200, preview)
	}
}

// Confirmation -------------------------------------------------------------------

type confirmSlot struct {
	TrainingID string `json:"training_id"`
	StartsAt   string `json:"starts_at"`
	EndsAt     string `json:"ends_at"`
	FacilityID string `json:"facility_id"`
	Location   string `json:"location"`

	starts, ends time.Time
}

type confirmInput struct {
	Version int           `json:"version"`
	Slots   []confirmSlot `json:"slots"`
}

// clean checks each slot on its own; confirmation re-checks everything against the database.
func (in *confirmInput) clean() error {
	if in.Version < 1 {
		return fail(400, messages.CurriculumIncludeCurriculumVersionShownInPreview)
	}
	if len(in.Slots) == 0 || len(in.Slots) > maxSlots {
		return fail(400, fmt.Sprintf(messages.CurriculumSendBetween1AndSlotsTo, maxSlots))
	}
	seen := map[string]bool{}
	for index := range in.Slots {
		slot := &in.Slots[index]
		label := fmt.Sprintf("Slot %d", index+1)
		if !auth.ValidID(slot.TrainingID) {
			return fail(400, fmt.Sprintf(messages.CurriculumNeedsTrainingID, label))
		}
		if seen[slot.TrainingID] {
			return fail(400, fmt.Sprintf(messages.CurriculumRepeatsSessionThatIsAlreadyIn, label))
		}
		seen[slot.TrainingID] = true
		var err error
		if slot.starts, err = time.Parse(time.RFC3339, slot.StartsAt); err != nil {
			return fail(400, fmt.Sprintf(messages.CurriculumStartsAtMustBeRFC3339With, label))
		}
		if slot.ends, err = time.Parse(time.RFC3339, slot.EndsAt); err != nil {
			return fail(400, fmt.Sprintf(messages.CurriculumEndsAtMustBeRFC3339With, label))
		}
		if !slot.ends.After(slot.starts) {
			return fail(400, fmt.Sprintf(messages.CurriculumMustEndAfterItStarts, label))
		}
		if slot.ends.Sub(slot.starts) > maxSlotMinutes*time.Minute {
			return fail(400, fmt.Sprintf(messages.CurriculumCanLastAtMostFiveHours, label))
		}
		slot.FacilityID = strings.TrimSpace(slot.FacilityID)
		if slot.FacilityID != "" && !auth.ValidID(slot.FacilityID) {
			return fail(400, fmt.Sprintf(messages.CurriculumFacilityIDMustBeFacilityIdentifier2, label))
		}
		if slot.Location, err = text(slot.Location, 1000, label+" location", false); err != nil {
			return err
		}
	}
	return nil
}

// firstOverlap finds two requested slots for the same team, or the same facility, that overlap.
func firstOverlap(slots []confirmSlot) (int, int, bool) {
	order := make([]int, len(slots))
	for index := range order {
		order[index] = index
	}
	sort.Slice(order, func(i, j int) bool { return slots[order[i]].starts.Before(slots[order[j]].starts) })
	for i := 1; i < len(order); i++ {
		previous, current := slots[order[i-1]], slots[order[i]]
		if current.starts.Before(previous.ends) {
			return order[i-1], order[i], true
		}
	}
	return 0, 0, false
}

type placedSession struct {
	block   planBlock
	session planSession
}

func (s *Service) confirmSchedule(w http.ResponseWriter, r *http.Request) {
	var in confirmInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if err := in.clean(); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := auth.Current(r.Context())
	events := make([]calendar.Event, 0, len(in.Slots))
	var warnings []string
	if s.run(w, r, func(tx pgx.Tx) error {
		ctx := r.Context()
		c, err := loadCurriculum(ctx, tx, chi.URLParam(r, "curriculum"), true)
		if err != nil {
			return err
		}
		if c.Version != in.Version {
			return fail(409, messages.CurriculumThisCurriculumChangedSincePreviewReload)
		}
		if c.Status != statusActive {
			return fail(409, messages.CurriculumApproveThisCurriculumBeforeSchedulingIt)
		}
		data, err := s.loadScheduleData(ctx, tx, c)
		if err != nil {
			return err
		}
		linked := map[string]placedSession{}
		for _, block := range data.blocks {
			for _, session := range block.Sessions {
				linked[session.TrainingID] = placedSession{block: block, session: session}
			}
		}
		now := s.now()
		for index := range in.Slots {
			slot := &in.Slots[index]
			entry, ok := linked[slot.TrainingID]
			if !ok {
				return fail(400, fmt.Sprintf(messages.CurriculumSlotIsNotSessionOfThis, index+1))
			}
			title, block := entry.session.Title, entry.block
			day := dateOf(slot.starts, data.location)
			when := humanDate(day) + " " + slot.starts.In(data.location).Format("15:04")
			switch entry.session.Status {
			case "APPROVED":
			case "SCHEDULED":
				return fail(409, fmt.Sprintf(messages.CurriculumIsAlreadyScheduledCancelItsCalendar, title))
			case "DRAFT":
				return fail(409, fmt.Sprintf(messages.CurriculumIsNotApprovedYetApproveIt, title))
			default:
				return fail(409, fmt.Sprintf(messages.CurriculumIsAndCannotBeScheduled, title, strings.ToLower(entry.session.Status)))
			}
			if day.Before(block.Start) || day.After(block.End) {
				return fail(409, fmt.Sprintf(messages.CurriculumBelongsToBlockWhichRunsTo,
					title, block.Sequence, humanDate(block.Start), humanDate(block.End)))
			}
			if !slot.starts.After(now) {
				return fail(400, fmt.Sprintf(messages.CurriculumOnWouldStartInPast, title, when))
			}
			if fixtures := data.matchDays[day]; len(fixtures) > 0 {
				return fail(409, fmt.Sprintf(messages.CurriculumFallsOnMatchDayChooseAnother, title, humanDate(day), strings.Join(fixtures, "; ")))
			}
			if loadNote := loadWarnings(planRequest{MatchDays: data.matchDays}, day, entry.session.Load); len(loadNote) > 0 {
				warnings = append(warnings, fmt.Sprintf("%q: %s", title, loadNote[0]))
			}
		}
		if first, second, clash := firstOverlap(in.Slots); clash {
			return fail(409, fmt.Sprintf(messages.CurriculumAndOverlapEachOtherGiveThem,
				linked[in.Slots[first].TrainingID].session.Title, linked[in.Slots[second].TrainingID].session.Title))
		}
		for _, slot := range in.Slots {
			entry := linked[slot.TrainingID]
			when := humanDate(dateOf(slot.starts, data.location)) + " " + slot.starts.In(data.location).Format("15:04")
			if err := checkSlotFree(ctx, tx, c, slot, entry.session.Title, when); err != nil {
				return err
			}
			event, err := s.calendar.CreateEvent(ctx, tx, p, calendar.EventInput{
				TeamID: c.TeamID, TrainingID: slot.TrainingID, FacilityID: slot.FacilityID, Title: entry.session.Title,
				EventType: "TRAINING", StartsAt: slot.starts.In(data.location).Format(time.RFC3339),
				EndsAt: slot.ends.In(data.location).Format(time.RFC3339), Timezone: data.location.String(), Location: slot.Location,
				Description: fmt.Sprintf("Curriculum %q, block %d: %s", c.Title, entry.block.Sequence, entry.block.Title),
			})
			if err != nil {
				// The same mapping the calendar endpoint answers with, so a conflict reads the same here.
				failure := apperr.From(err)
				if failure.Status() >= http.StatusInternalServerError || failure.Kind == apperr.KindCanceled {
					return err
				}
				return fail(failure.Status(), fmt.Sprintf(messages.CurriculumCouldNotScheduleOn, entry.session.Title, when, strings.TrimSuffix(failure.Message, ".")))
			}
			events = append(events, event)
		}
		ids := make([]string, 0, len(events))
		for _, event := range events {
			ids = append(ids, event.ID)
		}
		if _, err := tx.Exec(ctx, `UPDATE curricula SET updated_at=now() WHERE organization_id=$1 AND id=$2`, c.OrganizationID, c.ID); err != nil {
			return err
		}
		return audit(ctx, tx, "curriculum.scheduled", "curriculum", c.ID, map[string]any{"events": ids, "version": c.Version})
	}) {
		if warnings == nil {
			warnings = []string{}
		}
		httpx.JSON(w, 201, map[string]any{"items": events, "warnings": warnings})
	}
}

// checkSlotFree names what a slot collides with. The calendar's exclusion constraints remain the
// guarantee; this only turns a generic conflict into one the coach can act on.
func checkSlotFree(ctx context.Context, tx pgx.Tx, c Curriculum, slot confirmSlot, title, when string) error {
	var other, kind string
	var ownTeam bool
	err := tx.QueryRow(ctx, `SELECT title,event_type,team_id=$2 FROM calendar_events
	 WHERE organization_id=$1 AND status<>'CANCELLED' AND starts_at<$4 AND ends_at>$3
	  AND (team_id=$2 OR facility_id=NULLIF($5,'')::uuid)
	 ORDER BY team_id=$2 DESC,starts_at LIMIT 1`, c.OrganizationID, c.TeamID, slot.starts, slot.ends, slot.FacilityID).Scan(&other, &kind, &ownTeam)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !ownTeam {
		return fail(409, fmt.Sprintf(messages.CurriculumOnFacilityIsAlreadyBookedBy, title, when))
	}
	return fail(409, fmt.Sprintf(messages.CurriculumOnOverlapsOnTeamSCalendar, title, when, other, kind))
}
