package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/football-coach-ai/api/internal/matches"
	"github.com/football-coach-ai/api/internal/store"
)

// note is a coach observation. %s in a player note is replaced with the player's name.
type note struct {
	category, severity, text, author string // author: "coach", "helper" or an account key
	tags                             []string
}

type observationSet struct {
	team, match, players []note
	training             note
}

var observationSets = map[string]observationSet{
	"u8": {
		team: []note{
			{"SOCIAL", "LOW", "All children took a turn in goal at the festival and enjoyed it.", "coach", []string{"festival", "fun"}},
			{"GENERAL", "NORMAL", "Two new children joined the group; buddies helped them settle in.", "coach", []string{"welcome"}},
		},
		training: note{"TECHNICAL", "LOW", "Ball mastery went well; most children can now stop the ball with the sole.", "coach", []string{"ball_mastery"}},
	},
	"u10": {
		team: []note{
			{"TECHNICAL", "NORMAL", "Most players now use both feet in the ball mastery circuit.", "coach", []string{"ball_mastery", "weak_foot"}},
			{"SOCIAL", "NORMAL", "Two players argued about positions; rotating every half helped.", "coach", []string{"team_spirit"}},
			{"GENERAL", "NORMAL", "Very hot afternoon; players needed more water breaks than planned.", "coach", []string{"heat", "hydration"}},
		},
		match: []note{
			{"TACTICAL", "NORMAL", "We scored plenty but left the goalkeeper alone on counter-attacks; somebody must stay behind the ball.", "coach", []string{"rest_defence"}},
		},
		players: []note{
			{"PSYCHOLOGICAL", "LOW", "%s tried many 1v1 moves today and was not afraid to lose the ball. Keep praising it.", "coach", []string{"1v1", "confidence"}},
			{"TECHNICAL", "NORMAL", "%s still turns only onto the right foot; practise turns with the left.", "coach", []string{"weak_foot"}},
		},
		training: note{"TACTICAL", "LOW", "The 3v3 festival worked well, but the pitches were too big for the numbers.", "coach", []string{"session_design"}},
	},
	"u12": {
		team: []note{
			{"TECHNICAL", "NORMAL", "Players are starting to look over the shoulder before receiving; first touches go forward more often.", "coach", []string{"scanning", "receiving"}},
			{"TACTICAL", "HIGH", "In build-up the back three stay too narrow, so the goalkeeper has no safe option on the right.", "helper", []string{"build_up", "width"}},
			{"SOCIAL", "LOW", "Players encouraged each other after mistakes in build-up, as we asked.", "coach", []string{"team_spirit"}},
			{"TACTICAL", "NORMAL", "Pemain sering kehilangan bola saat menerima dengan membelakangi lawan.", "coach", []string{"receiving", "turnovers"}},
		},
		match: []note{
			{"TACTICAL", "NORMAL", "Switching play worked twice in the second half; the far-side winger must stay wide to keep it on.", "helper", []string{"switching_play", "width"}},
			{"PSYCHOLOGICAL", "NORMAL", "After conceding early the team kept trying to play out from the back instead of kicking long.", "coach", []string{"resilience", "build_up"}},
		},
		players: []note{
			{"PSYCHOLOGICAL", "NORMAL", "%s was nervous after an early mistake but recovered well in the second half.", "coach", []string{"confidence"}},
			{"TECHNICAL", "LOW", "%s receives on the back foot much more often now.", "helper", []string{"receiving"}},
		},
		training: note{"TACTICAL", "LOW", "Positional game: the neutrals made it too easy. Limit them to two touches next time.", "helper", []string{"session_design"}},
	},
	"u14": {
		team: []note{
			{"TACTICAL", "HIGH", "Midfielders rarely scan before receiving, so the first touch goes backwards under pressure and we lose the ball in central midfield.", "coach", []string{"receiving", "scanning", "turnovers"}},
			{"TACTICAL", "NORMAL", "The back four held a good line, but the distance to the midfield grew beyond 20 m when we pressed.", "andi", []string{"pressing", "compactness"}},
			{"PHYSICAL", "NORMAL", "Intensity dropped after the 55th minute in the last two matches; the exam week lowered attendance and fitness.", "sari", []string{"fatigue", "load"}},
			{"PSYCHOLOGICAL", "NORMAL", "After conceding, heads went down for about five minutes; the captain needs support to lift the group.", "coach", []string{"resilience", "leadership"}},
			{"SOCIAL", "LOW", "Good communication between the goalkeeper and the centre-backs on goal kicks.", "helper", []string{"communication", "build_up"}},
		},
		match: []note{
			{"TACTICAL", "HIGH", "Most of our turnovers happened in central midfield when receiving with a marker behind; the opponent countered straight away.", "andi", []string{"turnovers", "midfield", "counter_press"}},
			{"TACTICAL", "NORMAL", "The counter-press worked in the first half: we won the ball back quickly several times near their box.", "coach", []string{"counter_press"}},
			{"GENERAL", "LOW", "Warm-up started late because the bus was delayed; shorten the activation when that happens.", "helper", []string{"routine"}},
		},
		players: []note{
			{"TECHNICAL", "LOW", "%s scanned before receiving much more often and played forward through the lines twice.", "coach", []string{"scanning"}},
			{"TACTICAL", "NORMAL", "%s dives into tackles; needs to delay and show the attacker outside.", "helper", []string{"defending", "1v1"}},
			{"SOCIAL", "LOW", "%s organised the back line loudly and was excellent in the air.", "coach", []string{"leadership"}},
		},
		training: note{"TACTICAL", "NORMAL", "Pressing game: the trigger on the back pass is clear now, the trigger on a poor touch is not yet.", "andi", []string{"pressing", "session_design"}},
	},
	"u16": {
		team: []note{
			{"TACTICAL", "NORMAL", "The press is coordinated when the front three curve their runs to cut the passing lane to the pivot.", "andi", []string{"pressing"}},
			{"TACTICAL", "HIGH", "Rest defence left only one centre-back behind the ball twice, and both counter-attacks reached our box.", "coach", []string{"rest_defence", "transition"}},
			{"PHYSICAL", "NORMAL", "Weekly sRPE is at the top of our range; keep Monday as recovery for the starters.", "sari", []string{"load", "recovery"}},
			{"PSYCHOLOGICAL", "LOW", "Strong reaction after going behind; the group kept playing forward.", "coach", []string{"resilience"}},
		},
		match: []note{
			{"TACTICAL", "NORMAL", "High regains came mostly from the left side, where the winger and the full-back pressed together.", "andi", []string{"pressing", "high_regains"}},
			{"GENERAL", "LOW", "Match-day routine went well; everyone arrived on time and warmed up properly.", "helper", []string{"routine"}},
		},
		players: []note{
			{"TECHNICAL", "LOW", "%s delivered three dangerous crosses from the left; keep encouraging early delivery.", "coach", []string{"crossing"}},
			{"PHYSICAL", "NORMAL", "%s reported heavy legs after the double session; reduce volume this week.", "sari", []string{"load", "fatigue"}},
		},
		training: note{"PHYSICAL", "NORMAL", "Repeated-sprint block: quality stayed high for four bouts; the fifth bout dropped off clearly.", "sari", []string{"conditioning"}},
	},
}

