package main

import (
	"time"

	"github.com/football-coach-ai/api/internal/store"
	"github.com/football-coach-ai/api/internal/training"
)

type feedback struct {
	attendance, duration, rpe int
	achieved                  bool
	notes                     string
	at                        time.Time
}

// session is one training plan. Sessions with a calendar event have starts and ends; approved
// sessions waiting to be scheduled and drafts only have the day they were planned for.
type session struct {
	id, title, status, origin, createdBy string
	tpl                                  *sessionTemplate
	plan                                 training.Plan
	raw                                  []byte
	day, starts, ends                    time.Time
	createdAt, updatedAt                 time.Time
	version                              int
	eventID, eventStatus                 string
	feedback                             *feedback
	attendance                           map[string]string
}

func (x *session) dated() bool { return x.eventID != "" }

// defaultPools are the sessions a team draws on outside its curriculum blocks.
var defaultPools = map[string][]string{
	"u8":  {"ballmastery", "dribbling", "festival", "coordination", "finishing"},
	"u10": {"ballmastery", "dribbling", "festival", "finishing", "coordination", "defending1v1"},
	"u12": {"receiving", "rondo", "positional", "buildup", "dribbling", "finishing", "wide"},
	"u14": {"rondo", "buildup", "positional", "pressing", "counterpress", "transition", "finishing"},
	"u16": {"positional", "pressing", "counterpress", "transition", "combination", "speed", "conditioning"},
}

var feedbackNotes = []string{
	"Good intensity; the players understood the main idea quickly.",
	"Scanning improved in the positional game, but first touches still went backwards under pressure.",
	"Two players arrived late after school exams, so the session started ten minutes late.",
	"Heavy rain in the second half, so we shortened the final game.",
	"Objective partly achieved: the triggers were clear, but the distances between lines stretched when players tired.",
	"Very hot afternoon; extra water breaks every fifteen minutes.",
	"The players enjoyed the competition and the losing team asked for a rematch.",
	"Too many stoppages; next time set the groups before the session starts.",
	"Great reactions after losing the ball in the rondo. Carry this into the weekend.",
	"The goalkeepers were confident with their distribution today.",
	"Lightning warning at the end, so the reflection happened indoors.",
}

var feedbackNotesID = []string{
	"Anak-anak sangat antusias dan mendapat banyak sentuhan bola.",
	"Hujan deras di akhir sesi, permainan dipersingkat.",
	"Beberapa pemain masih terburu-buru saat 1 lawan 1.",
	"Sesi berjalan baik dan tujuan utama tercapai.",
}

// matchDistance is how many days separate a training day from the next and the previous fixture.
func (t *team) matchDistance(day time.Time) (next, since int) {
	next, since = 99, 99
	for _, m := range t.matches {
		if m.status == "CANCELLED" {
			continue
		}
		gap := daysBetween(day, m.day)
		if gap > 0 && gap < next {
			next = gap
		}
		if gap < 0 && -gap < since {
			since = -gap
		}
	}
	return next, since
}

func daysBetween(from, to time.Time) int {
	a := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	b := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
	return int(b.Sub(a).Hours() / 24)
}

// rotate takes the next template from a pool that suits the team's age group.
func (s *seeder) rotate(t *team, pool []string, rotation *int) *sessionTemplate {
	for attempts := 0; attempts < 2*len(pool); attempts++ {
		tpl := template(pool[*rotation%len(pool)])
		*rotation++
		if tpl.suits(t.ageYears) {
			return tpl
		}
	}
	return template("finishing")
}

// chooseSession follows the academy's session design guide: low load on the last session before
// a match (Friday for U14's Saturday and U16's Sunday matches), recovery the day after a match for
// the oldest group, otherwise the current curriculum block's focus.
func (s *seeder) chooseSession(t *team, day time.Time, b *block, rotation *int) (*sessionTemplate, string) {
	next, since := t.matchDistance(day)
	if (next == 1 || (next == 2 && t.ageYears >= 16)) && t.ageYears >= 10 {
		reason := "The match is tomorrow, so the load stays low."
		if next == 2 {
			reason = "Last session before Sunday's match, so the load stays low."
		}
		if week := daysBetween(s.monday, day) / 7; t.ageYears >= 12 && week%2 == 0 {
			return template("setpieces"), reason
		}
		return template("matchprep"), reason
	}
	if since == 1 && t.ageYears >= 16 {
		return template("recovery"), "The day after the match: recovery for the starters, light work for the rest of the squad."
	}
	if b != nil {
		return s.rotate(t, b.pool, &b.rotation), "Curriculum block: " + b.title + "."
	}
	return s.rotate(t, defaultPools[t.key], rotation), ""
}

