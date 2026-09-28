package main

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/football-coach-ai/api/internal/store"
)

var opponents = []struct{ name, town string }{
	{"Lembang Highlanders", "Lembang"}, {"Cimahi Rangers", "Cimahi"}, {"Sumedang Tigers", "Sumedang"},
	{"Garut Rovers", "Garut"}, {"Priangan Stars", "Tasikmalaya"}, {"Cianjur Warriors", "Cianjur"},
	{"Subang Falcons", "Subang"}, {"Purwakarta Pioneers", "Purwakarta"}, {"Dago Hill FC", "Bandung"},
	{"Soreang Sharks", "Soreang"}, {"Jatinangor Juniors", "Jatinangor"}, {"Padalarang Panthers", "Padalarang"},
	{"Cileunyi Comets", "Cileunyi"}, {"Ujungberung United", "Bandung"}, {"Banjaran Bulls", "Banjaran"},
	{"Majalaya Mustangs", "Majalaya"},
}

// teamStats are nullable like the columns they fill: nil means "not recorded", which the match
// review reports as a data gap rather than reading as zero.
type teamStats struct {
	possession, xg, ppda                                                            *float64
	shots, onTarget, passes, completed, progressive, finalThird, turnovers, recover *int
	duels, highRegains, counterRegains                                              *int
}

func (st teamStats) recorded() int {
	n := 0
	for _, value := range []bool{st.possession != nil, st.xg != nil, st.ppda != nil, st.shots != nil, st.onTarget != nil,
		st.passes != nil, st.completed != nil, st.progressive != nil, st.finalThird != nil, st.turnovers != nil,
		st.recover != nil, st.duels != nil, st.highRegains != nil, st.counterRegains != nil} {
		if value {
			n++
		}
	}
	return n
}

type statLine struct {
	player                                              *player
	started                                             bool
	minutes, goals, assists                             int
	shots, onTarget, passes, completed, progressive     *int
	dribbles, successful, duels, won, recoveries, inter *int
	tackles, turnovers                                  *int
	subbedAt                                            int
}

type matchEvent struct {
	minute           int
	kind, zone, note string
	player           *player
}

type match struct {
	id, opponent, town, competition, kind, venue, status, location, notes, video string
	day, starts                                                                  time.Time
	scored, conceded                                                             *int
	stats                                                                        teamStats
	version, statsVersion, observations                                          int
	observed                                                                     []string // texts of the coach observations on this match
	detailed                                                                     bool
	lines                                                                        []*statLine
	events                                                                       []matchEvent
}

func (m *match) completed() bool { return m.status == "COMPLETED" }

// end is when the match's calendar booking ends: kick-off plus warm-up, half-time and play.
func (m *match) end(t *team) time.Time {
	return m.starts.Add(time.Duration(t.matchBooking) * time.Minute)
}

func (m *match) outcome() string {
	switch {
	case *m.scored > *m.conceded:
		return "win"
	case *m.scored < *m.conceded:
		return "loss"
	}
	return "draw"
}

func weekdayOffset(day time.Weekday) int { return (int(day) + 6) % 7 }

func (t *team) completedMatches() []*match {
	items := []*match{}
	for _, m := range t.matches {
		if m.completed() {
			items = append(items, m)
		}
	}
	return items
}

// Fixtures ------------------------------------------------------------------------------------

