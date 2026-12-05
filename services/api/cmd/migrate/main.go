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

	"github.com/football-coach-ai/api/internal/logx"
	"github.com/football-coach-ai/api/internal/version"
)

// The migration command runs as the database owner. The application itself connects with a
// non-owner role that cannot bypass row-level security.
func main() {
	logx.Setup(logx.FromEnv("migrate", version.Version))
	goose.SetLogger(gooseLog{})
	if err := run(); err != nil {
		slog.Error("migrate.failed", logx.KeyError, err)
		os.Exit(1)
	}
	slog.Info("migrate.applied")
}

// gooseLog sends goose's progress lines through the structured logger instead of its own plain
// one, so a deployment's migration output is JSON like every other service's.
type gooseLog struct{}

func (gooseLog) Printf(format string, values ...any) {
	slog.Info("migrate.goose", "detail", strings.TrimSpace(fmt.Sprintf(format, values...)))
}

func (gooseLog) Fatalf(format string, values ...any) {
	slog.Error("migrate.goose_fatal", "detail", strings.TrimSpace(fmt.Sprintf(format, values...)))
	os.Exit(1)
}

func run() error {
	// The api and worker reject a bad log setting in config.Load; this command reads no other
	// configuration, so it checks the two itself rather than ignoring a typo.
	if level := os.Getenv(logx.EnvKeyLevel); level != "" {
		if _, err := logx.ParseLevel(level); err != nil {
			return err
		}
	}
	if format := os.Getenv(logx.EnvKeyFormat); format != "" {
		if _, err := logx.ParseFormat(format); err != nil {
			return err
		}
	}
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
	// The connection string is logged without its password, so the log shows which database
	// was migrated.
	slog.Info("migrate.started", "database", logx.ConnectionURL(url), "directory", directory)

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
