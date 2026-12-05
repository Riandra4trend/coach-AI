package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/football-coach-ai/api/internal/ai"
	"github.com/football-coach-ai/api/internal/calendar"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/knowledge"
	"github.com/football-coach-ai/api/internal/logx"
	"github.com/football-coach-ai/api/internal/store"
	"github.com/football-coach-ai/api/internal/version"
)

func main() {
	logx.Setup(logx.FromEnv("worker", version.Version))
	if err := run(); err != nil {
		slog.Error("worker.stopped", logx.KeyError, err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	for _, gap := range cfg.Gaps() {
		slog.Warn("config.feature_disabled", "feature", gap.Feature, "missing", strings.Join(gap.Keys, ","))
	}

	db, err := store.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Pool.Close()

	aiService, err := ai.New(ctx, cfg, db)
	if err != nil {
		return err
	}
	calendarService, err := calendar.New(cfg, db)
	if err != nil {
		return err
	}
	workers := river.NewWorkers()
	aiService.RegisterWorkers(workers)
	calendarService.RegisterWorkers(workers)

	client, err := river.NewClient(riverpgxv5.New(db.Pool), &river.Config{
		// River's own lines share the JSON handler and its redaction. Its routine info lines (job
		// counts every 30 seconds, retries the workers already log with their document or event)
		// are demoted to debug; its warnings and errors stay.
		Logger: slog.New(logx.Demote(slog.Default().Handler(), slog.LevelWarn)),
		// A panic, and a job that used its last attempt, are logged at error with the job.
		ErrorHandler: jobFailures{},
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: 4},
			// One document at a time: parallel indexing exhausts a free-tier embedding quota.
			knowledge.QueueName: {MaxWorkers: 1},
		},
		Workers: workers,
	})
	if err != nil {
		return err
	}
	aiService.SetQueue(client)
	calendarService.SetQueue(client)

	if err := client.Start(ctx); err != nil {
		return err
	}
	slog.Info("worker.started")
	<-ctx.Done()
	// Jobs get a few seconds to finish; the rest are cancelled, which River retries within
	// seconds. A job left running when the process exits would wait for the one-hour
	// stuck-job rescue instead.
	soft, cancelSoft := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelSoft()
	if err := client.Stop(soft); !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	slog.Warn("worker.stop_timeout", "detail", "cancelling the jobs still running")
	hard, cancelHard := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelHard()
	return client.StopAndCancel(hard)
}