func (s *seeder) seedFixtures() error {
	for teamIndex, t := range s.teams {
		played := []time.Time{}
		for w := 0; w >= -15; w-- {
			if slices.Contains(t.byes, w) {
				continue
			}
			kickoff := s.at(s.week(w).AddDate(0, 0, weekdayOffset(t.matchDay)), t.kickoff)
			if kickoff.Add(time.Duration(t.matchBooking) * time.Minute).After(s.now) {
				continue
			}
			played = append(played, kickoff)
		}
		n := min(len(played), len(t.results))
		for i := n - 1; i >= 0; i-- {
			res := t.results[len(t.results)-1-i]
			m := s.newMatch(t, teamIndex, len(t.matches), played[i], res.kind)
			m.status, m.scored, m.conceded = "COMPLETED", ptr(res.scored), ptr(res.conceded)
			m.stats = s.generateStats(t, res, len(t.matches))
			t.matches = append(t.matches, m)
		}
		completed := t.completedMatches()
		for index, m := range completed {
			if index >= len(completed)-t.sheet {
				m.detailed, m.statsVersion = true, 1
			}
		}
		// The second-latest U14 result was corrected after its review, so that review shows as stale.
		if t.key == "u14" && len(completed) >= 2 {
			completed[len(completed)-2].version = 2
		}
		if len(completed) > 0 && t.stats >= 4 {
			for _, m := range completed[max(0, len(completed)-3):] {
				m.video = "https://example.com/sample-match-video/" + t.key + "-" + date(m.day)
			}
		}
		upcoming := 0
		for w := 0; upcoming < t.future && w <= 8; w++ {
			kickoff := s.at(s.week(w).AddDate(0, 0, weekdayOffset(t.matchDay)), t.kickoff)
			if !kickoff.After(s.now) {
				continue
			}
			kind := "LEAGUE"
			if t.key == "u8" {
				kind = "TOURNAMENT"
			}
			m := s.newMatch(t, teamIndex, len(t.matches), kickoff, kind)
			m.status = "SCHEDULED"
			if t.key == "u12" && upcoming == 1 {
				m.status, m.notes = "POSTPONED", "Sample fixture: postponed because the opponent's pitch is being resurfaced; new date to be confirmed."
			}
			t.matches = append(t.matches, m)
			upcoming++
		}
		if t.key == "u14" {
			kickoff := s.at(s.week(-7).AddDate(0, 0, weekdayOffset(t.matchDay)), t.kickoff)
			m := s.newMatch(t, teamIndex, len(t.matches), kickoff, "LEAGUE")
			m.status, m.notes = "CANCELLED", "Sample fixture: cancelled after the opponent withdrew from the league round."
			t.matches = append(t.matches, m)
		}
		sort.SliceStable(t.matches, func(a, b int) bool { return t.matches[a].starts.Before(t.matches[b].starts) })
		for _, m := range t.matches {
			s.insertMatch(t, m)
		}
	}
	return nil
}

func (s *seeder) newMatch(t *team, teamIndex, index int, kickoff time.Time, kind string) *match {
	opponent := opponents[(teamIndex*5+index)%len(opponents)]
	local := kickoff.In(s.loc)
	m := &match{id: store.NewID(), opponent: opponent.name, town: opponent.town, kind: kind, starts: kickoff, version: 1,
		day:   time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, s.loc),
		notes: "Sample match record for demonstration."}
	switch {
	case kind == "TOURNAMENT" || kind == "CUP":
		m.venue, m.location = "NEUTRAL", "Festival ground, "+opponent.town
	case index%2 == 0:
		m.venue, m.location = "HOME", venue
	default:
		m.venue, m.location = "AWAY", "Lapangan "+opponent.town
	}
	m.competition = map[string]string{
		"LEAGUE": t.competition, "CUP": "Piala Kota Bandung " + t.ageGroup + " (sample)", "FRIENDLY": "Friendly (sample)",
		"TOURNAMENT": t.competition,
	}[kind]
	if t.key == "u12" && kind == "TOURNAMENT" {
		m.competition = "Priangan Cup U12 (sample)"
	}
	return m
}

