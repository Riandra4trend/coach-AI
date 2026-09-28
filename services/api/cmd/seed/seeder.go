package main

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/store"
)

const (
	organizationName = "Garuda Football Academy (sample data)"
	timezone         = "Asia/Jakarta"
	venue            = "Garuda Academy, Bandung"
)

// seeder carries what every step needs. Statements are queued and sent in one batch per step:
// thousands of attendance and event rows would otherwise cost a round trip each.
type seeder struct {
	ctx   context.Context
	tx    pgx.Tx
	batch *pgx.Batch
	// A fixed seed makes every run produce the same names and numbers, so screenshots and
	// instructions stay valid; only the dates move with the day the seed runs.
	rng        *rand.Rand
	loc        *time.Location
	now        time.Time
	today      time.Time // midnight today in the academy's time zone
	monday     time.Time // midnight on this week's Monday
	orgID      string
	users      map[string]string // account key ("owner", "rizky", ...) to user id
	facilities map[string]string
	teams      []*team
	curricula  []*curriculumPlan
	counts     map[string]int
}

func newSeeder(ctx context.Context, loc *time.Location, now time.Time) *seeder {
	local := now.In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	return &seeder{
		ctx: ctx, batch: &pgx.Batch{}, rng: rand.New(rand.NewPCG(2026, 927)), loc: loc, now: now,
		today: today, monday: today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7)),
		orgID: store.NewID(), users: map[string]string{}, facilities: map[string]string{}, counts: map[string]int{},
	}
}

func (s *seeder) exec(sql string, args ...any) { s.batch.Queue(sql, args...) }

func (s *seeder) flush() error {
	if s.batch.Len() == 0 {
		return nil
	}
	err := s.tx.SendBatch(s.ctx, s.batch).Close()
	s.batch = &pgx.Batch{}
	return err
}

func (s *seeder) count(what string, n int) { s.counts[what] += n }

// Dates ------------------------------------------------------------------------------------

type clock struct{ hour, minute int }

func (c clock) String() string { return fmt.Sprintf("%02d:%02d", c.hour, c.minute) }

// at turns a calendar day (midnight in the academy's zone) and a wall-clock time into an instant.
func (s *seeder) at(day time.Time, c clock) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), c.hour, c.minute, 0, 0, s.loc)
}

// week returns the Monday of the week that is offset weeks away from this one.
func (s *seeder) week(offset int) time.Time { return s.monday.AddDate(0, 0, 7*offset) }

func date(day time.Time) string { return day.Format(time.DateOnly) }

// onOrBefore compares calendar days, ignoring the clock.
func onOrBefore(a, b time.Time) bool { return !a.After(b) }

// past keeps a timestamp derived from an earlier moment (a review written the day after a match,
// feedback an hour after a session) between that moment and now: a match that ended this
// afternoon must not have a review dated tomorrow.
func (s *seeder) past(at, notBefore time.Time) time.Time {
	if at.After(s.now) {
		at = s.now.Add(-time.Minute)
	}
	if at.Before(notBefore) {
		at = notBefore
	}
	return at
}

// Randomness -------------------------------------------------------------------------------

// between returns an integer in [low, high].
func (s *seeder) between(low, high int) int {
	if high <= low {
		return low
	}
	return low + s.rng.IntN(high-low+1)
}

func (s *seeder) chance(p float64) bool { return s.rng.Float64() < p }

func pick[T any](s *seeder, items []T) T { return items[s.rng.IntN(len(items))] }

func ptr[T any](value T) *T { return &value }

// Report -----------------------------------------------------------------------------------

func (s *seeder) report(cfg config.Config, email string, queued int, withDocuments bool, documentsErr error) {
	fmt.Println()
	fmt.Printf("Sample academy created: %s\n", organizationName)
	fmt.Printf("  organization %s, time zone %s, data dated around %s\n\n", s.orgID, timezone, date(s.today))
	fmt.Println("Records:")
	keys := make([]string, 0, len(s.counts))
	for key := range s.counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Printf("  %-34s %6d\n", key, s.counts[key])
	}
	fmt.Println()
	fmt.Printf("Sign in at %s. With DEV_AUTH=true use \"Continue as local development user\" with any of these emails:\n", cfg.PublicURL)
	fmt.Printf("  %-19s %-38s %s\n", "OWNER", email, "all teams (you)")
	for _, account := range accounts {
		fmt.Printf("  %-19s %-38s %s\n", account.role, account.email, account.scope())
	}
	fmt.Println()
	switch {
	case !withDocuments:
		fmt.Println("Knowledge: sample academy documents skipped (-documents=false).")
	case documentsErr != nil:
		fmt.Printf("Knowledge: sample academy documents were not uploaded: %v\n", documentsErr)
		fmt.Println("  Start MinIO and run the seed again with -force, or upload files on the Knowledge page.")
	default:
		fmt.Printf("Knowledge: %d sample academy documents queued for indexing.\n", queued)
		if cfg.GeminiAPIKey == "" {
			fmt.Println("  GEMINI_API_KEY is not set, so the worker will mark them FAILED. Set it in .env, run")
			fmt.Println("  `docker compose up -d`, then `docker compose run --rm seed -email " + email + " -retry-documents`.")
		} else {
			fmt.Println("  The worker indexes them in the background; the Knowledge page shows their status.")
		}
	}
	fmt.Println("Global library: import it with `docker compose run --rm knowledge-import -actor-email " + email + "`.")
}

func (a account) scope() string {
	switch {
	case a.role == "PLAYER":
		return "sees the schedule of the linked U14 player"
	case a.role == "PARENT":
		return "sees the schedule of the linked U10 player"
	case len(a.teams) == 0:
		return "all teams"
	}
	names := make([]string, len(a.teams))
	for index, key := range a.teams {
		names[index] = strings.ToUpper(key)
	}
	return strings.Join(names, ", ")
}
