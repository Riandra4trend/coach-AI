package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/football-coach-ai/api/internal/ai"
	"github.com/football-coach-ai/api/internal/analytics"
	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/calendar"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/core"
	"github.com/football-coach-ai/api/internal/curriculum"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/matches"
	"github.com/football-coach-ai/api/internal/store"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if err := run(); err != nil {
		slog.Error("api stopped", "error", err.Error())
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

	authService, err := auth.New(ctx, cfg, db)
	if err != nil {
		return err
	}
	coreService := core.New(cfg, db)
	aiService, err := ai.New(ctx, cfg, db)
	if err != nil {
		return err
	}
	calendarService, err := calendar.New(cfg, db)
	if err != nil {
		return err
	}
	curriculumService := curriculum.New(cfg, db, calendarService, aiService.Assistant())
	matchService := matches.New(cfg, db, aiService.Assistant())
	analyticsService := analytics.New(cfg, db, aiService.Assistant())
	aiService.RegisterTools(curriculumService.Tools()...)
	aiService.RegisterTools(matchService.Tools()...)
	aiService.RegisterTools(analyticsService.Tools()...)
	// Insert-only River client: the API enqueues durable work, the worker process runs it.
	queue, err := river.NewClient(riverpgxv5.New(db.Pool), &river.Config{})
	if err != nil {
		return err
	}
	aiService.SetQueue(queue)
	calendarService.SetQueue(queue)

	router := chi.NewRouter()
	router.Use(middleware.RequestID, middleware.RealIP, middleware.Recoverer)
	router.Use(httpx.NewRateLimit(600, 120).Middleware)
	router.NotFound(func(w http.ResponseWriter, r *http.Request) { httpx.Error(w, 404, "Not found.") })
	router.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) { httpx.Error(w, 405, "Method not allowed.") })

	router.Get("/api/v1/status", authService.Status)
	router.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		check, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.Pool.Ping(check); err != nil {
			httpx.Error(w, 503, "database unavailable")
			return
		}
		httpx.JSON(w, 200, map[string]string{"status": "ok"})
	})
	authService.Routes(router)
	calendarService.PublicRoutes(router, authService)

	router.Route("/api/v1/organizations/{org}", func(r chi.Router) {
		r.Use(httpx.Deadline(270*time.Second), authService.Session, authService.Organization)
		coreService.Routes(r)
		aiService.Routes(r)
		calendarService.Routes(r)
		curriculumService.Routes(r)
		matchService.Routes(r)
		analyticsService.Routes(r)
	})

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		// No write timeout: chat responses stream for as long as the model takes, bounded
		// by the per-request deadline the handler sets.
		IdleTimeout: 2 * time.Minute,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	slog.Info("api listening", "addr", cfg.Addr, "env", cfg.Env, "public_url", cfg.PublicURL)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
