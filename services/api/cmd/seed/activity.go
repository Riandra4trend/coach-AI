package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/store"
	"github.com/football-coach-ai/api/internal/training"
)

// The activity seed gives every screen something to show: five weeks of completed training with
// feedback and attendance (load, attendance and training-balance analytics), the week ahead on the
// calendar, player sheets for every recorded match, an upcoming fixture, a completed curriculum
// linked to past sessions and a draft curriculum to approve and schedule. Numbers come from a fixed
// random source, so two runs produce the same picture.

type seededPlayer struct {
	id       string
	position string
	status   string
}

type seededMatch struct {
	id           string
	starts       time.Time
	scoreFor     int
	scoreAgainst int
}

type seededTeam struct {
	id      string
	seed    teamSeed
	players []seededPlayer
	matches []seededMatch
}

type pastSession struct {
	id   string
	date time.Time
}

type theme struct {
	title     string
	objective string
	load      string
}

// Titles and objectives use the words the training-balance classifier looks for.
var themes = []theme{
	{"Build-up from the back", "Play out from the goalkeeper through the thirds under pressure", "MEDIUM"},
	{"Pressing after losing the ball", "Win the ball back within five seconds of losing it", "HIGH"},
	{"Finishing in and around the box", "Improve shot selection and finishing technique", "MEDIUM"},
	{"1v1 attacking duels", "Beat a defender in 1v1 situations on the wing", "HIGH"},
	{"Transition to attack", "Attack quickly after winning the ball back", "HIGH"},
	{"Receiving under pressure and scanning", "Scan before receiving and turn away from pressure in midfield", "MEDIUM"},
	{"Set pieces: corners and free kicks", "Organise attacking and defending set pieces", "LOW"},
}

var weekdayNames = map[string]time.Weekday{"SUNDAY": time.Sunday, "MONDAY": time.Monday, "TUESDAY": time.Tuesday,
	"WEDNESDAY": time.Wednesday, "THURSDAY": time.Thursday, "FRIDAY": time.Friday, "SATURDAY": time.Saturday}

var recovery = theme{"Recovery and mobility", "Recover after the match with light technical work and mobility", "RECOVERY"}

// date is midnight of the calendar day in loc.
func date(t time.Time, loc *time.Location) time.Time {
	t = t.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}

func at(day time.Time, minutes int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, minutes, 0, 0, day.Location())
}

func dayKey(t time.Time) string { return t.Format("2006-01-02") }

// lastSaturday is the most recent Saturday strictly before today; fixtures are on Saturdays.
func lastSaturday(today time.Time) time.Time {
	back := (int(today.Weekday()) - int(time.Saturday) + 7) % 7
	if back == 0 {
		back = 7
	}
	return today.AddDate(0, 0, -back)
}

func nextWeekday(today time.Time, weekday time.Weekday) time.Time {
	ahead := (int(weekday) - int(today.Weekday()) + 7) % 7
	if ahead == 0 {
		ahead = 7
	}
	return today.AddDate(0, 0, ahead)
}

// samplePlan is a valid plan whose activities add up to the session length.
func samplePlan(th theme, duration, players int) training.Plan {
	main := (duration - 25) / 2
	game := duration - 25 - main
	return training.Plan{
		Title:            th.title + " (sample)",
		PrimaryObjective: th.objective,
		DurationMinutes:  duration,
		TrainingLoad:     th.load,
		PlayerCount:      players,
		WhyThisSession:   "Sample session: part of the demonstration training history for this team.",
		Activities: []training.Activity{
			{Title: "Activation", DurationMinutes: 15, Objective: "Raise intensity and prepare for the main theme",
				Setup: "20x20m grid, groups of four", Rules: []string{"Two touch maximum"},
				CoachingPoints: []string{"Quality of the first touch"}, Progressions: []string{"One touch"}, Regressions: []string{"Free touches"},
				Equipment: []training.Equipment{{Name: "cone", Quantity: 8}, {Name: "football", Quantity: 6}}},
			{Title: th.title + ": main practice", DurationMinutes: main, Objective: th.objective,
				Setup: "Half pitch with two zones", Rules: []string{"Play starts from the coach"},
				CoachingPoints: []string{"Body shape before receiving", "Decide early"}, Progressions: []string{"Add a defender"}, Regressions: []string{"Remove a defender"},
				Equipment: []training.Equipment{{Name: "cone", Quantity: 16}, {Name: "bib", Quantity: 10}, {Name: "football", Quantity: 8}}},
			{Title: "Conditioned game", DurationMinutes: game, Objective: "Apply the theme in a game picture",
				Setup: "Small-sided game on a reduced pitch", Rules: []string{"Goals from the theme count double"},
				CoachingPoints: []string{"Recognise the moment for the theme"}, Progressions: []string{"Limit touches"}, Regressions: []string{"Add a neutral player"},
				Equipment: []training.Equipment{{Name: "bib", Quantity: 12}, {Name: "football", Quantity: 4}}},
			{Title: "Cool-down and reflection", DurationMinutes: 10, Objective: "Recover and review the session",
				Setup: "Group circle", Rules: []string{}, CoachingPoints: []string{"Ask two players what they noticed"},
				Progressions: []string{}, Regressions: []string{}, Equipment: []training.Equipment{}},
		},
		Equipment:      []training.Equipment{{Name: "cone", Quantity: 30}, {Name: "football", Quantity: 16}, {Name: "bib", Quantity: 24}},
		SuccessMetrics: []string{"Players apply the theme in the conditioned game"},
		SourceIDs:      []string{},
	}
}