func (s *seeder) author(t *team, key string) string {
	switch key {
	case "coach":
		return s.users[t.coach]
	case "helper":
		return s.users[t.helper]
	}
	return s.users[key]
}

func (s *seeder) observe(t *team, n note, playerID, matchID, trainingID *string, at time.Time) {
	s.exec(`INSERT INTO coach_observations(id,organization_id,team_id,player_id,match_id,training_id,category,observation,severity,tags,
	 created_by,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		store.NewID(), s.orgID, t.id, playerID, matchID, trainingID, n.category, n.text, n.severity, n.tags, s.author(t, n.author), at)
	s.count("coach observations", 1)
}

func (s *seeder) seedObservations() error {
	for _, t := range s.teams {
		set := observationSets[t.key]
		for index, n := range set.team {
			s.observe(t, n, nil, nil, nil, s.now.Add(-time.Duration(8+index*17)*24*time.Hour-time.Duration(s.between(1, 10))*time.Hour))
		}
		completed := t.completedMatches()
		for index, m := range completed {
			if !m.detailed && index < len(completed)-2 {
				continue
			}
			after := m.starts.Add(time.Duration(t.matchBooking+s.between(30, 240)) * time.Minute)
			for count := 0; count < min(len(set.match), 1+index%2); count++ {
				n := set.match[(index+count)%len(set.match)]
				if t.key == "u14" && index == len(completed)-1 && count == 0 {
					n = set.match[0]
				}
				s.observe(t, n, nil, &m.id, nil, s.past(after.Add(time.Duration(count)*time.Minute), m.end(t)))
				m.observations++
				m.observed = append(m.observed, n.text)
			}
			// The U14 defender injured in the latest match gets the physio note on that match.
			if t.key == "u14" && index == len(completed)-1 {
				for _, line := range m.lines {
					if line.player.number == 4 {
						s.observe(t, note{"PHYSICAL", "HIGH", line.player.name() + " felt the hamstring while sprinting back; referred to the physio, no training until reviewed.", "sari",
							[]string{"injury", "hamstring"}}, &line.player.id, &m.id, nil, s.past(after.Add(10*time.Minute), m.end(t)))
						m.observations++
					}
				}
			}
		}
		if len(set.players) > 0 {
			for index, p := range t.players {
				if !p.active() || index%3 != 1 {
					continue
				}
				n := set.players[(index/3)%len(set.players)]
				n.text = fmt.Sprintf(n.text, p.name())
				var matchID *string
				at := s.now.Add(-time.Duration(s.between(3, 70)) * 24 * time.Hour)
				if len(completed) > 0 && index%2 == 1 {
					m := completed[len(completed)-1-(index/2)%min(3, len(completed))]
					if m.detailed && playedIn(m, p) {
						matchID, at = &m.id, s.past(m.starts.Add(time.Duration(t.matchBooking+s.between(30, 300))*time.Minute), m.end(t))
						m.observations++
					}
				}
				s.observe(t, n, &p.id, matchID, nil, at)
			}
		}
		if set.training.text != "" {
			for index := len(t.sessions) - 1; index >= 0; index-- {
				if x := t.sessions[index]; x.feedback != nil {
					s.observe(t, set.training, nil, nil, &x.id, s.past(x.feedback.at.Add(5*time.Minute), x.feedback.at))
					break
				}
			}
		}
	}
	return nil
}

func playedIn(m *match, p *player) bool {
	for _, line := range m.lines {
		if line.player == p {
			return true
		}
	}
	return false
}

// Match reviews ------------------------------------------------------------------------------

// seedReviews stores sample reviews shaped exactly like validated model output, built from the
// match's own numbers so every piece of evidence is true of the stored data. U14's second-latest
// review predates a correction to that match, so it is flagged as stale.
func (s *seeder) seedReviews() error {
	for _, key := range []string{"u14", "u16"} {
		t := s.team(key)
		completed := t.completedMatches()
		targets := completed[max(0, len(completed)-1):]
		if key == "u14" && len(completed) >= 2 {
			targets = completed[len(completed)-2:]
		}
		for _, m := range targets {
			if !m.detailed {
				continue
			}
			content := s.reviewContent(t, m)
			inputs := matches.ReviewInputs{
				Language: "en", MatchVersion: m.version, StatsVersion: m.statsVersion, TeamStatsRecorded: m.stats.recorded(),
				PlayerStatLines: len(m.lines), Events: len(m.events), ZonedEvents: zoned(m), MatchObservations: m.observations,
				TeamObservations: len(observationSets[key].team), PreviousMatches: min(5, len(completed)-1), TrainingSessions: s.sessionsBefore(t, m),
			}
			if m.version > 1 {
				inputs.MatchVersion = m.version - 1
			}
			rawContent, _ := json.Marshal(content)
			rawInputs, _ := json.Marshal(inputs)
			s.exec(`INSERT INTO match_reviews(id,organization_id,match_id,content,inputs,model,created_by,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
				store.NewID(), s.orgID, m.id, rawContent, rawInputs, "sample-data (seeded, not generated by Gemini)", s.users["andi"],
				s.past(m.starts.Add(26*time.Hour), m.end(t)))
			s.count("match reviews", 1)
		}
	}
	return nil
}