func (s *seeder) seedTraining() error {
	for _, t := range s.teams {
		horizon := s.today.AddDate(0, 0, 13)
		if end, ok := s.activeEnd(t); ok {
			horizon = end
		}
		rotation := 0
		planned := []*session{}
		for day := s.week(-15); onOrBefore(day, horizon); day = day.AddDate(0, 0, 1) {
			slot, ok := t.training[day.Weekday()]
			if !ok {
				continue
			}
			b := t.blockOn(day)
			tpl, context := s.chooseSession(t, day, b, &rotation)
			x, err := s.newSession(t, day, tpl, context)
			if err != nil {
				return err
			}
			x.starts = s.at(day, slot)
			x.ends = x.starts.Add(time.Duration(t.duration) * time.Minute)
			planned = append(planned, x)
			if b != nil {
				b.sessions = append(b.sessions, x)
				b.outlines = append(b.outlines, outline{Title: x.title, Objective: tpl.objective, TrainingLoad: tpl.load})
			}
		}
		s.assignStatuses(t, planned)
		t.sessions = planned
		extras, err := s.extraSessions(t)
		if err != nil {
			return err
		}
		for _, x := range append(planned, extras...) {
			s.insertSession(t, x)
		}
		// Two outlines at the end of the active curriculum stay without a session, so the
		// coach can see what "Draft session" produces for an outline.
		for _, c := range s.curricula {
			if c.teamRef == t && c.status == "ACTIVE" {
				last := c.blocks[len(c.blocks)-1]
				for range 2 {
					tpl := s.rotate(t, last.pool, &last.rotation)
					last.outlines = append(last.outlines, outline{Title: tpl.title, Objective: tpl.objective, TrainingLoad: tpl.load})
				}
			}
		}
	}
	return nil
}

func (s *seeder) newSession(t *team, day time.Time, tpl *sessionTemplate, context string) (*session, error) {
	title := tpl.title
	if (t.key == "u10" || t.key == "u12") && tpl.titleID != "" && s.chance(0.4) {
		title = tpl.titleID
	}
	why := tpl.why
	if context != "" {
		why += " " + context
	}
	plan, raw, err := tpl.build(title, t.duration, len(t.fit()), why)
	if err != nil {
		return nil, err
	}
	x := &session{id: store.NewID(), title: title, tpl: tpl, plan: plan, raw: raw, day: day, origin: "COACH_CREATED", createdBy: s.users[t.coach]}
	if tpl.load != "RECOVERY" && tpl.key != "matchprep" && s.chance(0.25) {
		x.origin = "AI_GENERATED"
	}
	if t.helper != t.coach && s.chance(0.3) && (t.helper != "sari" || tpl.key == "speed" || tpl.key == "conditioning" || tpl.key == "recovery") {
		x.createdBy = s.users[t.helper]
	}
	return x, nil
}