type activity struct {
	ctx        context.Context
	tx         pgx.Tx
	orgID      string
	userID     string
	facilityID string
	loc        *time.Location
	today      time.Time
	rng        *rand.Rand
}

func (a *activity) insertSession(team seededTeam, th theme, status string, created time.Time) (string, error) {
	if team.seed.ageGroup == "U10" && th.load == "HIGH" {
		th.load = "MEDIUM" // the same cap the AI drafts follow for U10 and younger
	}
	raw, err := json.Marshal(samplePlan(th, team.seed.duration, len(team.players)))
	if err != nil {
		return "", err
	}
	session, err := training.Insert(a.ctx, a.tx, a.orgID, team.id, a.userID, "COACH_CREATED", raw)
	if err != nil {
		return "", fmt.Errorf("training %q: %w", th.title, err)
	}
	_, err = a.tx.Exec(a.ctx, `UPDATE training_sessions SET status=$3,created_at=$4,updated_at=$4 WHERE organization_id=$1 AND id=$2`,
		a.orgID, session.ID, status, created)
	return session.ID, err
}

// insertEvent books the main pitch for training only: the teams' training times never overlap,
// while all three play their fixtures at the same hour at venues of their own.
func (a *activity) insertEvent(team seededTeam, trainingID *string, title, kind string, starts, ends time.Time, description string) error {
	var facility *string
	if trainingID != nil {
		facility = &a.facilityID
	}
	_, err := a.tx.Exec(a.ctx, `INSERT INTO calendar_events(id,organization_id,team_id,training_id,facility_id,title,event_type,
	 starts_at,ends_at,timezone,location,description,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'Bandung',$11,$12)`,
		store.NewID(), a.orgID, team.id, trainingID, facility, title, kind, starts, ends, a.loc.String(), description, a.userID)
	return err
}