func zoned(m *match) int {
	n := 0
	for _, e := range m.events {
		if e.zone != "" {
			n++
		}
	}
	return n
}

func (s *seeder) sessionsBefore(t *team, m *match) int {
	n := 0
	for _, x := range t.sessions {
		if x.dated() && x.starts.Before(m.starts) && x.starts.After(m.starts.AddDate(0, 0, -14)) {
			n++
		}
	}
	return n
}

func (s *seeder) reviewContent(t *team, m *match) matches.ReviewContent {
	st := m.stats
	turnovers, central := m.eventCount("TURNOVER", ""), m.eventCount("TURNOVER", "MID_CENTRE")
	conceded := m.eventCount("GOAL_CONCEDED", "")
	c := matches.ReviewContent{
		Summary: fmt.Sprintf("Sample review written by the seed script, not generated by Gemini. %s %s %s against %s. "+
			"The team had %.1f%% possession and %d shots, %d on target. %d of the %d tagged turnovers happened in central midfield.",
			t.name, map[string]string{"win": "won", "loss": "lost", "draw": "drew"}[m.outcome()], score(m), m.opponent,
			*st.possession, *st.shots, *st.onTarget, central, turnovers),
		Strengths: []string{fmt.Sprintf("Passing: %d of %d passes completed (team statistics).", *st.completed, *st.passes)},
		DataGaps:  []string{},
		SourceIDs: []string{},
	}
	if st.highRegains != nil {
		c.Strengths = append(c.Strengths, fmt.Sprintf("Pressing: %d high regains and %d counter-press regains, PPDA %.1f.", *st.highRegains, *st.counterRegains, *st.ppda))
	}
	if presses := m.eventCount("PRESS_WIN", ""); presses > 0 {
		c.Strengths = append(c.Strengths, fmt.Sprintf("%d PRESS_WIN events were tagged, most in the attacking and middle thirds.", presses))
	}
	evidence := []string{fmt.Sprintf("TURNOVER events: %d tagged, %d in MID_CENTRE", turnovers, central)}
	if st.turnovers != nil {
		evidence = append(evidence, fmt.Sprintf("Team turnovers recorded: %d", *st.turnovers))
	}
	// Only an observation about this pattern is evidence for it.
	for _, text := range m.observed {
		if lower := strings.ToLower(text); strings.Contains(lower, "turnover") || strings.Contains(lower, "midfield") {
			evidence = append(evidence, "Coach observation: \""+text+"\"")
			break
		}
	}
	confidence := "MEDIUM"
	if central >= 3 {
		confidence = "HIGH"
	}
	c.Patterns = []matches.Pattern{{Finding: "Possession is lost most often in central midfield.", Evidence: evidence, Confidence: confidence}}
	if conceded > 0 {
		c.Patterns = append(c.Patterns, matches.Pattern{
			Finding:    "Goals conceded followed quick attacks by the opponent.",
			Evidence:   []string{fmt.Sprintf("GOAL_CONCEDED events: %d", conceded), fmt.Sprintf("SHOT_CONCEDED events: %d", m.eventCount("SHOT_CONCEDED", ""))},
			Confidence: "LOW",
		})
	}
	c.DevelopmentAreas = []string{"Scanning before receiving in central midfield", "Immediate reaction after losing the ball"}
	c.RecommendedTrainingFocus = []matches.Focus{
		{Objective: "Counter-press within five seconds after losing the ball", Why: "Addresses the turnovers in central midfield and the counter-attacks that followed."},
		{Objective: "Receive under pressure with an open body shape", Why: "Fewer losses when receiving with a marker behind."},
	}
	if st.xg == nil {
		c.DataGaps = append(c.DataGaps, "Expected goals (xG) is not recorded for this team.")
	}
	if st.highRegains == nil {
		c.DataGaps = append(c.DataGaps, "Pressing metrics (high regains, PPDA) are not recorded, so the press can only be judged from tagged events.")
	}
	if m.observations == 0 {
		c.DataGaps = append(c.DataGaps, "No coach observations were recorded for this match.")
	}
	return c
}

