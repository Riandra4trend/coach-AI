package analytics

import (
	"fmt"
	"github.com/football-coach-ai/api/internal/messages"
	"strings"
	"time"
	_ "time/tzdata"
)

const (
	defaultWindowDays = 90
	maxWindowDays     = 400
)

// Window is an inclusive range of calendar dates in the organization's timezone. Coaches think
// in match days and training days, so the API takes dates rather than instants; StartsAt and
// EndsAt are the exact instants used in queries (EndsAt is exclusive: midnight after To).
type Window struct {
	From     string    `json:"from"`
	To       string    `json:"to"`
	Timezone string    `json:"timezone"`
	Days     int       `json:"days"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

// parseWindow validates from/to (YYYY-MM-DD, both inclusive). Either may be omitted: the
// default is the last 90 days ending today, and a single bound extends 90 days from it.
func parseWindow(fromRaw, toRaw string, now time.Time, loc *time.Location) (Window, error) {
	fromRaw, toRaw = strings.TrimSpace(fromRaw), strings.TrimSpace(toRaw)
	var from, to time.Time
	var err error
	if toRaw != "" {
		if to, err = parseDate(toRaw, "to", loc); err != nil {
			return Window{}, err
		}
	}
	if fromRaw != "" {
		if from, err = parseDate(fromRaw, "from", loc); err != nil {
			return Window{}, err
		}
	}
	switch {
	case fromRaw == "" && toRaw == "":
		to = localDay(now, loc)
		from = to.AddDate(0, 0, -(defaultWindowDays - 1))
	case fromRaw == "":
		from = to.AddDate(0, 0, -(defaultWindowDays - 1))
	case toRaw == "":
		to = from.AddDate(0, 0, defaultWindowDays-1)
		if today := localDay(now, loc); to.After(today) && !from.After(today) {
			to = today
		}
	}
	if from.After(to) {
		return Window{}, fail(400, messages.AnalyticsFromMustBeOnOrBefore)
	}
	days := daysBetween(from, to) + 1
	if days > maxWindowDays {
		return Window{}, fail(400, fmt.Sprintf(messages.AnalyticsDateRangeCanSpanAtMost, maxWindowDays))
	}
	return newWindow(from, to, loc), nil
}

// lastDays is the window the chat tools use: the given number of days ending today.
func lastDays(days int, now time.Time, loc *time.Location) Window {
	if days < 1 {
		days = 1
	}
	if days > maxWindowDays {
		days = maxWindowDays
	}
	to := localDay(now, loc)
	return newWindow(to.AddDate(0, 0, -(days-1)), to, loc)
}

func newWindow(from, to time.Time, loc *time.Location) Window {
	return Window{
		From: from.Format(time.DateOnly), To: to.Format(time.DateOnly), Timezone: loc.String(),
		Days:     daysBetween(from, to) + 1,
		StartsAt: from,
		// Midnight after the last day, built from the calendar date so DST shifts cannot cut it short.
		EndsAt: time.Date(to.Year(), to.Month(), to.Day()+1, 0, 0, 0, 0, loc),
	}
}

func parseDate(raw, field string, loc *time.Location) (time.Time, error) {
	value, err := time.ParseInLocation(time.DateOnly, raw, loc)
	if err != nil || value.Year() < 2000 || value.Year() > 2100 {
		return time.Time{}, fail(400, fmt.Sprintf(messages.AnalyticsMustBeDateFormattedYyyyMm, field))
	}
	return value, nil
}

func localDay(t time.Time, loc *time.Location) time.Time {
	local := t.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
}

// daysBetween counts calendar days, not 24-hour periods, so a DST change inside the range does
// not lose or add a day.
func daysBetween(from, to time.Time) int {
	a := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	b := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
	return int(b.Sub(a).Hours() / 24)
}

// location resolves the organization's timezone. A value PostgreSQL stored but Go cannot load
// falls back to UTC, and the response reports the zone actually used.
func location(name string) *time.Location {
	if name == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

// isoWeek labels a moment by its ISO-8601 week in the given timezone, with the Monday it starts on.
func isoWeek(t time.Time, loc *time.Location) (string, time.Time) {
	day := localDay(t, loc)
	offset := (int(day.Weekday()) + 6) % 7 // Monday = 0
	monday := time.Date(day.Year(), day.Month(), day.Day()-offset, 0, 0, 0, 0, loc)
	year, week := day.ISOWeek()
	return fmt.Sprintf("%04d-W%02d", year, week), monday
}
