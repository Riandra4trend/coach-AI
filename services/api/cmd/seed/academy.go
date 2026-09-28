package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/football-coach-ai/api/internal/store"
)

// account is a staff member or family account. Each role sees the application differently, so
// signing in as each one (development sign-in, by email) shows the authorization rules at work.
type account struct {
	key, name, email, role string
	teams                  []string // team keys; roles that see every team leave this empty
}

var accounts = []account{
	{"director", "Hendra Gunawan", "hendra.gunawan@garuda-academy.test", "TECHNICAL_DIRECTOR", nil},
	{"admin", "Maya Kusuma", "maya.kusuma@garuda-academy.test", "ACADEMY_ADMIN", nil},
	{"rizky", "Rizky Pratama", "rizky.pratama@garuda-academy.test", "HEAD_COACH", []string{"u14", "u16"}},
	{"dewi", "Dewi Lestari", "dewi.lestari@garuda-academy.test", "HEAD_COACH", []string{"u8", "u10", "u12"}},
	{"budi", "Budi Santoso", "budi.santoso@garuda-academy.test", "ASSISTANT_COACH", []string{"u12", "u14"}},
	{"andi", "Andi Wijaya", "andi.wijaya@garuda-academy.test", "ANALYST", []string{"u14", "u16"}},
	{"sari", "Sari Wulandari", "sari.wulandari@garuda-academy.test", "STRENGTH_COACH", []string{"u14", "u16"}},
	{"joko", "Joko Susilo", "joko.susilo@garuda-academy.test", "TEAM_MANAGER", []string{"u10", "u12"}},
	{"fajar", "Fajar Nugroho", "fajar.nugroho@garuda-academy.test", "PLAYER", nil},
	{"ratna", "Ratna Sari", "ratna.sari@garuda-academy.test", "PARENT", nil},
}

// result is one played match, from our side.
type result struct {
	scored, conceded int
	kind             string
}

func r(scored, conceded int, kind ...string) result {
	out := result{scored: scored, conceded: conceded, kind: "LEAGUE"}
	if len(kind) > 0 {
		out.kind = kind[0]
	}
	return out
}

type teamSpec struct {
	key, name, ageGroup, level, formation, philosophy string
	format, squad, duration                           int
	training                                          map[time.Weekday]clock
	facility                                          string
	matchDay                                          time.Weekday
	kickoff                                           clock
	// halfMinutes is playing time per half; the calendar books warm-up and half-time around it.
	halfMinutes, matchBooking int
	// stats is how much of each match the staff record, from 0 (the result only) to 4
	// (team, pressing and player numbers with zone-tagged events).
	stats           int
	coach, helper   string   // head coach and the second staff member who writes plans
	competition     string   // league name
	results         []result // past results, oldest first
	byes            []int    // past week offsets without a fixture
	future          int      // upcoming fixtures
	injuries        map[int][2]string
	ageYears, sheet int // sheets: how many recent matches have a player sheet and tagged events
}