// Player development ---------------------------------------------------------------------------

var goalPool = map[string][]struct {
	title   string
	metrics []string
}{
	"GOALKEEPER": {{"Distribute accurately with the weaker foot", []string{"8 of 10 accurate passes with the weaker foot in the distribution drill", "Uses the weaker foot in matches"}}},
	"DEFENDER": {
		{"Delay and jockey before tackling in 1v1 defending", []string{"Wins more than half of 1v1 duels in training games", "Fewer fouls from diving in"}},
		{"Play forward passes through the first line", []string{"Three line-breaking passes per match"}},
	},
	"MIDFIELDER": {
		{"Scan before receiving in midfield", []string{"Scans before most receptions (coach observation)", "Fewer backward first touches"}},
		{"Arrive in the box to finish", []string{"Two box entries per match"}},
	},
	"FORWARD": {
		{"Time runs in behind to stay onside", []string{"Fewer than two offsides per match", "At least one run in behind every five minutes"}},
		{"Finish with the weaker foot", []string{"Scores with both feet in finishing drills"}},
	},
}

// assessmentDomains lists each domain's criteria in a fixed order: scores are drawn from the
// seeded random source, and map order would make them differ between runs.
func assessmentDomains(p *player) [][2]any {
	technical := []string{"first_touch", "passing", "dribbling", "ball_striking"}
	if p.position == "GOALKEEPER" {
		technical = []string{"handling", "footwork", "distribution", "shot_stopping"}
	}
	return [][2]any{
		{"technical", technical},
		{"tactical", []string{"positioning", "decision_making", "scanning"}},
		{"physical", []string{"speed", "agility", "endurance"}},
		{"psychological", []string{"concentration", "confidence", "resilience"}},
		{"social", []string{"communication", "teamwork"}},
	}
}