// generateStats records as much as the team's staff can realistically count: the U10 coach
// counts shots, the U12 staff add possession and passing, the U14 analyst adds progression and
// duels (from the fourth match on), and the U16 analyst adds xG and pressing numbers.
func (s *seeder) generateStats(t *team, res result, index int) teamStats {
	if t.stats == 0 {
		return teamStats{}
	}
	shots := res.scored + s.between(2, 6) + t.stats
	onTarget := min(shots, res.scored+s.between(0, 3))
	st := teamStats{shots: ptr(shots), onTarget: ptr(onTarget)}
	if t.stats == 1 {
		return st
	}
	possession := float64(min(68, max(35, 50+2*(res.scored-res.conceded)+s.between(-6, 6)))) + float64(s.between(0, 9))/10
	base := map[int]int{2: 250, 3: 340, 4: 430}[t.stats]
	passes := int(float64(base)*possession/50) + s.between(-30, 30)
	completed := int(float64(passes) * (0.66 + 0.04*float64(t.stats) + float64(s.between(0, 6))/100))
	st.possession, st.passes, st.completed = &possession, ptr(passes), ptr(completed)
	st.turnovers = ptr(s.between(14, 24) + 2*max(0, res.conceded-res.scored))
	st.recover = ptr(s.between(28, 50))
	if t.stats == 2 {
		return st
	}
	if t.stats >= 4 || index >= 3 {
		st.progressive = ptr(passes*s.between(8, 12)/100 + res.scored)
		st.finalThird = ptr(s.between(18, 40) + 2*res.scored)
	}
	st.duels = ptr(s.between(34, 58))
	if t.stats >= 4 {
		xg := math.Round((0.65*float64(res.scored)+0.09*float64(shots-res.scored)+float64(s.between(0, 30))/100)*100) / 100
		ppda := float64(s.between(70, 135)) / 10
		st.xg, st.ppda = &xg, &ppda
		st.highRegains, st.counterRegains = ptr(s.between(4, 12)), ptr(s.between(3, 9))
	}
	return st
}