var teamSpecs = []teamSpec{
	{
		key: "u8", name: "U8 Garuda", ageGroup: "U8", level: "Grassroots", formation: "1-2-1-1", format: 5, squad: 10, ageYears: 8,
		philosophy: "Sample philosophy: fun first. Every child plays every position including goalkeeper, touches the ball as often as possible and learns to dribble with confidence.",
		training:   map[time.Weekday]clock{time.Wednesday: {15, 30}, time.Saturday: {7, 0}}, duration: 60, facility: "pitch_b",
		matchDay: time.Sunday, kickoff: clock{7, 30}, halfMinutes: 15, matchBooking: 150, stats: 0,
		coach: "dewi", helper: "dewi", competition: "Bandung Grassroots Festival (sample)",
		results: []result{r(3, 2, "TOURNAMENT"), r(1, 4, "TOURNAMENT"), r(5, 5, "TOURNAMENT"), r(2, 1, "TOURNAMENT"), r(4, 3, "TOURNAMENT"), r(2, 2, "TOURNAMENT")},
		byes:    []int{-14, -12, -10, -8, -6, -4, -2}, future: 2,
	},
	{
		key: "u10", name: "U10 Garuda", ageGroup: "U10", level: "Foundation", formation: "1-2-3-1", format: 7, squad: 12, ageYears: 10,
		philosophy: "Sample philosophy: master the ball, win your 1v1s and enjoy small-sided games. Positions rotate every half so players understand the whole pitch.",
		training:   map[time.Weekday]clock{time.Tuesday: {15, 30}, time.Thursday: {15, 30}}, duration: 60, facility: "pitch_b",
		matchDay: time.Sunday, kickoff: clock{9, 30}, halfMinutes: 20, matchBooking: 60, stats: 1, sheet: 3,
		coach: "dewi", helper: "dewi", competition: "Bandung Junior League U10 (sample)",
		results: []result{r(6, 3), r(3, 5), r(4, 4, "FRIENDLY"), r(5, 2), r(2, 4), r(7, 3), r(3, 3), r(4, 2), r(1, 3), r(5, 4)},
		byes:    []int{-13, -9, -5}, future: 4,
		injuries: map[int][2]string{11: {"UNAVAILABLE", "Away on a family holiday until next week."}},
	},
	{
		key: "u12", name: "U12 Garuda", ageGroup: "U12", level: "Development", formation: "1-3-2-3", format: 9, squad: 16, ageYears: 12,
		philosophy: "Sample philosophy: play out from the back with a scanning habit, support the ball at angles and attack space quickly. Mistakes in build-up are part of learning.",
		training:   map[time.Weekday]clock{time.Tuesday: {16, 45}, time.Thursday: {16, 45}}, duration: 75, facility: "pitch_b",
		matchDay: time.Sunday, kickoff: clock{7, 30}, halfMinutes: 25, matchBooking: 80, stats: 2, sheet: 4,
		coach: "dewi", helper: "budi", competition: "West Java Youth League U12 (sample)",
		results: []result{r(4, 2), r(2, 3), r(2, 2), r(3, 1), r(1, 4, "TOURNAMENT"), r(5, 3), r(3, 3), r(2, 1), r(2, 3), r(4, 1), r(3, 2), r(1, 1)},
		byes:    []int{-11, -6}, future: 4,
		injuries: map[int][2]string{14: {"INJURED", "Sprained wrist in a fall at school; cleared for light running only."}},
	},
	{
		key: "u14", name: "U14 Garuda", ageGroup: "U14", level: "Development", formation: "1-4-3-3", format: 11, squad: 20, ageYears: 14,
		philosophy: "Sample philosophy: build from the back, create overloads in midfield, press immediately after losing the ball and recover into a compact mid-block.",
		training:   map[time.Weekday]clock{time.Monday: {16, 0}, time.Wednesday: {16, 0}, time.Friday: {16, 0}}, duration: 90, facility: "main",
		matchDay: time.Saturday, kickoff: clock{8, 0}, halfMinutes: 35, matchBooking: 100, stats: 3, sheet: 6,
		coach: "rizky", helper: "budi", competition: "West Java Youth League U14 (sample)",
		results: []result{r(1, 3), r(0, 2), r(1, 1), r(1, 2), r(2, 1, "FRIENDLY"), r(2, 2), r(3, 1), r(1, 2), r(2, 0), r(3, 2), r(1, 1), r(2, 1), r(3, 1)},
		byes:    []int{-7}, future: 4,
		injuries: map[int][2]string{
			4:  {"INJURED", "Hamstring strain in the last match; physio review on Friday, expected back in about two weeks."},
			18: {"REHABILITATION", "Returning from an ankle sprain: individual running programme, no contact until cleared."},
		},
	},
	{
		key: "u16", name: "U16 Garuda", ageGroup: "U16", level: "Elite", formation: "1-4-3-3", format: 11, squad: 22, ageYears: 16,
		philosophy: "Sample philosophy: dominate the ball through positional play, press high on clear triggers and attack transitions within five seconds. Players own their weekly load data.",
		training:   map[time.Weekday]clock{time.Monday: {18, 0}, time.Tuesday: {18, 0}, time.Thursday: {18, 0}, time.Friday: {18, 0}},
		duration:   90, facility: "main",
		matchDay: time.Sunday, kickoff: clock{15, 30}, halfMinutes: 40, matchBooking: 105, stats: 4, sheet: 6,
		coach: "rizky", helper: "sari", competition: "Piala Priangan U16 (sample)",
		results: []result{r(3, 1), r(2, 0), r(1, 1), r(4, 2), r(0, 1, "CUP"), r(2, 1), r(3, 0), r(2, 2, "FRIENDLY"), r(1, 0), r(1, 2), r(3, 1), r(0, 2), r(2, 1)},
		byes:    []int{-9}, future: 4,
		injuries: map[int][2]string{
			13: {"INJURED", "Knee contusion; ice and rest, reassess in one week."},
			19: {"UNAVAILABLE", "School examinations this month; attends Friday sessions only."},
			17: {"INACTIVE", "Moved to another city with his family; kept on the list for the season record."},
		},
	},
}

