package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"google.golang.org/genai"

	"github.com/football-coach-ai/api/internal/logx"
	"github.com/football-coach-ai/api/internal/rag"
)

// Gemini returns 503 "high demand" and 429 per-model quota errors often enough, especially on
// the free tier, that a single call is not a reliable way to answer a coach. Each model is
// retried once after a short pause, then the next configured model is tried. Quotas are per
// model, so a fallback usually succeeds when the primary is saturated.

// firstChunkTimeout bounds how long a model may stay silent before it is treated as
// unavailable; overloaded models have been observed holding a request for over a minute
// before answering 503.
var firstChunkTimeout = 40 * time.Second

var retryPause = 1500 * time.Millisecond

var errSilentModel = errors.New("the model sent nothing before the time limit")

// errAllModels marks a call that exhausted every configured model, so the coach is told the
// service is saturated rather than that something is misconfigured.
var errAllModels = errors.New("every configured Gemini model failed")

// fallbackLog keeps a provider outage to one warning per model a minute; the repeats, and every
// retry of an embedding batch, are logged at debug.
var fallbackLog = logx.NewThrottle(time.Minute)

// unavailable remembers models the API reported as missing for this key, so later requests
// skip them instead of paying for a guaranteed 404.
var unavailable sync.Map

// Models is the primary model followed by the configured fallbacks, without duplicates and
// without models recently reported as unavailable to this API key.
func (g *Gemini) Models() []string {
	seen := map[string]bool{}
	models := make([]string, 0, 1+len(g.cfg.GeminiFallbackModels))
	for _, model := range append([]string{g.cfg.GeminiModel}, g.cfg.GeminiFallbackModels...) {
		model = strings.TrimSpace(model)
		if model == "" || seen[model] {
			continue
		}
		seen[model] = true
		if until, ok := unavailable.Load(model); ok && time.Now().Before(until.(time.Time)) {
			continue
		}
		models = append(models, model)
	}
	if len(models) == 0 {
		models = append(models, g.cfg.GeminiModel)
	}
	return models
}

func distinct(models []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(models))
	for _, model := range models {
		if model = strings.TrimSpace(model); model != "" && !seen[model] {
			seen[model] = true
			result = append(result, model)
		}
	}
	return result
}

// retryable decides what a failed call deserves: another attempt on the same model, a move
// to the next model, or neither (a request the API will reject every time).
func retryable(err error) (sameModel, nextModel bool) {
	if errors.Is(err, errSilentModel) {
		return false, true
	}
	var api genai.APIError
	if errors.As(err, &api) {
		switch {
		case api.Code == 429:
			return false, true
		case api.Code == 404:
			return false, true
		case api.Code >= 500:
			return true, true
		}
		return false, false
	}
	message := strings.ToLower(err.Error())
	for _, transient := range []string{"error sending request", "connection reset", "unexpected eof", "tls handshake", "i/o timeout", "503", "unavailable", "high demand"} {
		if strings.Contains(message, transient) {
			return true, true
		}
	}
	return false, false
}

// embedPauses spaces out the retries of a refused embedding batch, long enough in total for a
// per-minute quota window to pass. The embedding model has no fallback: another model's vectors
// would not match the index.
var embedPauses = []time.Duration{10 * time.Second, 20 * time.Second, 40 * time.Second, 60 * time.Second, 60 * time.Second, 60 * time.Second}

// patiently retries background work that the API refused for quota (429) or load (5xx or a
// dropped connection), pausing longer each time; any other error returns at once. A daily quota
// returns at once too, marked with rag.ErrDailyQuota, because no pause short of its reset helps.
// A coach waiting for an answer is served by the model fallback instead, so only indexing uses it.
func patiently[T any](ctx context.Context, call func() (T, error)) (T, error) {
	for attempt := 0; ; attempt++ {
		value, err := call()
		if err != nil && dailyQuota(err) {
			return value, fmt.Errorf("%w: %w", rag.ErrDailyQuota, err)
		}
		if err == nil || !quotaOrLoad(err) {
			return value, err
		}
		if attempt == len(embedPauses) {
			slog.WarnContext(ctx, "ai.embedding_gave_up", "attempts", attempt+1, logx.KeyError, shortError(err))
			return value, err
		}
		slog.DebugContext(ctx, "ai.embedding_retry",
			"attempt", attempt+1, "wait", embedPauses[attempt].String(), logx.KeyError, shortError(err))
		if err := pause(ctx, embedPauses[attempt]); err != nil {
			return value, err
		}
	}
}

