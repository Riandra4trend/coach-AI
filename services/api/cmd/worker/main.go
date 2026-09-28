package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/football-coach-ai/api/internal/ai"
	"github.com/football-coach-ai/api/internal/calendar"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/knowledge"
	"github.com/football-coach-ai/api/internal/store"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if err := run(); err != nil {
		slog.Error("worker stopped", "error", err.Error())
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
	slog.Info("worker started", "env", cfg.Env)
	<-ctx.Done()
	// Jobs get a few seconds to finish; the rest are cancelled, which River retries within
	// seconds. A job left running when the process exits would wait for the one-hour
	// stuck-job rescue instead.
	soft, cancelSoft := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelSoft()
	if err := client.Stop(soft); !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	hard, cancelHard := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelHard()
	return client.StopAndCancel(hard)
}