// completeSession records what happened: per-player attendance and the coach's feedback.
func (a *activity) completeSession(team seededTeam, trainingID string, load string, ends time.Time) error {
	present := 0
	for _, player := range team.players {
		status := "PRESENT"
		switch roll := a.rng.IntN(100); {
		case player.status == "INJURED":
			status = "EXCUSED"
		case roll < 6:
			status = "ABSENT"
		case roll < 12:
			status = "LATE"
		case roll < 15:
			status = "EXCUSED"
		}
		if status == "PRESENT" || status == "LATE" {
			present++
		}
		if _, err := a.tx.Exec(a.ctx, `INSERT INTO training_attendance(id,organization_id,training_id,player_id,status)
		 VALUES($1,$2,$3,$4,$5)`, store.NewID(), a.orgID, trainingID, player.id, status); err != nil {
			return err
		}
	}
	rpe := map[string]int{"RECOVERY": 3, "LOW": 4, "MEDIUM": 6, "HIGH": 8}[load] + a.rng.IntN(3) - 1
	achieved := a.rng.IntN(4) > 0
	notes := "Sample feedback: players followed the main theme well."
	if !achieved {
		notes = "Sample feedback: the objective was only partly reached; repeat the main practice next week."
	}
	_, err := a.tx.Exec(a.ctx, `INSERT INTO training_feedback(id,organization_id,training_id,attendance,actual_duration,rpe,
	 objective_achieved,notes,created_by,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		store.NewID(), a.orgID, trainingID, present, team.seed.duration-a.rng.IntN(6), rpe, achieved, notes, a.userID, ends.Add(time.Hour))
	return err
}

func (a *activity) playerStats(team seededTeam, match seededMatch) error {
	available := make([]seededPlayer, 0, len(team.players))
	for _, player := range team.players {
		if player.status != "INJURED" {
			available = append(available, player)
		}
	}
	starters := min(11, len(available)-3)
	full := team.seed.matchMinutes
	lineup := available[:min(len(available), starters+3)]
	attackers := make([]int, 0)
	for index, player := range lineup {
		if player.position == "FORWARD" || player.position == "MIDFIELDER" {
			attackers = append(attackers, index)
		}
	}
	goals := make([]int, len(lineup))
	assists := make([]int, len(lineup))
	for goal := 0; goal < match.scoreFor && len(attackers) > 0; goal++ {
		scorer := attackers[a.rng.IntN(len(attackers))]
		goals[scorer]++
		if helper := a.rng.IntN(len(lineup)); helper != scorer && goal > 0 {
			assists[helper]++
		}
	}
	span := func(low, high int) int { return low + a.rng.IntN(high-low+1) }
	for index, player := range lineup {
		minutes := full
		if index >= starters {
			minutes = span(10, full/3)
		}
		scale := func(value int) int { return value * minutes / full }
		var passes, shots, dribbles int
		switch player.position {
		case "GOALKEEPER":
			passes, shots, dribbles = span(15, 25), 0, 0
		case "DEFENDER":
			passes, shots, dribbles = span(25, 45), span(0, 1), span(0, 1)
		case "MIDFIELDER":
			passes, shots, dribbles = span(30, 55), span(0, 2), span(1, 3)
		default:
			passes, shots, dribbles = span(12, 25), span(1, 4), span(2, 5)
		}
		passes = scale(passes)
		shots = max(scale(shots), goals[index])
		onTarget := max(min(shots, span(0, shots)), goals[index])
		duels := scale(span(3, 10))
		turnovers := span(1, 4)
		if player.position == "MIDFIELDER" {
			turnovers = span(3, 7) // the sample story: midfielders lose the ball after receiving
		}
		if _, err := a.tx.Exec(a.ctx, `INSERT INTO player_match_stats(id,organization_id,match_id,player_id,started,minutes,goals,
		 assists,passes,passes_completed,progressive_passes,shots,shots_on_target,dribbles,successful_dribbles,duels,duels_won,
		 recoveries,interceptions,tackles,turnovers) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)`,
			store.NewID(), a.orgID, match.id, player.id, index < starters, minutes, goals[index], assists[index],
			passes, passes*span(70, 90)/100, passes*span(8, 20)/100, shots, onTarget, dribbles, span(0, dribbles),
			duels, span(0, duels), scale(span(1, 7)), scale(span(0, 3)), scale(span(0, 4)), scale(turnovers)); err != nil {
			return err
		}
	}
	return nil
}

type blockSeed struct {
	title, technical, tactical, physical, psychological, social string
	outlines                                                    []theme
}

func (a *activity) insertCurriculum(team seededTeam, title, status string, start time.Time, perWeek int, blocks []blockSeed,
	linked []pastSession) error {
	curriculumID := store.NewID()
	end := start.AddDate(0, 0, 7*len(blocks)-1)
	var approvedBy *string
	var approvedAt *time.Time
	var approvedVersion *int
	if status != "DRAFT" {
		approved, version := start.AddDate(0, 0, -3), 1
		approvedBy, approvedAt, approvedVersion = &a.userID, &approved, &version
	}
	objectives, _ := json.Marshal([]string{"Scan before receiving in midfield", "Win the ball back faster after losing it",
		"Create more final-third entries"})
	if _, err := a.tx.Exec(a.ctx, `INSERT INTO curricula(id,organization_id,team_id,title,description,start_date,end_date,status,
	 development_objectives,origin,version,focus,rationale,notes,sessions_per_week,created_by,approved_by,approved_at,approved_version,created_at)
	 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'COACH_CREATED',1,$10,$11,'Sample curriculum for demonstration.',$12,$13,$14,$15,$16,$17)`,
		curriculumID, a.orgID, team.id, title,
		"Sample curriculum: a weekly progression from receiving and build-up to pressing and finishing.",
		dayKey(start), dayKey(end), status, objectives,
		"Receiving under pressure, build-up and counter-pressing",
		"Recent matches show many midfield turnovers after receiving; the progression starts there.",
		perWeek, a.userID, approvedBy, approvedAt, approvedVersion, start.AddDate(0, 0, -5)); err != nil {
		return err
	}
	for index, block := range blocks {
		blockID := store.NewID()
		blockStart := start.AddDate(0, 0, 7*index)
		outlines := make([]map[string]string, 0, len(block.outlines))
		for _, outline := range block.outlines {
			outlines = append(outlines, map[string]string{"title": outline.title, "objective": outline.objective, "training_load": outline.load})
		}
		rawOutlines, _ := json.Marshal(outlines)
		indicators, _ := json.Marshal([]string{"Players apply the focus in the Saturday match", "Coach rating of 3 or more out of 5"})
		if _, err := a.tx.Exec(a.ctx, `INSERT INTO curriculum_blocks(id,organization_id,curriculum_id,sequence,title,start_date,end_date,
		 technical_focus,tactical_focus,physical_focus,psychological_focus,social_focus,session_outlines,assessment,success_indicators)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
			blockID, a.orgID, curriculumID, index+1, block.title, dayKey(blockStart), dayKey(blockStart.AddDate(0, 0, 6)),
			block.technical, block.tactical, block.physical, block.psychological, block.social, rawOutlines,
			"Observe the focus in the conditioned game at the end of the week.", indicators); err != nil {
			return err
		}
		// Past sessions inside the block fill its outlines in order.
		position := 0
		for _, session := range linked {
			if session.date.Before(blockStart) || !session.date.Before(blockStart.AddDate(0, 0, 7)) || position >= len(block.outlines) {
				continue
			}
			if _, err := a.tx.Exec(a.ctx, `INSERT INTO curriculum_session_templates(id,organization_id,block_id,training_id,outline_index,created_by)
			 VALUES($1,$2,$3,$4,$5,$6)`, store.NewID(), a.orgID, blockID, session.id, position, a.userID); err != nil {
				return err
			}
			position++
		}
	}
	return nil
}

