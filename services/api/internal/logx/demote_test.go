package logx

import (
	"log/slog"
	"testing"
)

func TestDemoteKeepsWarningsAndQuietsTheRest(t *testing.T) {
	logger, buffer := capture(Options{Env: EnvProduction})
	quiet := slog.New(Demote(logger.Handler(), slog.LevelWarn))
	quiet.Info("producer: job counts")
	quiet.Warn("producer: queue stuck")
	if got := lines(t, buffer); len(got) != 1 || got[0]["msg"] != "producer: queue stuck" || got[0][KeyService] != testService {
		t.Fatalf("info is demoted below the production level and warnings pass with the base fields: %v", got)
	}
	verbose, buffer := capture(Options{Env: EnvProduction, Level: "debug"})
	slog.New(Demote(verbose.Handler(), slog.LevelWarn)).With("client", "worker").Info("producer: job counts")
	if got := lines(t, buffer); len(got) != 1 || got[0]["level"] != "DEBUG" || got[0]["client"] != "worker" {
		t.Fatalf("a demoted line is still there at debug: %v", got)
	}
}
