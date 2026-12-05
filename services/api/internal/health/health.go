package health

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/logx"
	"github.com/football-coach-ai/api/internal/version"
)

const (
	PathLive           = "/healthz"
	PathReady          = "/ready"
	StatusOK           = "ok"
	StatusReady        = "ready"
	StatusNotReady     = "not-ready"
	DependencyDatabase = "database"
	DependencyUp       = "up"
	DependencyDown     = "down"
	pingTimeout        = 2 * time.Second
	eventNotReady      = "health.not_ready"
	keyDependency      = "dependency"
)

type Pinger func(ctx context.Context) error

type Liveness struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

type Dependency struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

type Readiness struct {
	Status       string       `json:"status"`
	Version      string       `json:"version"`
	Dependencies []Dependency `json:"dependencies"`
}

var notReadyLog = logx.NewThrottle(time.Minute)

func Mount(router chi.Router, database Pinger) {
	router.Get(PathLive, live)
	router.Get(PathReady, ready(database))
}

func live(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, http.StatusOK, Liveness{Status: StatusOK, Version: version.Version})
}

func ready(database Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		check, cancel := context.WithTimeout(r.Context(), pingTimeout)
		defer cancel()
		report := Readiness{Status: StatusReady, Version: version.Version,
			Dependencies: []Dependency{{Name: DependencyDatabase, Status: DependencyUp}}}
		status := http.StatusOK
		if err := database(check); err != nil {
			slog.Log(r.Context(), notReadyLog.Level(DependencyDatabase, slog.LevelWarn), eventNotReady,
				keyDependency, DependencyDatabase, logx.KeyError, err)
			report.Status = StatusNotReady
			report.Dependencies[0].Status = DependencyDown
			status = http.StatusServiceUnavailable
		}
		httpx.JSON(w, status, report)
	}
}