// seedDevelopment records assessments (scores 1-5 per domain; the later assessment shows some
// progress) and development goals. Neither can be written in the app yet, so seeded records are
// the only way to see the player page's development sections. U8 has none, to show the empty state.
func (s *seeder) seedDevelopment() error {
	for _, t := range s.teams {
		if t.key == "u8" {
			continue
		}
		rounds := []int{-12, -2}
		if t.key == "u10" {
			rounds = []int{-6}
		}
		for index, p := range t.players {
			if !p.active() {
				continue
			}
			level := s.between(2, 3)
			for round, week := range rounds {
				if t.key == "u12" && round == 0 && index%2 == 0 {
					continue
				}
				raw := map[string][]byte{}
				for _, domain := range assessmentDomains(p) {
					values := map[string]int{}
					for _, criterion := range domain[1].([]string) {
						values[criterion] = min(5, max(1, level+s.between(-1, 1)+round))
					}
					raw[domain[0].(string)], _ = json.Marshal(values)
				}
				notes := pick(s, []string{"Good progress in scanning; next target is passing with the weaker foot.", "Consistent effort in training; needs more confidence in 1v1 duels.",
					"Strong decision making; physical development is the focus this term.", "Improved communication; keep working on the first touch under pressure."})
				s.exec(`INSERT INTO player_assessments(id,organization_id,player_id,assessed_at,assessor_id,technical,tactical,physical,psychological,social,notes)
				 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, store.NewID(), s.orgID, p.id,
					s.at(s.week(week).AddDate(0, 0, 2), clock{17, 30}), s.users[t.coach], raw["technical"], raw["tactical"], raw["physical"],
					raw["psychological"], raw["social"], "Sample assessment. "+notes)
				s.count("player assessments", 1)
			}
			if index%5 == 1 || index%5 == 3 {
				goals := goalPool[p.position]
				for count := 0; count < 1+index%2 && count < len(goals); count++ {
					g := goals[(index+count)%len(goals)]
					status, target := "ACTIVE", s.today.AddDate(0, 0, s.between(20, 80))
					if count == 1 {
						status, target = "ACHIEVED", s.today.AddDate(0, 0, -s.between(5, 25))
					}
					if p.status == "INJURED" || p.status == "REHABILITATION" {
						status = "PAUSED"
					}
					metrics, _ := json.Marshal(g.metrics)
					s.exec(`INSERT INTO player_development_goals(id,organization_id,player_id,title,target_date,status,success_metrics,created_at)
					 VALUES($1,$2,$3,$4,$5::date,$6,$7,$8)`, store.NewID(), s.orgID, p.id, g.title, date(target), status, metrics,
						s.now.AddDate(0, 0, -s.between(30, 80)))
					s.count("development goals", 1)
				}
			}
		}
	}
	return nil
}