var progression = []blockSeed{
	{"Receiving and scanning", "Receiving across the body", "Support angles in build-up", "Short accelerations",
		"Confidence on the ball under pressure", "Talk before the ball arrives", nil},
	{"Build-up through the thirds", "Passing weight and timing", "Playing through the first line", "Repeated sprints",
		"Patience in possession", "Encourage the next pass", nil},
	{"Counter-pressing", "Tackling technique", "Press within five seconds of losing the ball", "High-intensity intervals",
		"Reacting to mistakes", "Pressing together as a unit", nil},
	{"Final third and finishing", "Finishing with both feet", "Final-third entries and crossing", "Speed endurance",
		"Composure in front of goal", "Celebrate team goals", nil},
}

func blocksWith(perWeek int) []blockSeed {
	blocks := make([]blockSeed, len(progression))
	for index, block := range progression {
		block.outlines = make([]theme, 0, perWeek)
		for slot := 0; slot < perWeek; slot++ {
			block.outlines = append(block.outlines, themes[(index*2+slot)%len(themes)])
		}
		blocks[index] = block
	}
	return blocks
}

func seedActivity(ctx context.Context, tx pgx.Tx, orgID, userID, facilityID string, loc *time.Location, now time.Time,
	teams []seededTeam) error {
	a := &activity{ctx: ctx, tx: tx, orgID: orgID, userID: userID, facilityID: facilityID, loc: loc,
		today: date(now, loc), rng: rand.New(rand.NewPCG(2026, 9))}
	fixture := nextWeekday(a.today, time.Saturday)
	for teamIndex, team := range teams {
		weekdays := map[time.Weekday]bool{}
		for _, day := range team.seed.days {
			weekdays[weekdayNames[day]] = true
		}
		matchDays := map[string]bool{dayKey(fixture): true}
		for _, match := range team.matches {
			matchDays[dayKey(date(match.starts, loc))] = true
			ends := match.starts.Add(time.Duration(team.seed.matchMinutes+30) * time.Minute)
			result := fmt.Sprintf("Sample result: %d-%d.", match.scoreFor, match.scoreAgainst)
			if err := a.insertEvent(team, nil, "Match (sample)", "MATCH", match.starts, ends, result); err != nil {
				return err
			}
			if err := a.playerStats(team, match); err != nil {
				return fmt.Errorf("player stats: %w", err)
			}
		}

		// Five weeks of completed sessions; the first session after a match is a recovery session.
		var past []pastSession
		next := teamIndex * 2
		afterMatch := false
		for day := a.today.AddDate(0, 0, -35); day.Before(a.today); day = day.AddDate(0, 0, 1) {
			if matchDays[dayKey(day)] {
				afterMatch = true
				continue
			}
			if !weekdays[day.Weekday()] {
				continue
			}
			th := themes[next%len(themes)]
			if afterMatch {
				th, afterMatch = recovery, false
			} else {
				next++
			}
			starts := at(day, team.seed.startMinutes)
			ends := starts.Add(time.Duration(team.seed.duration) * time.Minute)
			id, err := a.insertSession(team, th, "COMPLETED", starts.AddDate(0, 0, -4))
			if err != nil {
				return err
			}
			if err := a.insertEvent(team, &id, th.title+" (sample)", "TRAINING", starts, ends, th.objective); err != nil {
				return err
			}
			if err := a.completeSession(team, id, th.load, ends); err != nil {
				return err
			}
			past = append(past, pastSession{id: id, date: day})
		}

		// The coming week is on the calendar; the week after is left free to schedule into.
		for day := a.today.AddDate(0, 0, 1); !day.After(a.today.AddDate(0, 0, 7)); day = day.AddDate(0, 0, 1) {
			if !weekdays[day.Weekday()] || matchDays[dayKey(day)] {
				continue
			}
			th := themes[next%len(themes)]
			next++
			starts := at(day, team.seed.startMinutes)
			id, err := a.insertSession(team, th, "SCHEDULED", a.today.AddDate(0, 0, -2))
			if err != nil {
				return err
			}
			if err := a.insertEvent(team, &id, th.title+" (sample)", "TRAINING", starts,
				starts.Add(time.Duration(team.seed.duration)*time.Minute), th.objective); err != nil {
				return err
			}
		}
		// Approved but not yet on the calendar, to try "Add to calendar".
		if _, err := a.insertSession(team, themes[next%len(themes)], "APPROVED", a.today.AddDate(0, 0, -1)); err != nil {
			return err
		}

		opponent := []string{"Sample Wanderers", "Sample Dynamo", "Sample Spartans"}[teamIndex%3]
		fixtureStart := at(fixture, 15*60)
		if _, err := tx.Exec(ctx, `INSERT INTO matches(id,organization_id,team_id,opponent,competition,match_type,starts_at,
		 location,venue,formation,notes,status) VALUES($1,$2,$3,$4,'Sample League','LEAGUE',$5,'Bandung','HOME','1-4-3-3',
		 'Sample upcoming fixture.','SCHEDULED')`, store.NewID(), orgID, team.id, opponent, fixtureStart); err != nil {
			return err
		}
		if err := a.insertEvent(team, nil, "vs "+opponent+" (sample)", "MATCH", fixtureStart,
			fixtureStart.Add(time.Duration(team.seed.matchMinutes+30)*time.Minute), "Sample upcoming league fixture."); err != nil {
			return err
		}

		for _, observation := range []struct{ category, text, severity string }{
			{"PHYSICAL", "Sample observation: intensity drops noticeably in the last 15 minutes of matches.", "NORMAL"},
			{"TECHNICAL", "Sample observation: weak-foot passing is avoided, which makes build-up predictable.", "NORMAL"},
		} {
			if _, err := tx.Exec(ctx, `INSERT INTO coach_observations(id,organization_id,team_id,category,observation,severity,tags,created_by)
			 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, store.NewID(), orgID, team.id, observation.category, observation.text,
				observation.severity, []string{"sample"}, userID); err != nil {
				return err
			}
		}

		switch team.seed.ageGroup {
		case "U14":
			// A finished four-week curriculum over the last four full weeks, linked to the sessions it covered.
			start := nextWeekday(a.today, time.Monday).AddDate(0, 0, -28)
			if err := a.insertCurriculum(team, "Sample: receiving to finishing (completed)", "COMPLETED", start,
				len(team.seed.days), blocksWith(len(team.seed.days)), past); err != nil {
				return fmt.Errorf("completed curriculum: %w", err)
			}
			tuesday := nextWeekday(a.today, time.Tuesday)
			if err := a.insertEvent(team, nil, "Video review of the last match (sample)", "VIDEO_SESSION",
				at(tuesday, 17*60+30), at(tuesday, 18*60+15), "Sample: clips of midfield turnovers after receiving."); err != nil {
				return err
			}
		case "U12":
			// A draft for the coming month: approve it, draft its sessions, then schedule it.
			if err := a.insertCurriculum(team, "Sample: next month's plan (draft)", "DRAFT",
				nextWeekday(a.today, time.Monday).AddDate(0, 0, 7), len(team.seed.days), blocksWith(len(team.seed.days)), nil); err != nil {
				return fmt.Errorf("draft curriculum: %w", err)
			}
		}
	}
	return nil
}