func (s *seeder) insertMatch(t *team, m *match) {
	pressing := map[string]any{}
	if m.stats.highRegains != nil {
		pressing["high_regains"], pressing["counterpress_regains"], pressing["ppda"] = *m.stats.highRegains, *m.stats.counterRegains, *m.stats.ppda
	}
	rawPressing, _ := json.Marshal(pressing)
	created := minTime(m.starts.AddDate(0, 0, -14), s.now.AddDate(0, 0, -3))
	updated := created
	if m.completed() {
		updated = s.past(m.starts.Add(time.Duration(t.matchBooking+s.between(60, 600))*time.Minute), m.end(t))
	}
	st := m.stats
	s.exec(`INSERT INTO matches(id,organization_id,team_id,opponent,competition,match_type,starts_at,location,venue,score_for,score_against,
	 formation,possession,shots,shots_on_target,xg,passes,passes_completed,progressive_passes,final_third_entries,turnovers,recoveries,
	 duels_won,pressing_metrics,notes,video_url,status,version,stats_version,created_at,updated_at)
	 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31)`,
		m.id, s.orgID, t.id, m.opponent, m.competition, m.kind, m.starts, m.location, m.venue, m.scored, m.conceded, t.formation,
		st.possession, st.shots, st.onTarget, st.xg, st.passes, st.completed, st.progressive, st.finalThird, st.turnovers, st.recover,
		st.duels, rawPressing, m.notes, m.video, m.status, m.version, m.statsVersion, created, updated)
	s.count("matches", 1)

	// Coaches put fixtures in the calendar too; home matches book the team's pitch.
	eventType := map[string]string{"LEAGUE": "MATCH", "CUP": "MATCH", "INTERNAL": "MATCH", "FRIENDLY": "FRIENDLY", "TOURNAMENT": "TOURNAMENT"}[m.kind]
	var facility *string
	if m.venue == "HOME" {
		facility = ptr(s.facilities[t.facility])
	}
	status, version, description := "CONFIRMED", 1, m.competition+" - "+map[string]string{"HOME": "home", "AWAY": "away", "NEUTRAL": "neutral venue"}[m.venue]
	if m.status == "CANCELLED" || m.status == "POSTPONED" {
		status, version, description = "CANCELLED", 2, m.notes
	}
	s.exec(`INSERT INTO calendar_events(id,organization_id,team_id,facility_id,title,event_type,starts_at,ends_at,timezone,location,
	 description,status,version,created_by,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		store.NewID(), s.orgID, t.id, facility, t.name+" vs "+m.opponent, eventType, m.starts,
		m.starts.Add(time.Duration(t.matchBooking)*time.Minute), timezone, m.location, description, status, version,
		s.users[t.coach], created, created)
	s.count("calendar events", 1)
}

// Player sheets and events ------------------------------------------------------------------------

// Starting positions per format, after the goalkeeper.
var formationSlots = map[int]map[string]int{
	5:  {"DEFENDER": 2, "MIDFIELDER": 1, "FORWARD": 1},
	7:  {"DEFENDER": 2, "MIDFIELDER": 3, "FORWARD": 1},
	9:  {"DEFENDER": 3, "MIDFIELDER": 2, "FORWARD": 3},
	11: {"DEFENDER": 4, "MIDFIELDER": 3, "FORWARD": 3},
}

func (s *seeder) seedMatchDetails() error {
	for _, t := range s.teams {
		completed := t.completedMatches()
		for index, m := range completed {
			if !m.detailed {
				continue
			}
			latest := index == len(completed)-1
			s.buildSheet(t, m, latest)
			s.buildEvents(t, m, latest)
			s.insertDetails(t, m)
		}
	}
	return nil
}

// buildSheet picks a line-up from the fit players (plus, in U14's latest match, the defender who
// was injured in it), shares out the minutes and credits exactly the goals the team scored.
func (s *seeder) buildSheet(t *team, m *match, latest bool) {
	candidates := []*player{}
	for _, p := range t.players {
		if p.fit() || (latest && t.key == "u14" && p.number == 4) {
			candidates = append(candidates, p)
		}
	}
	s.rng.Shuffle(len(candidates), func(i, j int) { candidates[i], candidates[j] = candidates[j], candidates[i] })
	sort.SliceStable(candidates, func(i, j int) bool {
		return latest && t.key == "u14" && candidates[i].number == 4 && candidates[j].number != 4
	})
	slots := map[string]int{"GOALKEEPER": 1}
	for position, count := range formationSlots[t.format] {
		slots[position] = count
	}
	var starters, bench []*player
	for _, p := range candidates {
		if slots[p.position] > 0 {
			slots[p.position]--
			starters = append(starters, p)
		} else {
			bench = append(bench, p)
		}
	}
	length := 2 * t.halfMinutes
	subs := min(len(bench), s.between(3, 5))
	lines := map[*player]*statLine{}
	for _, p := range starters {
		lines[p] = &statLine{player: p, started: true, minutes: length}
		m.lines = append(m.lines, lines[p])
	}
	outfield := []*player{}
	for _, p := range starters {
		if p.position != "GOALKEEPER" {
			outfield = append(outfield, p)
		}
	}
	for index := 0; index < subs; index++ {
		off := outfield[(index*3+1)%len(outfield)]
		if lines[off].subbedAt != 0 {
			continue
		}
		minute := s.between(length/2+5, length-6)
		if latest && t.key == "u14" && index == 0 {
			off, minute = lines[starters[0]].player, length/2+17
		}
		lines[off].minutes, lines[off].subbedAt = minute, minute
		on := bench[index]
		lines[on] = &statLine{player: on, minutes: length - minute, subbedAt: minute}
		m.lines = append(m.lines, lines[on])
	}
	weights := map[string]int{"FORWARD": 6, "MIDFIELDER": 3, "DEFENDER": 1}
	scorers := []*statLine{}
	for _, line := range m.lines {
		for range weights[line.player.position] {
			scorers = append(scorers, line)
		}
	}
	for range *m.scored {
		scorer := pick(s, scorers)
		scorer.goals++
		if s.chance(0.7) {
			for attempt := 0; attempt < 5; attempt++ {
				if helper := pick(s, scorers); helper != scorer {
					helper.assists++
					break
				}
			}
		}
	}
	for _, line := range m.lines {
		s.fillCounts(t, line, length)
	}
}

// fillCounts adds the optional per-player numbers the staff record for this age group, scaled by
// minutes, keeping completed actions within attempts.
func (s *seeder) fillCounts(t *team, line *statLine, length int) {
	if t.stats < 2 {
		return
	}
	share := float64(line.minutes) / float64(length)
	scaled := func(low, high int) int { return int(math.Round(float64(s.between(low, high)) * share)) }
	passRange := map[string][2]int{"GOALKEEPER": {18, 32}, "DEFENDER": {30, 58}, "MIDFIELDER": {34, 66}, "FORWARD": {14, 32}}[line.player.position]
	passes := max(1, scaled(passRange[0], passRange[1]))
	line.passes, line.completed = ptr(passes), ptr(int(float64(passes)*(0.66+float64(s.between(0, 22))/100)))
	shotRange := map[string][2]int{"GOALKEEPER": {0, 0}, "DEFENDER": {0, 1}, "MIDFIELDER": {0, 2}, "FORWARD": {1, 4}}[line.player.position]
	shots := line.goals + scaled(shotRange[0], shotRange[1])
	line.shots, line.onTarget = ptr(shots), ptr(min(shots, line.goals+s.between(0, max(0, shots-line.goals))))
	if t.stats < 3 {
		return
	}
	line.progressive = ptr(scaled(1, 8))
	dribbles := scaled(0, map[string]int{"GOALKEEPER": 0, "DEFENDER": 2, "MIDFIELDER": 4, "FORWARD": 7}[line.player.position])
	line.dribbles, line.successful = ptr(dribbles), ptr(dribbles*s.between(40, 80)/100)
	duels := scaled(2, 12)
	line.duels, line.won = ptr(duels), ptr(duels*s.between(35, 70)/100)
	line.recoveries, line.inter, line.tackles, line.turnovers = ptr(scaled(1, 9)), ptr(scaled(0, 4)), ptr(scaled(0, 5)), ptr(scaled(1, 7))
}

// Pitch zones by third, seen from our goal.
var zones = map[string][]string{
	"ATT": {"ATT_CENTRE", "ATT_CENTRE", "ATT_LEFT", "ATT_RIGHT"},
	"MID": {"MID_CENTRE", "MID_LEFT", "MID_RIGHT"},
	"DEF": {"DEF_CENTRE", "DEF_CENTRE", "DEF_LEFT", "DEF_RIGHT"},
}

// buildEvents tags the match. Goals, goals conceded and substitutions follow the score and the
// sheet exactly; the rest is a plausible count by zone. U14's turnovers cluster in central
// midfield, the pattern its coaches' observations and the sample reviews point to.
func (s *seeder) buildEvents(t *team, m *match, latest bool) {
	length := 2 * t.halfMinutes
	onPitch := []*player{}
	for _, line := range m.lines {
		if line.player.position != "GOALKEEPER" {
			onPitch = append(onPitch, line.player)
		}
	}
	add := func(kind, third string, minute int, p *player, note string) {
		zone := ""
		if third != "" {
			zone = pick(s, zones[third])
		}
		m.events = append(m.events, matchEvent{minute: minute, kind: kind, zone: zone, player: p, note: note})
	}
	minute := func() int { return s.between(2, length-1) }
	for _, line := range m.lines {
		// A goal falls inside the scorer's time on the pitch.
		from, to := 2, length-1
		if line.started && line.subbedAt > 0 {
			to = line.subbedAt - 1
		}
		if !line.started {
			from = line.subbedAt + 1
		}
		for range line.goals {
			add("GOAL", "ATT", s.between(from, max(from, to)), line.player, "")
		}
		if !line.started && line.subbedAt > 0 {
			replaced := ""
			for _, other := range m.lines {
				if other.started && other.subbedAt == line.subbedAt {
					replaced = " for " + other.player.name()
				}
			}
			add("SUBSTITUTION", "", line.subbedAt, line.player, "On"+replaced)
		}
	}
	for index := range *m.conceded {
		note := ""
		if t.key == "u14" && index == 0 && m.outcome() != "win" {
			note = "Counter-attack after a turnover in central midfield."
		}
		add("GOAL_CONCEDED", "DEF", minute(), nil, note)
	}
	if latest && t.key == "u14" {
		for _, line := range m.lines {
			if line.player.number == 4 && line.started {
				add("INJURY", "DEF", line.subbedAt, line.player, "Felt the hamstring while sprinting back; substituted as a precaution.")
			}
		}
	}
	if t.stats < 2 {
		sort.SliceStable(m.events, func(a, b int) bool { return m.events[a].minute < m.events[b].minute })
		return
	}
	turnovers := s.between(4, 8)
	for index := 0; index < turnovers; index++ {
		third := pick(s, []string{"MID", "MID", "DEF", "ATT"})
		var who *player
		if s.chance(0.7) {
			who = pick(s, onPitch)
		}
		m.events = append(m.events, matchEvent{minute: minute(), kind: "TURNOVER", player: who, zone: func() string {
			if t.key == "u14" && index%2 == 0 {
				return "MID_CENTRE"
			}
			return pick(s, zones[third])
		}()})
	}
	for range s.between(3, 6) {
		add("RECOVERY", pick(s, []string{"MID", "DEF"}), minute(), pick(s, onPitch), "")
	}
	for range s.between(2, 5) {
		add("SHOT", "ATT", minute(), pick(s, onPitch), "")
	}
	for range s.between(1, 4) {
		add("SHOT_CONCEDED", "DEF", minute(), nil, "")
	}
	for range s.between(1, 3) {
		add("CHANCE_CREATED", "ATT", minute(), pick(s, onPitch), "")
	}
	for range s.between(0, 2) {
		add("CHANCE_CONCEDED", "DEF", minute(), nil, "")
	}
	for range s.between(1, 3) {
		add("FOUL", pick(s, []string{"MID", "DEF"}), minute(), pick(s, onPitch), "")
	}
	for range s.between(1, 3) {
		add("FOUL_WON", pick(s, []string{"MID", "ATT"}), minute(), pick(s, onPitch), "")
	}
	for range s.between(1, 3) {
		add("SET_PIECE_FOR", "ATT", minute(), nil, "Corner")
	}
	for range s.between(1, 2) {
		add("SET_PIECE_AGAINST", "DEF", minute(), nil, "Corner")
	}
	if s.chance(0.4) {
		add("CARD_YELLOW", "MID", minute(), pick(s, onPitch), "Tactical foul to stop a counter-attack.")
	}
	if t.stats >= 3 {
		for range s.between(2, 5) {
			add("PRESS_WIN", pick(s, []string{"ATT", "MID"}), minute(), pick(s, onPitch), "")
		}
	}
	if s.chance(0.35) {
		add("NOTE", "", t.halfMinutes+s.between(1, 10), nil, "Switched to a compact 1-4-4-2 block after the break.")
	}
	sort.SliceStable(m.events, func(a, b int) bool { return m.events[a].minute < m.events[b].minute })
}

func (s *seeder) insertDetails(t *team, m *match) {
	author := s.users[t.coach]
	if t.key == "u14" || t.key == "u16" {
		author = s.users["andi"]
	}
	for _, line := range m.lines {
		s.exec(`INSERT INTO player_match_stats(id,organization_id,match_id,player_id,started,minutes,goals,assists,shots,shots_on_target,
		 passes,passes_completed,progressive_passes,dribbles,successful_dribbles,duels,duels_won,recoveries,interceptions,tackles,turnovers)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)`,
			store.NewID(), s.orgID, m.id, line.player.id, line.started, line.minutes, line.goals, line.assists, line.shots, line.onTarget,
			line.passes, line.completed, line.progressive, line.dribbles, line.successful, line.duels, line.won, line.recoveries,
			line.inter, line.tackles, line.turnovers)
		s.count("player match stat lines", 1)
	}
	tagged := m.starts.Add(time.Duration(t.matchBooking+s.between(60, 900)) * time.Minute)
	for index, e := range m.events {
		period := "FIRST_HALF"
		if e.minute > t.halfMinutes {
			period = "SECOND_HALF"
		}
		var who *string
		if e.player != nil {
			who = &e.player.id
		}
		s.exec(`INSERT INTO match_events(id,organization_id,match_id,player_id,minute,period,event_type,zone,note,created_by,created_at)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, store.NewID(), s.orgID, m.id, who, e.minute, period, e.kind, e.zone, e.note,
			author, s.past(tagged.Add(time.Duration(index)*time.Second), m.end(t)))
		s.count("match events", 1)
	}
}

// eventCount counts a match's tagged events of one type, optionally in one zone.
func (m *match) eventCount(kind, zone string) int {
	n := 0
	for _, e := range m.events {
		if e.kind == kind && (zone == "" || e.zone == zone) {
			n++
		}
	}
	return n
}

func score(m *match) string { return fmt.Sprintf("%d-%d", *m.scored, *m.conceded) }
