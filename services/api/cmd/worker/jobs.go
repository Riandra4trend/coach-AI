package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/football-coach-ai/api/internal/logx"
)

const (
	eventJobDiscarded = "worker.job_discarded"
	eventJobPanicked  = "worker.job_panicked"
	keyJobID          = "job_id"
	keyJobKind        = "kind"
	keyAttempt        = "attempt"
	keyPanic          = "panic"
	keyStack          = "stack"
)

type jobFailures struct{}

func (jobFailures) HandleError(ctx context.Context, job *rivertype.JobRow, err error) *river.ErrorHandlerResult {
	if job.Attempt >= job.MaxAttempts {
		slog.ErrorContext(ctx, eventJobDiscarded, keyJobID, job.ID, keyJobKind, job.Kind, keyAttempt, job.Attempt, logx.KeyError, err)
	}
	return nil
}

func (jobFailures) HandlePanic(ctx context.Context, job *rivertype.JobRow, panicValue any, trace string) *river.ErrorHandlerResult {
	slog.ErrorContext(ctx, eventJobPanicked, keyJobID, job.ID, keyJobKind, job.Kind, keyAttempt, job.Attempt,
		keyPanic, fmt.Sprint(panicValue), keyStack, trace)
	return nil
}
