package analytics

import (
	"testing"
	"time"

	"github.com/football-coach-ai/api/internal/apperr"
)

func mustLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestParseWindowDefaultsToLastNinetyDaysInOrganizationTimezone(t *testing.T) {
	jakarta := mustLocation(t, "Asia/Jakarta")
	// 20:30 UTC on 21 September is already 22 September in Jakarta (UTC+7).
	now := time.Date(2026, 9, 21, 20, 30, 0, 0, time.UTC)
	w, err := parseWindow("", "", now, jakarta)
	if err != nil {
		t.Fatal(err)
	}
	if w.To != "2026-09-22" || w.From != "2026-06-25" || w.Days != 90 || w.Timezone != "Asia/Jakarta" {
		t.Fatalf("unexpected default window %+v", w)
	}
	if !w.StartsAt.Equal(time.Date(2026, 6, 24, 17, 0, 0, 0, time.UTC)) || !w.EndsAt.Equal(time.Date(2026, 9, 22, 17, 0, 0, 0, time.UTC)) {
		t.Fatalf("window instants must be local midnights: %s .. %s", w.StartsAt.UTC(), w.EndsAt.UTC())
	}
}

func TestParseWindowBoundsAndValidation(t *testing.T) {
	now := time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name, from, to string
		wantFrom       string
		wantTo         string
		wantErr        bool
	}{
		{name: "explicit", from: "2026-01-01", to: "2026-01-31", wantFrom: "2026-01-01", wantTo: "2026-01-31"},
		{name: "single day", from: "2026-03-05", to: "2026-03-05", wantFrom: "2026-03-05", wantTo: "2026-03-05"},
		{name: "only to", to: "2026-03-31", wantFrom: "2026-01-01", wantTo: "2026-03-31"},
		{name: "only from clipped to today", from: "2026-09-01", wantFrom: "2026-09-01", wantTo: "2026-09-22"},
		{name: "only from in the past", from: "2026-01-01", wantFrom: "2026-01-01", wantTo: "2026-03-31"},
		{name: "exactly 400 days", from: "2025-08-19", to: "2026-09-22", wantFrom: "2025-08-19", wantTo: "2026-09-22"},
		{name: "401 days", from: "2025-08-18", to: "2026-09-22", wantErr: true},
		{name: "reversed", from: "2026-02-01", to: "2026-01-01", wantErr: true},
		{name: "not a date", from: "yesterday", wantErr: true},
		{name: "timestamp instead of date", to: "2026-01-01T00:00:00Z", wantErr: true},
		{name: "impossible date", to: "2026-02-30", wantErr: true},
		{name: "out of range year", from: "1999-12-31", to: "2000-01-02", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, err := parseWindow(tc.from, tc.to, now, time.UTC)
			if tc.wantErr {
				if failure, ok := apperr.As(err); !ok || failure.Status() != 400 {
					t.Fatalf("want a 400 validation error, got %v (%+v)", err, w)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if w.From != tc.wantFrom || w.To != tc.wantTo {
				t.Fatalf("got %s..%s, want %s..%s", w.From, w.To, tc.wantFrom, tc.wantTo)
			}
		})
	}
}

func TestWindowCountsCalendarDaysAcrossDaylightSaving(t *testing.T) {
	london := mustLocation(t, "Europe/London")
	w, err := parseWindow("2026-03-28", "2026-03-30", time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), london)
	if err != nil {
		t.Fatal(err)
	}
	// The clocks go forward on 29 March 2026; the window is still three whole days.
	if w.Days != 3 {
		t.Fatalf("want 3 days, got %d", w.Days)
	}
	if got := w.EndsAt.Sub(w.StartsAt); got != 71*time.Hour {
		t.Fatalf("want 71 hours across the spring change, got %s", got)
	}
}

func TestISOWeekUsesOrganizationTimezone(t *testing.T) {
	jakarta := mustLocation(t, "Asia/Jakarta")
	// Sunday 13 September 2026 at 20:00 UTC is Monday 14 September 03:00 in Jakarta.
	moment := time.Date(2026, 9, 13, 20, 0, 0, 0, time.UTC)
	label, monday := isoWeek(moment, jakarta)
	if label != "2026-W38" || monday.Format(time.DateOnly) != "2026-09-14" {
		t.Fatalf("Jakarta: got %s starting %s", label, monday.Format(time.DateOnly))
	}
	label, monday = isoWeek(moment, time.UTC)
	if label != "2026-W37" || monday.Format(time.DateOnly) != "2026-09-07" {
		t.Fatalf("UTC: got %s starting %s", label, monday.Format(time.DateOnly))
	}
	// ISO years differ from calendar years at the turn of the year.
	label, monday = isoWeek(time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC), time.UTC)
	if label != "2026-W53" || monday.Format(time.DateOnly) != "2026-12-28" {
		t.Fatalf("new year: got %s starting %s", label, monday.Format(time.DateOnly))
	}
}

func TestLastDaysClampsToLimits(t *testing.T) {
	now := time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)
	if w := lastDays(0, now, time.UTC); w.Days != 1 || w.From != "2026-09-22" {
		t.Fatalf("zero days: %+v", w)
	}
	if w := lastDays(10000, now, time.UTC); w.Days != maxWindowDays {
		t.Fatalf("too many days: %+v", w)
	}
}

func TestLocationFallsBackToUTC(t *testing.T) {
	if location("Not/AZone") != time.UTC || location("") != time.UTC {
		t.Fatal("an unknown timezone must fall back to UTC")
	}
	if location("Asia/Jakarta").String() != "Asia/Jakarta" {
		t.Fatal("a valid timezone must load")
	}
}
