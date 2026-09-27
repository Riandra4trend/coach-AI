package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

// The migration command runs as the database owner. The application itself connects with a
// non-owner role that cannot bypass row-level security.
func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if err := run(); err != nil {
		slog.Error("migration failed", "error", err.Error())
		os.Exit(1)
	}
	slog.Info("migrations applied")
}

func run() error {
	url := os.Getenv("MIGRATION_DATABASE_URL")
	if url == "" {
		url = os.Getenv("DATABASE_URL")
	}
	if url == "" {
		return fmt.Errorf("set MIGRATION_DATABASE_URL to an owner connection string")
	}
	directory := os.Getenv("MIGRATIONS_DIR")
	if directory == "" {
		directory = "migrations"
	}
	if _, err := os.Stat(directory); err != nil {
		return fmt.Errorf("migrations directory %q not found; set MIGRATIONS_DIR", directory)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := ensureAppRole(ctx, pool); err != nil {
		return err
	}
	database := stdlib.OpenDBFromPool(pool)
	defer database.Close()
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	if err := goose.UpContext(ctx, database, directory); err != nil {
		return err
	}
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return err
	}
	if _, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return err
	}
	// River creates its own tables, so the application role is granted access afterwards.
	return grantAppRole(ctx, pool)
}

func ensureAppRole(ctx context.Context, pool *pgxpool.Pool) error {
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname='coach_app')`).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	password := os.Getenv("APP_DB_PASSWORD")
	if password == "" {
		return fmt.Errorf("role coach_app does not exist; set APP_DB_PASSWORD so it can be created")
	}
	if strings.ContainsAny(password, "'\\") {
		return fmt.Errorf("APP_DB_PASSWORD must not contain quotes or backslashes")
	}
	_, err := pool.Exec(ctx, fmt.Sprintf("CREATE ROLE coach_app LOGIN PASSWORD '%s' NOBYPASSRLS", password))
	return err
}

func grantAppRole(ctx context.Context, pool *pgxpool.Pool) error {
	statements := []string{
		"GRANT USAGE ON SCHEMA public TO coach_app",
		"GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO coach_app",
		"GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO coach_app",
		"REVOKE UPDATE,DELETE ON audit_logs FROM coach_app",
	}
	for _, statement := range statements {
		if _, err := pool.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}
