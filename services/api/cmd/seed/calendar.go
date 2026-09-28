package main

import (
	"time"

	"github.com/football-coach-ai/api/internal/store"
)

// extraEvent is a calendar entry that is neither a training plan nor a fixture. Times avoid
// each team's training slots and fixtures, and facilities are never double-booked: the calendar
// rejects overlapping bookings for a team or a facility.
type extraEvent struct {
	team, title, kind, facility, location, description, status string
	weeks                                                      []int
	weekday                                                    time.Weekday
	start                                                      clock
	minutes                                                    int
}

var extraEvents = []extraEvent{
	{team: "u16", title: "Video session: pressing triggers", kind: "VIDEO_SESSION", facility: "video", weeks: []int{-6, -4, -2, 0, 2},
		weekday: time.Wednesday, start: clock{18, 0}, minutes: 60, description: "Clips from the last two matches: when we pressed together and when we did not."},
	{team: "u16", title: "Fitness testing: sprints and Yo-Yo test", kind: "ASSESSMENT", facility: "gym", weeks: []int{-9, 3},
		weekday: time.Wednesday, start: clock{16, 0}, minutes: 60, description: "10 m and 30 m sprints, 505 agility test and Yo-Yo intermittent recovery test level 1."},
	{team: "u14", title: "Recovery pool session", kind: "RECOVERY", location: "Kolam renang Tirta, Bandung (sample)", weeks: []int{-5, -3, -1},
		weekday: time.Sunday, start: clock{10, 0}, minutes: 60, description: "Light pool work and stretching the day after Saturday's match."},
	{team: "u16", title: "Pre-match meeting: opponent analysis", kind: "TEAM_MEETING", facility: "video", weeks: []int{-3, -1, 0},
		weekday: time.Saturday, start: clock{16, 0}, minutes: 45, description: "Opponent's build-up and pressing patterns, and our set-piece plan for Sunday."},
	{team: "u14", title: "Individual goalkeeper session", kind: "INDIVIDUAL_SESSION", facility: "futsal", weeks: []int{-2, -1, 0, 1},
		weekday: time.Tuesday, start: clock{16, 0}, minutes: 60, description: "Handling, footwork and distribution with the goalkeeper coach."},
	{team: "u14", title: "Mid-season review meeting", kind: "TEAM_MEETING", facility: "video", weeks: []int{-6},
		weekday: time.Thursday, start: clock{16, 30}, minutes: 60, description: "Players and staff review the first half of the season and agree team goals."},
	{team: "u10", title: "Parents' meeting: season plan and festival dates", kind: "TEAM_MEETING", facility: "video", weeks: []int{1},
		weekday: time.Saturday, start: clock{10, 0}, minutes: 60, description: "The foundation-phase approach, the festival calendar and how parents can support at home."},
	{team: "u12", title: "Friendly vs Dago Hill FC", kind: "FRIENDLY", facility: "pitch_b", weeks: []int{-4}, status: "CANCELLED",
		weekday: time.Saturday, start: clock{9, 0}, minutes: 90, description: "Cancelled: the opponent could not travel."},
}

func (s *seeder) seedCalendarExtras() error {
	for _, e := range extraEvents {
		t := s.team(e.team)
		var facility *string
		location := e.location
		if e.facility != "" {
			facility, location = ptr(s.facilities[e.facility]), venue
		}
		status, version := "CONFIRMED", 1
		if e.status == "CANCELLED" {
			status, version = "CANCELLED", 2
		}
		for _, w := range e.weeks {
			starts := s.at(s.week(w).AddDate(0, 0, weekdayOffset(e.weekday)), e.start)
			created := minTime(starts.AddDate(0, 0, -10), s.now.Add(-24*time.Hour))
			s.exec(`INSERT INTO calendar_events(id,organization_id,team_id,facility_id,title,event_type,starts_at,ends_at,timezone,location,
			 description,status,version,created_by,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
				store.NewID(), s.orgID, t.id, facility, e.title, e.kind, starts, starts.Add(time.Duration(e.minutes)*time.Minute),
				timezone, location, e.description, status, version, s.users[t.coach], created, created)
			s.count("calendar events", 1)
		}
	}
	return nil
}