// assignStatuses gives every planned session the state a coach's week leaves it in: delivered
// sessions have feedback, the next two weeks are on the calendar, later sessions are approved and
// waiting for the curriculum scheduler, and the last one is still a draft.
func (s *seeder) assignStatuses(t *team, planned []*session) {
	past := []*session{}
	for _, x := range planned {
		if onOrBefore(x.ends, s.now) {
			past = append(past, x)
		}
	}
	special := map[*session]string{}
	nearest := func(daysAgo int) *session {
		var best *session
		for _, x := range past {
			if best == nil || abs(daysBetween(x.day, s.today)-daysAgo) < abs(daysBetween(best.day, s.today)-daysAgo) {
				best = x
			}
		}
		return best
	}
	if len(past) > 0 {
		switch t.key {
		case "u8", "u10", "u12":
			special[nearest(40)] = "rained out"
		case "u16":
			special[nearest(33)] = "called off"
			special[nearest(19)] = "no feedback"
		}
		if t.key == "u12" || t.key == "u14" {
			special[past[len(past)-1]] = "no feedback"
		}
	}
	future := planned[len(past):]
	for index, x := range planned {
		created := x.day.AddDate(0, 0, -s.between(3, 7)).Add(20 * time.Hour)
		if limit := s.now.Add(-time.Hour); created.After(limit) {
			created = limit.Add(-time.Duration(s.between(1, 48)) * time.Hour)
		}
		x.createdAt, x.updatedAt = created, created
		scheduledAt := minTime(created.Add(24*time.Hour), s.now.Add(-30*time.Minute))
		if index < len(past) {
			x.eventID, x.eventStatus = store.NewID(), "CONFIRMED"
			switch special[x] {
			case "rained out":
				// The coach cancelled the calendar event; the approval survives for a later date.
				x.status, x.version, x.eventStatus = "APPROVED", 4, "CANCELLED"
				x.updatedAt = x.starts.Add(-2 * time.Hour)
			case "called off":
				x.status, x.version, x.eventStatus = "CANCELLED", 4, "CANCELLED"
				x.updatedAt = x.starts.Add(-3 * time.Hour)
			case "no feedback":
				x.status, x.version, x.updatedAt = "SCHEDULED", 3, scheduledAt
			default:
				x.status, x.version = "COMPLETED", 4
				s.deliver(t, x)
				x.updatedAt = x.feedback.at
			}
			continue
		}
		position := index - len(past)
		switch {
		case !x.starts.After(s.now.AddDate(0, 0, 14)):
			x.status, x.version, x.eventID, x.eventStatus, x.updatedAt = "SCHEDULED", 3, store.NewID(), "CONFIRMED", scheduledAt
		case position == len(future)-1:
			x.status, x.version = "DRAFT", 1
			x.createdAt = s.now.Add(-time.Duration(s.between(4, 60)) * time.Hour)
			x.updatedAt = x.createdAt
			x.origin = map[bool]string{true: "AI_GENERATED", false: "COACH_CREATED"}[t.key == "u10" || t.key == "u16"]
		default:
			x.status, x.version = "APPROVED", 2
			x.createdAt = s.now.Add(-time.Duration(s.between(30, 140)) * time.Hour)
			x.updatedAt = x.createdAt.Add(12 * time.Hour)
		}
	}
}

// deliver records what happened: per-player attendance for most sessions, and the coach's
// feedback whose head count matches it. Injured and unavailable players are excused.
func (s *seeder) deliver(t *team, x *session) {
	daysAgo := daysBetween(x.day, s.today)
	present := 0
	if s.chance(0.85) {
		x.attendance = map[string]string{}
		for _, p := range t.players {
			status := ""
			switch roll := s.rng.Float64(); {
			case p.status == "INACTIVE" && daysAgo <= 35:
				continue
			case (p.status == "INJURED" || p.status == "REHABILITATION") && daysAgo <= 21:
				status = "EXCUSED"
			case p.status == "UNAVAILABLE" && daysAgo <= 28:
				status = "EXCUSED"
			case roll < 0.84:
				status = "PRESENT"
			case roll < 0.90:
				status = "LATE"
			case roll < 0.95:
				status = "EXCUSED"
			default:
				status = "ABSENT"
			}
			x.attendance[p.id] = status
			if status == "PRESENT" || status == "LATE" {
				present++
			}
		}
	} else {
		present = max(1, t.squadSize()-s.between(1, 3))
	}
	rpe := map[string][2]int{"LOW": {3, 4}, "MEDIUM": {5, 6}, "HIGH": {7, 8}, "RECOVERY": {2, 3}}[x.tpl.load]
	f := &feedback{attendance: present, rpe: s.between(rpe[0], rpe[1]), at: s.past(x.ends.Add(time.Duration(s.between(30, 90))*time.Minute), x.ends)}
	if s.chance(0.1) {
		f.rpe = min(10, f.rpe+1)
	}
	f.duration = max(20, t.duration+pick(s, []int{0, 0, 0, 0, 5, -5, 10, -10}))
	f.achieved = s.chance(0.72)
	if x.tpl.load == "HIGH" {
		f.achieved = s.chance(0.6)
	}
	f.notes = pick(s, feedbackNotes)
	if (t.key == "u10" || t.key == "u12") && s.chance(0.4) {
		f.notes = pick(s, feedbackNotesID)
	}
	x.feedback = f
}