type player struct {
	id, first, last, position, foot, status, notes string
	number                                         int
	born                                           time.Time
}

func (p *player) name() string { return p.first + " " + p.last }

// fit is whether the player can train and play today; inactive players have left the squad.
func (p *player) fit() bool { return p.status == "AVAILABLE" }

func (p *player) active() bool { return p.status != "INACTIVE" }

type team struct {
	teamSpec
	id       string
	players  []*player
	matches  []*match
	sessions []*session
	blocks   []*block // blocks of committed (ACTIVE or COMPLETED) curricula, oldest first
	// assistantDraft is the AI-drafted session the sample conversation links to.
	assistantDraft *session
}

func (t *team) days() []string {
	names := make([]string, 0, len(t.training))
	for day := time.Monday; ; day = (day + 1) % 7 {
		if _, ok := t.training[day]; ok {
			names = append(names, strings.ToUpper(day.String()))
		}
		if day == time.Sunday {
			break
		}
	}
	return names
}

func (t *team) fit() []*player {
	items := make([]*player, 0, len(t.players))
	for _, p := range t.players {
		if p.fit() {
			items = append(items, p)
		}
	}
	return items
}

func (t *team) squadSize() int {
	n := 0
	for _, p := range t.players {
		if p.active() {
			n++
		}
	}
	return n
}

func (s *seeder) team(key string) *team {
	for _, t := range s.teams {
		if t.key == key {
			return t
		}
	}
	panic("unknown team " + key)
}

// Academy -----------------------------------------------------------------------------------

