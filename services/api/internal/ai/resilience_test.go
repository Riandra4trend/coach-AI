package ai

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"google.golang.org/genai"

	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/messages"
	"github.com/football-coach-ai/api/internal/rag"
	"github.com/football-coach-ai/api/internal/training"
)

func init() { retryPause = time.Millisecond }

func TestRetryableClassifiesGeminiFailures(t *testing.T) {
	cases := []struct {
		name            string
		err             error
		sameModel, next bool
	}{
		{"overloaded", genai.APIError{Code: 503, Message: "high demand"}, true, true},
		{"quota", genai.APIError{Code: 429, Message: "quota"}, false, true},
		{"model gone", genai.APIError{Code: 404, Message: "no longer available"}, false, true},
		{"bad request", genai.APIError{Code: 400, Message: "missing thought_signature"}, false, false},
		{"bad key", genai.APIError{Code: 403, Message: "permission"}, false, false},
		{"silent", errSilentModel, false, true},
		{"network", errors.New(`doRequest: error sending request: Post "https://x": EOF`), true, true},
		{"wrapped", errors.New("round 2: " + genai.APIError{Code: 503}.Error()), true, true},
		{"validation", errors.New("activity durations total 50 minutes, expected 60"), false, false},
	}
	for _, c := range cases {
		same, next := retryable(c.err)
		if same != c.sameModel || next != c.next {
			t.Errorf("%s: got (%v,%v), want (%v,%v)", c.name, same, next, c.sameModel, c.next)
		}
	}
}

func TestWithFallbackRetriesThenMovesOn(t *testing.T) {
	var calls []string
	failures := map[string][]error{
		"primary": {genai.APIError{Code: 503}, genai.APIError{Code: 503}},
		"quota":   {genai.APIError{Code: 429}},
	}
	model, err := withFallback(context.Background(), []string{"primary", "quota", "healthy"}, nil, func(_ context.Context, model string) error {
		calls = append(calls, model)
		if queue := failures[model]; len(queue) > 0 {
			failures[model] = queue[1:]
			return queue[0]
		}
		return nil
	})
	if err != nil || model != "healthy" {
		t.Fatalf("got %q, %v", model, err)
	}
	// 503 earns one retry on the same model; 429 moves straight on.
	if got := strings.Join(calls, ","); got != "primary,primary,quota,healthy" {
		t.Fatalf("call order %s", got)
	}
}

func TestWithFallbackStopsOnPermanentErrorsAndDeliveredAnswers(t *testing.T) {
	attempts := 0
	_, err := withFallback(context.Background(), []string{"a", "b"}, nil, func(context.Context, string) error {
		attempts++
		return genai.APIError{Code: 400, Message: "invalid argument"}
	})
	if err == nil || attempts != 1 {
		t.Fatalf("400 must not be retried: attempts=%d err=%v", attempts, err)
	}
	attempts = 0
	_, err = withFallback(context.Background(), []string{"a", "b"}, func() bool { return true }, func(context.Context, string) error {
		attempts++
		return genai.APIError{Code: 503}
	})
	if err == nil || attempts != 1 {
		t.Fatalf("a partly delivered answer must not be repeated on another model: attempts=%d", attempts)
	}
}

func TestWithFallbackReportsEveryFailure(t *testing.T) {
	_, err := withFallback(context.Background(), []string{"a", "b"}, nil, func(context.Context, string) error {
		return genai.APIError{Code: 429, Message: "quota"}
	})
	if err == nil || !strings.Contains(err.Error(), "every configured Gemini model failed") || !strings.Contains(err.Error(), "a:") || !strings.Contains(err.Error(), "b:") {
		t.Fatalf("unexpected error %v", err)
	}
	if failure := modelFailure(err); failure.Message != messages.ModelOverloaded || failure.Code != CodeModelOverloaded {
		t.Fatalf("coach message %q (%s)", failure.Message, failure.Code)
	}
}

// The coach sees a sentence chosen from the error's type; the provider's text, status details and
// setting names stay in the cause, which only reaches the log.
func TestModelFailureHidesProviderErrors(t *testing.T) {
	cases := []struct {
		err     error
		code    string
		message string
	}{
		{genai.APIError{Code: 429, Message: "quota exceeded for project 1234"}, CodeModelRateLimited, messages.ModelRateLimited},
		{genai.APIError{Code: 403, Message: "API key not valid"}, CodeModelMisconfigured, messages.ModelKeyRejected},
		{genai.APIError{Code: 404, Message: "models/x is not found"}, CodeModelMisconfigured, messages.ModelMissing},
		{genai.APIError{Code: 503, Message: "high demand"}, CodeModelOverloaded, messages.ModelUnavailable},
		{context.DeadlineExceeded, CodeModelTimeout, messages.ModelTimeout},
		{errSilentModel, CodeModelTimeout, messages.ModelTimeout},
		{errors.New("pq: connection reset by peer"), CodeModelFailed, messages.ModelFailed},
	}
	for _, c := range cases {
		failure := modelFailure(c.err)
		if failure.Code != c.code || failure.Message != c.message || failure.Status() != 502 || failure.Cause == nil {
			t.Errorf("%v: got %s %q %d", c.err, failure.Code, failure.Message, failure.Status())
		}
		if strings.Contains(failure.Message, "GEMINI") || strings.Contains(failure.Message, "1234") || strings.Contains(failure.Message, "reset") {
			t.Errorf("%v leaked into the coach message %q", c.err, failure.Message)
		}
	}
	if failure := modelFailure(ErrBudget); failure != ErrBudget || failure.Status() != 429 {
		t.Fatalf("the budget error keeps its identity and status, got %v", failure)
	}
	if ErrUnconfigured.Status() != 503 || strings.Contains(ErrUnconfigured.Message, "GEMINI_API_KEY") {
		t.Fatalf("unconfigured must be a 503 without setting names: %q", ErrUnconfigured.Message)
	}
}