// extraSessions are plans outside the weekly rhythm: a U8 draft that needs more mini goals than
// the store has usable (scheduling it shows the equipment warning), an old archived plan for U14,
// and the assistant's draft that the sample conversation links to.
func (s *seeder) extraSessions(t *team) ([]*session, error) {
	type extra struct {
		key, title, status, origin, why string
		ageHours, version               int
	}
	var items []extra
	switch t.key {
	case "u8":
		items = []extra{{"festival", "Small-sided games festival (3v3 and 4v4)", "DRAFT", "COACH_CREATED", "", 20, 1}}
	case "u14":
		items = []extra{
			{"rondo", "Passing warm-up routine (old version)", "ARCHIVED", "COACH_CREATED", "Replaced by the current activation routine.", 24 * 150, 3},
			{"counterpress", "Counter-press in five seconds after losing the ball", "DRAFT", "AI_GENERATED",
				"In the last match most tagged turnovers happened in central midfield and the goals conceded followed quick counter-attacks.", 40, 1},
		}
	}
	out := []*session{}
	for _, item := range items {
		tpl := template(item.key)
		x, err := s.newSession(t, s.today, tpl, "")
		if err != nil {
			return nil, err
		}
		why := tpl.why
		if item.why != "" {
			why = item.why + " " + tpl.why
		}
		if x.plan, x.raw, err = tpl.build(item.title, t.duration, len(t.fit()), why); err != nil {
			return nil, err
		}
		x.title, x.status, x.origin, x.version = item.title, item.status, item.origin, item.version
		x.createdAt = s.now.Add(-time.Duration(item.ageHours) * time.Hour)
		x.updatedAt = x.createdAt
		x.createdBy = s.users[t.coach]
		if item.origin == "AI_GENERATED" {
			t.assistantDraft = x
		}
		out = append(out, x)
	}
	return out, nil
}

func (s *seeder) insertSession(t *team, x *session) {
	s.exec(`INSERT INTO training_sessions(id,organization_id,team_id,title,primary_objective,duration_minutes,training_load,
	 player_count,origin,status,plan,version,created_by,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		x.id, s.orgID, t.id, x.plan.Title, x.plan.PrimaryObjective, x.plan.DurationMinutes, x.plan.TrainingLoad, x.plan.PlayerCount,
		x.origin, x.status, x.raw, x.version, x.createdBy, x.createdAt, x.updatedAt)
	s.count("training sessions", 1)
	if x.dated() {
		created := minTime(x.createdAt.Add(24*time.Hour), s.now.Add(-30*time.Minute))
		version, updated := 1, created
		if x.eventStatus == "CANCELLED" {
			version, updated = 2, x.updatedAt
		}
		s.exec(`INSERT INTO calendar_events(id,organization_id,team_id,training_id,facility_id,title,event_type,starts_at,ends_at,timezone,
		 location,description,status,version,created_by,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,'TRAINING',$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
			x.eventID, s.orgID, t.id, x.id, s.facilities[t.facility], x.title, x.starts, x.ends, timezone, venue,
			x.plan.PrimaryObjective, x.eventStatus, version, x.createdBy, created, updated)
		s.count("calendar events", 1)
	}
	if f := x.feedback; f != nil {
		s.exec(`INSERT INTO training_feedback(id,organization_id,training_id,attendance,actual_duration,rpe,objective_achieved,notes,created_by,created_at)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, store.NewID(), s.orgID, x.id, f.attendance, f.duration, f.rpe, f.achieved, f.notes, x.createdBy, f.at)
		s.count("training feedback", 1)
	}
	for _, p := range t.players {
		status, ok := x.attendance[p.id]
		if !ok {
			continue
		}
		note := ""
		if status == "EXCUSED" && p.status != "AVAILABLE" {
			note = "Excused: " + map[string]string{"INJURED": "injured", "REHABILITATION": "rehabilitation", "UNAVAILABLE": "unavailable"}[p.status]
		}
		s.exec(`INSERT INTO training_attendance(id,organization_id,training_id,player_id,status,notes) VALUES($1,$2,$3,$4,$5,$6)`,
			store.NewID(), s.orgID, x.id, p.id, status, note)
		s.count("attendance records", 1)
	}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
