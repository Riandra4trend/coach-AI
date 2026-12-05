package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/football-coach-ai/api/internal/ai"
	"github.com/football-coach-ai/api/internal/analytics"
	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/calendar"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/core"
	"github.com/football-coach-ai/api/internal/curriculum"
	"github.com/football-coach-ai/api/internal/health"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/logx"
	"github.com/football-coach-ai/api/internal/matches"
	"github.com/football-coach-ai/api/internal/messages"
	"github.com/football-coach-ai/api/internal/store"
	"github.com/football-coach-ai/api/internal/version"
)

func main() {
	// Logging starts before the configuration is read, so a configuration error is a JSON line too.
	logx.Setup(logx.FromEnv("api", version.Version))
	if err := run(); err != nil {
		slog.Error("api.stopped", logx.KeyError, err)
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
	// Insert-only River client: the API enqueues durable work, the worker process runs it. River
	// logs through the same JSON handler, so its lines carry the service, version and redaction;
	// its routine info lines are demoted to debug and its warnings and errors stay.
	queue, err := river.NewClient(riverpgxv5.New(db.Pool), &river.Config{Logger: riverLogger()})
	if err != nil {
		return err
	}
	aiService.SetQueue(queue)
	calendarService.SetQueue(queue)

	router := chi.NewRouter()
	// The request id comes first so every later line, including a panic's, carries it; the access
	// log wraps the recoverer so a recovered panic is still logged as a 500.
	router.Use(httpx.RequestID, httpx.AccessLog(health.PathLive, health.PathReady), httpx.Recoverer, httpx.NoIndex, middleware.RealIP)
	router.Use(httpx.NewRateLimit(600, 120).Middleware)
	router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		httpx.Fail(w, r, apperr.New(apperr.KindNotFound, messages.RouteNotFound))
	})
	router.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		httpx.Fail(w, r, apperr.New(apperr.KindMethodNotAllowed, messages.MethodNotAllowed))
	})

	router.Get("/api/v1/status", authService.Status)
	// The API host is private: nothing on it is meant for a search index.
	router.Get(httpx.PathRobots, httpx.Robots)
	health.Mount(router, db.Pool.Ping)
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
		// net/http's own complaints (a bad TLS handshake, a header too large) go to the same log.
		ErrorLog: slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			slog.Warn("api.shutdown_incomplete", logx.KeyError, err)
		}
	}()
	slog.Info("api.listening", "addr", cfg.Addr, "public_url", cfg.PublicURL)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	slog.Info("api.stopped_cleanly")
	return nil
}

func riverLogger() *slog.Logger {
	return slog.New(logx.Demote(slog.Default().Handler(), slog.LevelWarn))
}
