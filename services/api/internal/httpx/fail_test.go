package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/logx"
	"github.com/football-coach-ai/api/internal/messages"
)

const testRequestID = "req-test-0001"

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	var buffer bytes.Buffer
	logx.Setup(logx.Options{Service: "api", Env: logx.EnvProduction, Version: "test", Level: "debug", Writer: &buffer})
	return &buffer
}

func failWith(t *testing.T, err error) (*httptest.ResponseRecorder, Envelope) {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/x/teams", nil)
	request = request.WithContext(logx.WithRequestID(request.Context(), testRequestID))
	recorder := httptest.NewRecorder()
	Fail(recorder, request, err)
	var envelope Envelope
	if decodeErr := json.Unmarshal(recorder.Body.Bytes(), &envelope); decodeErr != nil {
		t.Fatalf("the body is not the JSON envelope: %q", recorder.Body.String())
	}
	return recorder, envelope
}

func TestFailAnswersOneEnvelopeWithoutInternals(t *testing.T) {
	logs := captureLogs(t)
	cause := &pgconn.PgError{Code: "42P01", Message: `relation "teams_secret" does not exist`}
	recorder, envelope := failWith(t, fmt.Errorf("listing teams: %w", cause))
	if recorder.Code != http.StatusInternalServerError || envelope.Error != messages.Internal ||
		envelope.Code != string(apperr.KindInternal) || envelope.RequestID != testRequestID {
		t.Fatalf("unexpected answer %d %+v", recorder.Code, envelope)
	}
	if strings.Contains(recorder.Body.String(), "teams_secret") || recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("internals reached the client: %s", recorder.Body.String())
	}
	if !strings.Contains(logs.String(), `"msg":"http.request_failed"`) || !strings.Contains(logs.String(), "teams_secret") ||
		!strings.Contains(logs.String(), testRequestID) || !strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Fatalf("a 5xx is logged at error with its cause and request id: %s", logs.String())
	}
}

func TestFailKeepsTypedStatusCodeAndField(t *testing.T) {
	logs := captureLogs(t)
	recorder, envelope := failWith(t, apperr.Invalid("team_id", "Choose a team."))
	if recorder.Code != http.StatusBadRequest || envelope.Code != string(apperr.KindValidation) ||
		envelope.Field != "team_id" || envelope.Error != "Choose a team." {
		t.Fatalf("unexpected answer %d %+v", recorder.Code, envelope)
	}
	if !strings.Contains(logs.String(), `"level":"DEBUG"`) || !strings.Contains(logs.String(), "http.request_rejected") {
		t.Fatalf("a 4xx is a debug line, not an error: %s", logs.String())
	}
	recorder, envelope = failWith(t, errClientRateLimited)
	if recorder.Code != http.StatusTooManyRequests || envelope.Code != CodeClientRateLimited {
		t.Fatalf("rate limited: %d %+v", recorder.Code, envelope)
	}
}

func TestFailTreatsAGoneClientAsInformation(t *testing.T) {
	logs := captureLogs(t)
	recorder, envelope := failWith(t, context.Canceled)
	if recorder.Code != apperr.StatusClientClosed || envelope.Code != string(apperr.KindCanceled) {
		t.Fatalf("canceled: %d %+v", recorder.Code, envelope)
	}
	if strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Fatalf("a client that went away is not an error: %s", logs.String())
	}
}

func TestEnvelopeForStreams(t *testing.T) {
	ctx := logx.WithRequestID(context.Background(), testRequestID)
	envelope := EnvelopeFor(ctx, apperr.Wrap(apperr.KindUpstream, "Try again.", errors.New("googleapi: 503")))
	if envelope.Error != "Try again." || envelope.Code != string(apperr.KindUpstream) || envelope.RequestID != testRequestID {
		t.Fatalf("the stream's error event uses the same envelope: %+v", envelope)
	}
}

func TestRateLimitAnswersWithTheEnvelope(t *testing.T) {
	captureLogs(t)
	limited := NewRateLimit(60, 1).Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	first, second := httptest.NewRecorder(), httptest.NewRecorder()
	limited.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/", nil))
	limited.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "/", nil))
	if first.Code != http.StatusNoContent || second.Code != http.StatusTooManyRequests ||
		second.Header().Get("Retry-After") == "" || !strings.Contains(second.Body.String(), CodeClientRateLimited) {
		t.Fatalf("the second request is limited: %d %d %s", first.Code, second.Code, second.Body.String())
	}
}
