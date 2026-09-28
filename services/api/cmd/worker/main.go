package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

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
	shutdown, cancel := context.WithTimeout(context.Background(), 30_000_000_000)
	defer cancel()
	return client.Stop(shutdown)
}