func (s *seeder) seedAcademy() error {
	owner := s.users["owner"]
	s.exec(`INSERT INTO organizations(id,name,timezone) VALUES($1,$2,$3)`, s.orgID, organizationName, timezone)
	s.exec(`INSERT INTO memberships(organization_id,user_id,role) VALUES($1,$2,'OWNER')`, s.orgID, owner)
	for _, a := range accounts {
		s.exec(`INSERT INTO memberships(organization_id,user_id,role) VALUES($1,$2,$3)`, s.orgID, s.users[a.key], a.role)
	}
	s.count("staff and family accounts", len(accounts)+1)
	academyID := store.NewID()
	s.exec(`INSERT INTO academies(id,organization_id,name,location) VALUES($1,$2,$3,$4)`,
		academyID, s.orgID, "Garuda Academy (sample)", "Bandung, West Java, Indonesia")
	facilities := []struct {
		key, name, location string
		capacity            int
	}{
		{"main", "Garuda Main Pitch (sample)", "Garuda Academy, Bandung - natural grass, 11v11", 2},
		{"pitch_b", "Garuda Pitch B (sample)", "Garuda Academy, Bandung - artificial turf, 9v9", 1},
		{"futsal", "Indoor futsal court (sample)", "Garuda Academy sports hall", 1},
		{"gym", "Strength and conditioning gym (sample)", "Garuda Academy sports hall", 1},
		{"video", "Video analysis room (sample)", "Garuda Academy clubhouse", 1},
	}
	for _, f := range facilities {
		s.facilities[f.key] = store.NewID()
		s.exec(`INSERT INTO facilities(id,organization_id,name,location,capacity) VALUES($1,$2,$3,$4,$5)`,
			s.facilities[f.key], s.orgID, f.name, f.location, f.capacity)
	}
	s.count("facilities", len(facilities))
	// Broken items do not count as available when a session is scheduled, so a plan needing six
	// mini goals produces an equipment warning: four are usable.
	equipment := []struct {
		name      string
		quantity  int
		condition string
		location  string
	}{
		{"football", 48, "GOOD", "Equipment store"}, {"football", 12, "FAIR", "Equipment store"},
		{"cone", 80, "GOOD", "Equipment store"}, {"flat marker", 60, "GOOD", "Equipment store"},
		{"bib", 40, "GOOD", "Kit room"}, {"mini goal", 4, "GOOD", "Pitch B shed"}, {"mini goal", 2, "BROKEN", "Pitch B shed"},
		{"pole", 16, "GOOD", "Equipment store"}, {"full-size goal", 2, "GOOD", "Main pitch"},
		{"agility ladder", 3, "FAIR", "Gym"}, {"mini hurdle", 12, "GOOD", "Gym"}, {"rebounder", 2, "GOOD", "Pitch B shed"},
		{"medicine ball", 6, "GOOD", "Gym"}, {"goalkeeper gloves", 6, "FAIR", "Kit room"}, {"first aid kit", 3, "GOOD", "Clubhouse"},
	}
	for _, item := range equipment {
		s.exec(`INSERT INTO equipment_inventory(id,organization_id,name,quantity,condition,location) VALUES($1,$2,$3,$4,$5,$6)`,
			store.NewID(), s.orgID, item.name, item.quantity, item.condition, item.location)
	}
	s.count("equipment items", len(equipment))
	for _, spec := range teamSpecs {
		t := &team{teamSpec: spec, id: store.NewID()}
		s.teams = append(s.teams, t)
		s.exec(`INSERT INTO teams(id,organization_id,academy_id,name,age_group,level,season,formation,philosophy,training_days,
		 duration_minutes) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			t.id, s.orgID, academyID, t.name, t.ageGroup, t.level, "2026/2027", t.formation, t.philosophy, t.days(), t.duration)
		s.exec(`INSERT INTO team_assignments(organization_id,user_id,team_id) VALUES($1,$2,$3)`, s.orgID, owner, t.id)
	}
	for _, a := range accounts {
		for _, key := range a.teams {
			s.exec(`INSERT INTO team_assignments(organization_id,user_id,team_id) VALUES($1,$2,$3)`, s.orgID, s.users[a.key], s.team(key).id)
		}
	}
	s.count("teams", len(s.teams))
	return nil
}

// Squads ------------------------------------------------------------------------------------

var firstNames = []string{
	"Aditya", "Agus", "Ahmad", "Akbar", "Aldi", "Alif", "Andika", "Arief", "Arya", "Aryo", "Bayu", "Bima", "Bintang",
	"Candra", "Dafa", "Danu", "Dimas", "Dion", "Eko", "Evan", "Fadil", "Fahri", "Faisal", "Farel", "Farhan", "Fikri",
	"Galih", "Gibran", "Gilang", "Hafiz", "Haikal", "Hanif", "Ikhsan", "Ilham", "Iqbal", "Irfan", "Jordi", "Kenzo",
	"Kevin", "Lukas", "Luthfi", "Malik", "Marcel", "Nabil", "Nando", "Naufal", "Nico", "Oka", "Omar", "Pandu",
	"Putra", "Raditya", "Rafi", "Raka", "Rama", "Rangga", "Rehan", "Reza", "Rifki", "Rizal", "Satria", "Stefan",
	"Sultan", "Taufik", "Tegar", "Teguh", "Umar", "Valdo", "Wahyu", "Wisnu", "Yoga", "Yudha", "Yusuf", "Zaki",
	"Zidan", "Zulfan", "Bagus", "Daniel", "Elang", "Hendro",
}

var lastNames = []string{
	"Pratama", "Saputra", "Wijaya", "Santoso", "Hidayat", "Kurniawan", "Setiawan", "Siregar", "Nasution", "Harahap",
	"Simanjuntak", "Lubis", "Ramadhan", "Firmansyah", "Permana", "Suryadi", "Hakim", "Maulana", "Gunawan", "Hermawan",
	"Sutrisno", "Wibowo", "Purnomo", "Syahputra", "Anggara", "Prasetyo", "Hutapea", "Tanjung", "Rahman", "Fauzi",
	"Suganda", "Nurdin", "Iskandar", "Hasibuan", "Manurung", "Situmorang", "Wardana", "Mahendra", "Susanto",
	"Ardiansyah", "Budiman", "Hartono", "Sulaiman", "Tambunan", "Kusuma", "Halim", "Nugraha", "Supriadi",
}

// Shirt numbers by position, in the order a squad fills them.
var shirtNumbers = map[string][]int{
	"GOALKEEPER": {1, 12, 23},
	"DEFENDER":   {2, 3, 4, 5, 15, 16, 17},
	"MIDFIELDER": {6, 8, 10, 14, 18, 19, 20},
	"FORWARD":    {7, 9, 11, 13, 21},
}

// squadPositions spreads a squad over the positions its format needs.
func squadPositions(format, size int) map[string]int {
	switch format {
	case 5:
		return map[string]int{"GOALKEEPER": 2, "DEFENDER": 3, "MIDFIELDER": 3, "FORWARD": 2}
	case 7:
		return map[string]int{"GOALKEEPER": 2, "DEFENDER": 4, "MIDFIELDER": 3, "FORWARD": 3}
	case 9:
		return map[string]int{"GOALKEEPER": 2, "DEFENDER": 5, "MIDFIELDER": 5, "FORWARD": 4}
	}
	if size >= 22 {
		return map[string]int{"GOALKEEPER": 3, "DEFENDER": 7, "MIDFIELDER": 7, "FORWARD": 5}
	}
	return map[string]int{"GOALKEEPER": 2, "DEFENDER": 7, "MIDFIELDER": 7, "FORWARD": 4}
}

// linkedPlayers are the squad members that the PLAYER and PARENT accounts are linked to.
var linkedPlayers = map[string]struct{ first, last, position, account string }{
	"u14": {"Fajar", "Nugroho", "FORWARD", "fajar"},
	"u10": {"Arkan", "Saputra", "MIDFIELDER", "ratna"},
}

var playerNotes = map[string][]string{
	"GOALKEEPER": {"Brave on crosses; working on distribution with the weaker foot.", "Good shot-stopper; needs to organise the back line more loudly."},
	"DEFENDER":   {"Reads the game well; can step into midfield with the ball.", "Quick recovery runs; working on body shape when defending 1v1.", "Strong in the air; building confidence in playing out from the back."},
	"MIDFIELDER": {"Scans often and plays forward quickly.", "Tireless presser; first touch under pressure is the next step.", "Creative passer; developing the defensive side of the game."},
	"FORWARD":    {"Direct dribbler who loves 1v1s; learning when to release the ball.", "Clinical finisher inside the box; developing hold-up play.", "Fast in behind; working on timing runs to stay onside."},
}

func (s *seeder) seedSquads() error {
	used := map[string]bool{}
	firsts := append([]string(nil), firstNames...)
	s.rng.Shuffle(len(firsts), func(i, j int) { firsts[i], firsts[j] = firsts[j], firsts[i] })
	next := 0
	name := func() (string, string) {
		for {
			first := firsts[next%len(firsts)]
			next++
			last := pick(s, lastNames)
			if !used[first+" "+last] {
				used[first+" "+last] = true
				return first, last
			}
		}
	}
	for _, t := range s.teams {
		counts := squadPositions(t.format, t.squad)
		link, linked := linkedPlayers[t.key]
		for _, position := range []string{"GOALKEEPER", "DEFENDER", "MIDFIELDER", "FORWARD"} {
			for index := 0; index < counts[position]; index++ {
				p := &player{id: store.NewID(), position: position, number: shirtNumbers[position][index], foot: "RIGHT", status: "AVAILABLE"}
				if linked && position == link.position && index == 1 {
					p.first, p.last = link.first, link.last
					used[p.name()] = true
				} else {
					p.first, p.last = name()
				}
				switch roll := s.rng.Float64(); {
				case roll < 0.18 || (position == "DEFENDER" && index == 1):
					p.foot = "LEFT"
				case roll < 0.24:
					p.foot = "BOTH"
				}
				p.born = time.Date(s.today.Year()-t.ageYears+1, time.Month(s.between(1, 12)), s.between(1, 28), 0, 0, 0, 0, time.UTC)
				p.notes = "Sample player (fictional)."
				if s.chance(0.45) {
					p.notes += " " + pick(s, playerNotes[position])
				}
				if injury, ok := t.injuries[p.number]; ok {
					p.status = injury[0]
					p.notes = "Sample player (fictional). " + injury[1]
				}
				t.players = append(t.players, p)
			}
		}
		for _, p := range t.players {
			s.exec(`INSERT INTO players(id,organization_id,team_id,first_name,last_name,date_of_birth,position,dominant_foot,
			 shirt_number,status,notes) VALUES($1,$2,$3,$4,$5,$6::date,$7,$8,$9,$10,$11)`,
				p.id, s.orgID, t.id, p.first, p.last, date(p.born), p.position, p.foot, p.number, p.status, p.notes)
		}
		s.count("players", len(t.players))
		if linked {
			for _, p := range t.players {
				if p.first == link.first && p.last == link.last {
					table := "player_user_links"
					if link.account == "ratna" {
						table = "parent_player_links"
					}
					s.exec(fmt.Sprintf(`INSERT INTO %s(organization_id,user_id,player_id) VALUES($1,$2,$3)`, table),
						s.orgID, s.users[link.account], p.id)
				}
			}
		}
	}
	return nil
}