// dailyQuota reports a 429 for a quota that resets once a day. Google names the quota in the
// error's QuotaFailure details, for example EmbedContentRequestsPerDayPerUserPerProjectPerModel-
// FreeTier; the retry delay it suggests alongside is only seconds.
func dailyQuota(err error) bool {
	var api genai.APIError
	if !errors.As(err, &api) || api.Code != 429 {
		return false
	}
	for _, detail := range api.Details {
		violations, _ := detail["violations"].([]any)
		for _, item := range violations {
			violation, _ := item.(map[string]any)
			if id, _ := violation["quotaId"].(string); strings.Contains(id, "PerDay") {
				return true
			}
		}
	}
	return false
}

func quotaOrLoad(err error) bool {
	var api genai.APIError
	if errors.As(err, &api) && api.Code == 429 {
		return true
	}
	sameModel, _ := retryable(err)
	return sameModel
}

func markUnavailable(model string, err error) {
	var api genai.APIError
	if errors.As(err, &api) && api.Code == 404 {
		unavailable.Store(model, time.Now().Add(15*time.Minute))
	}
}

func pause(ctx context.Context, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// withFallback runs call for each candidate model until one succeeds. A failure after
// delivered() reports true is returned as is: part of that answer already reached the
// coach, so repeating it on another model would duplicate text.
func withFallback(ctx context.Context, candidates []string, delivered func() bool, call func(ctx context.Context, model string) error) (string, error) {
	var failures []string
	var last error
	for _, model := range candidates {
		for attempt := 0; attempt < 2; attempt++ {
			if attempt > 0 {
				if err := pause(ctx, retryPause); err != nil {
					return model, err
				}
			}
			err := call(ctx, model)
			if err == nil {
				return model, nil
			}
			last = err
			if ctx.Err() != nil || (delivered != nil && delivered()) {
				return model, err
			}
			sameModel, nextModel := retryable(err)
			markUnavailable(model, err)
			if !nextModel {
				return model, err
			}
			failures = append(failures, model+": "+shortError(err))
			if !sameModel {
				break
			}
		}
		slog.Log(ctx, fallbackLog.Level(model, slog.LevelWarn), "ai.model_fallback", "model", model,
			"detail", "trying the next configured model", logx.KeyError, shortError(last))
	}
	return "", fmt.Errorf("%w (%s): %w", errAllModels, strings.Join(failures, "; "), last)
}

func shortError(err error) string {
	message := strings.Join(strings.Fields(err.Error()), " ")
	if len(message) > 180 {
		message = message[:180] + "…"
	}
	return message
}

// streamOnce runs one streamed generation. A model that sends nothing within
// firstChunkTimeout is abandoned so the next model can be tried while the coach waits.
func (g *Gemini) streamOnce(ctx context.Context, model string, contents []*genai.Content, config *genai.GenerateContentConfig,
	handle func(*genai.GenerateContentResponse)) error {
	attempt, cancel := context.WithCancel(ctx)
	defer cancel()
	var silent sync.Once
	timedOut := false
	watchdog := time.AfterFunc(firstChunkTimeout, func() { silent.Do(func() { timedOut = true; cancel() }) })
	defer watchdog.Stop()
	received := false
	for response, err := range g.client.Models.GenerateContentStream(attempt, model, contents, config) {
		if err != nil {
			if !received && ctx.Err() == nil {
				silent.Do(func() {})
				if timedOut {
					return errSilentModel
				}
			}
			return err
		}
		if !received {
			received = true
			watchdog.Stop()
			silent.Do(func() {})
		}
		handle(response)
	}
	return nil
}
