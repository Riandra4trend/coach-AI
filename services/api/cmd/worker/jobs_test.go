package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/riverqueue/river/rivertype"

	"github.com/football-coach-ai/api/internal/logx"
)

func TestJobFailuresLogPanicsAndDiscardedJobs(t *testing.T) {
	previous := slog.Default()
	defer slog.SetDefault(previous)
	var logs bytes.Buffer
	logx.Setup(logx.Options{Service: "worker", Env: logx.EnvProduction, Version: "test", Writer: &logs})
	handler := jobFailures{}
	retrying := &rivertype.JobRow{ID: 7, Kind: "knowledge_ingest", Attempt: 1, MaxAttempts: 25}
	if handler.HandleError(context.Background(), retrying, errors.New("chroma: 503")) != nil || logs.Len() != 0 {
		t.Fatalf("a job that will be retried is logged by its worker, not here: %s", logs.String())
	}
	final := &rivertype.JobRow{ID: 8, Kind: "google_calendar_export", Attempt: 25, MaxAttempts: 25}
	handler.HandleError(context.Background(), final, errors.New("google: 401"))
	handler.HandlePanic(context.Background(), retrying, "nil map", "goroutine 1 [running]")
	for _, want := range []string{eventJobDiscarded, `"job_id":8`, eventJobPanicked, "nil map", "goroutine 1", `"level":"ERROR"`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("missing %q in %s", want, logs.String())
		}
	}
}