func TestPlanFailureNoteQuotesOnlyValidationMessages(t *testing.T) {
	plan := validPlanForNote()
	if err := training.ValidatePlan(plan); err == nil {
		t.Fatal("the fixture must be rejected")
	} else if note := planFailureNote(err); !strings.Contains(note, "expected 90") || strings.Contains(note, "..") {
		t.Fatalf("a validation failure explains itself: %q", note)
	}
	if note := planFailureNote(errors.New("ERROR: deadlock detected (SQLSTATE 40P01)")); note != messages.PlanNotDraftedGeneric {
		t.Fatalf("a database error must not reach the stored answer: %q", note)
	}
}

func validPlanForNote() []byte {
	return []byte(`{"title":"t","primary_objective":"o","duration_minutes":90,"training_load":"LOW","player_count":10,
	"why_this_session":"w","activities":[{"title":"a","duration_minutes":60,"objective":"o","setup":"s","rules":[],
	"coaching_points":[],"progressions":[],"regressions":[],"equipment":[]}],"equipment":[],"success_metrics":[],"source_ids":[]}`)
}

func TestPatientlyWaitsOutQuotaAndLoadButNotPermanentErrors(t *testing.T) {
	saved := embedPauses
	embedPauses = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	defer func() { embedPauses = saved }()

	attempts := 0
	value, err := patiently(context.Background(), func() (int, error) {
		attempts++
		if attempts < 3 {
			return 0, genai.APIError{Code: 429, Message: "quota"}
		}
		return 7, nil
	})
	if err != nil || value != 7 || attempts != 3 {
		t.Fatalf("a quota error must be waited out: value=%d attempts=%d err=%v", value, attempts, err)
	}
	for _, permanent := range []error{genai.APIError{Code: 400}, genai.APIError{Code: 403}, genai.APIError{Code: 404}, errors.New("embedding model returned 3072 dimensions, expected 768")} {
		attempts = 0
		if _, err := patiently(context.Background(), func() (int, error) { attempts++; return 0, permanent }); err == nil || attempts != 1 {
			t.Fatalf("%v must not be retried: attempts=%d", permanent, attempts)
		}
	}
	attempts = 0
	if _, err := patiently(context.Background(), func() (int, error) { attempts++; return 0, genai.APIError{Code: 503} }); err == nil || attempts != len(embedPauses)+1 {
		t.Fatalf("an overload must give up after the last pause: attempts=%d err=%v", attempts, err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	attempts = 0
	if _, err := patiently(cancelled, func() (int, error) { attempts++; return 0, genai.APIError{Code: 429} }); !errors.Is(err, context.Canceled) || attempts != 1 {
		t.Fatalf("a cancelled job must stop waiting: attempts=%d err=%v", attempts, err)
	}
	// The details as Google sends them for the free tier's daily embedding limit.
	daily := genai.APIError{Code: 429, Status: "RESOURCE_EXHAUSTED", Details: []map[string]any{
		{"@type": "type.googleapis.com/google.rpc.QuotaFailure", "violations": []any{map[string]any{
			"quotaMetric": "generativelanguage.googleapis.com/embed_content_free_tier_requests",
			"quotaId":     "EmbedContentRequestsPerDayPerUserPerProjectPerModel-FreeTier", "quotaValue": "1000",
		}}},
		{"@type": "type.googleapis.com/google.rpc.RetryInfo", "retryDelay": "28s"},
	}}
	attempts = 0
	_, err = patiently(context.Background(), func() (int, error) { attempts++; return 0, daily })
	if !errors.Is(err, rag.ErrDailyQuota) || attempts != 1 {
		t.Fatalf("a daily quota must not be waited for: attempts=%d err=%v", attempts, err)
	}
	var api genai.APIError
	if !errors.As(err, &api) || api.Code != 429 {
		t.Fatalf("the daily quota error must keep the API error: %v", err)
	}
}

func TestModelsDeduplicatesAndSkipsMissingModels(t *testing.T) {
	g := &Gemini{cfg: config.Config{GeminiModel: "one", GeminiFallbackModels: []string{"two", "one", " ", "gone"}}}
	markUnavailable("gone", genai.APIError{Code: 404})
	defer unavailable.Delete("gone")
	if got := strings.Join(g.Models(), ","); got != "one,two" {
		t.Fatalf("models %s", got)
	}
}
