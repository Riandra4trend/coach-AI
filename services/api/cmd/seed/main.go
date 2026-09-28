package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/store"
)

// The seed creates a complete sample academy for local development and demonstrations: every
// module has records to open, in the states a coach reaches in normal use. Every record says it
// is sample data, so demonstration numbers are never mistaken for real ones. Dates are relative
// to the day the seed runs, so the calendar, curricula and analytics always look current.
func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	email := flag.String("email", "", "email address of the account that will own the sample academy")
	name := flag.String("name", "Sample Head Coach", "display name for the sample account")
	documents := flag.Bool("documents", true, "upload the sample academy documents and queue them for indexing")
	force := flag.Bool("force", false, "create another sample academy even if this account already owns one")
	retry := flag.Bool("retry-documents", false, "only queue indexing again for the sample academy's documents that FAILED or have no vectors yet (KEYWORD_ONLY)")
	flag.Parse()
	if strings.TrimSpace(*email) == "" {
		slog.Error("provide -email, the address you will sign in with")
		os.Exit(1)
	}
	if err := run(strings.ToLower(strings.TrimSpace(*email)), *name, *documents, *force, *retry); err != nil {
		slog.Error("seeding failed", "error", err.Error())
		os.Exit(1)
	}
}

func run(email, name string, withDocuments, force, retry bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.Env == "production" {
		return fmt.Errorf("refusing to write sample data into a production environment")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	db, err := store.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Pool.Close()

	owner, err := ensureUser(ctx, db, email, name)
	if err != nil {
		return err
	}
	if retry {
		existing, err := existingAcademy(ctx, db, owner)
		if err != nil {
			return err
		}
		if existing == "" {
			return fmt.Errorf("%s does not own the sample academy yet; run the seed without -retry-documents first", email)
		}
		queued, err := retryDocuments(ctx, cfg, db, existing, owner)
		if err != nil {
			return err
		}
		fmt.Printf("Queued %d sample academy documents (failed or keyword-only) for indexing again.\n", queued)
		if cfg.GeminiAPIKey == "" {
			fmt.Println("GEMINI_API_KEY is still not set, so they will fail again. Set it in .env and run `docker compose up -d` first.")
		}
		return nil
	}
	if !force {
		existing, err := existingAcademy(ctx, db, owner)
		if err != nil {
			return err
		}
		if existing != "" {
			fmt.Printf("%s already owns the sample academy (organization %s); nothing was written.\n", email, existing)
			fmt.Println("Pass -force to create another copy, or run `docker compose down -v` to start from an empty database.")
			return nil
		}
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return err
	}
	s := newSeeder(ctx, location, time.Now())
	s.users["owner"] = owner
	for _, account := range accounts {
		if s.users[account.key], err = ensureUser(ctx, db, account.email, account.name); err != nil {
			return err
		}
	}
	err = db.WithIdentity(ctx, s.orgID, owner, func(tx pgx.Tx) error {
		s.tx = tx
		return s.build()
	})
	if err != nil {
		return err
	}

	queued, documentsErr := 0, error(nil)
	if withDocuments {
		queued, documentsErr = uploadDocuments(ctx, cfg, db, s.orgID, s.users["dewi"])
	}
	s.report(cfg, email, queued, withDocuments, documentsErr)
	return nil
}

// ensureUser returns the account for an email, creating a clearly labelled sample identity when
// nobody has signed in with it yet. Development sign-in finds these accounts by email later.
func ensureUser(ctx context.Context, db *store.Store, email, name string) (string, error) {
	var id string
	err := db.Pool.QueryRow(ctx, `SELECT id::text FROM users WHERE lower(email)=$1 ORDER BY created_at LIMIT 1`, email).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = db.Pool.QueryRow(ctx, `INSERT INTO users(id,email,name) VALUES($1,$2,$3) RETURNING id::text`,
			store.NewID(), email, "[Sample] "+name).Scan(&id)
	}
	return id, err
}

// existingAcademy keeps a second run from silently duplicating every record for the same owner.
func existingAcademy(ctx context.Context, db *store.Store, owner string) (string, error) {
	var id string
	err := db.WithIdentity(ctx, "", owner, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT o.id::text FROM organizations o JOIN memberships m ON m.organization_id=o.id
		 WHERE m.user_id=$1 AND m.role='OWNER' AND o.name=$2 ORDER BY o.created_at LIMIT 1`, owner, organizationName).Scan(&id)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// build writes the whole academy in the caller's transaction, so a failure leaves nothing behind.
// Later steps read what earlier ones planned: sessions follow the fixtures and curricula, and
// reviews quote the events and observations recorded before them.
func (s *seeder) build() error {
	steps := []struct {
		name string
		fn   func() error
	}{
		{"academy", s.seedAcademy},
		{"squads", s.seedSquads},
		{"fixtures", s.seedFixtures},
		{"curriculum plan", s.planCurricula},
		{"training", s.seedTraining},
		{"curricula", s.insertCurricula},
		{"calendar", s.seedCalendarExtras},
		{"match details", s.seedMatchDetails},
		{"observations", s.seedObservations},
		{"match reviews", s.seedReviews},
		{"player development", s.seedDevelopment},
		{"assistant and notifications", s.seedAssistant},
	}
	for _, step := range steps {
		if err := step.fn(); err != nil {
			return fmt.Errorf("%s: %w", step.name, err)
		}
		if err := s.flush(); err != nil {
			return fmt.Errorf("%s: %w", step.name, err)
		}
	}
	return nil
}
