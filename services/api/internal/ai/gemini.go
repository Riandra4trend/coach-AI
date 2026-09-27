package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"google.golang.org/genai"

	"github.com/football-coach-ai/api/internal/config"
)

// ErrUnconfigured is returned as an actionable 503 rather than a silent fallback answer:
// an unconfigured deployment must not look like a working coaching assistant.
var ErrUnconfigured = fmt.Errorf("the AI assistant is not configured on this server; set GEMINI_API_KEY")

type Usage struct {
	Model        string
	InputTokens  int
	OutputTokens int
}

type Gemini struct {
	client *genai.Client
	cfg    config.Config
}

func NewGemini(ctx context.Context, cfg config.Config) (*Gemini, error) {
	if cfg.GeminiAPIKey == "" {
		return nil, nil
	}
	clientConfig := &genai.ClientConfig{APIKey: cfg.GeminiAPIKey, Backend: genai.BackendGeminiAPI}
	if cfg.GeminiBaseURL != "" {
		clientConfig.HTTPOptions.BaseURL = cfg.GeminiBaseURL
	}
	client, err := genai.NewClient(ctx, clientConfig)
	if err != nil {
		return nil, err
	}
	return &Gemini{client: client, cfg: cfg}, nil
}

func (g *Gemini) Available() bool { return g != nil && g.client != nil }

func (g *Gemini) Model() string { return g.cfg.GeminiModel }

// normalize keeps document and query vectors on the same unit scale, which is what the
// cosine space in the vector index assumes and what truncated output dimensions require.
func normalize(values []float32) []float32 {
	var sum float64
	for _, value := range values {
		sum += float64(value) * float64(value)
	}
	if sum == 0 {
		return values
	}
	length := float32(math.Sqrt(sum))
	for index := range values {
		values[index] /= length
	}
	return values
}

func (g *Gemini) embed(ctx context.Context, texts []string, task string) ([][]float32, error) {
	if !g.Available() {
		return nil, ErrUnconfigured
	}
	contents := make([]*genai.Content, 0, len(texts))
	for _, text := range texts {
		if strings.TrimSpace(text) == "" {
			text = " "
		}
		contents = append(contents, &genai.Content{Parts: []*genai.Part{{Text: text}}})
	}
	call, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	dimensions := int32(g.cfg.EmbeddingDimensions)
	response, err := g.client.Models.EmbedContent(call, g.cfg.GeminiEmbeddingModel, contents,
		&genai.EmbedContentConfig{TaskType: task, OutputDimensionality: &dimensions})
	if err != nil {
		return nil, err
	}
	vectors := make([][]float32, 0, len(response.Embeddings))
	for _, embedding := range response.Embeddings {
		if len(embedding.Values) != g.cfg.EmbeddingDimensions {
			return nil, fmt.Errorf("embedding model returned %d dimensions, expected %d; rebuild the index after changing EMBEDDING_DIMENSIONS",
				len(embedding.Values), g.cfg.EmbeddingDimensions)
		}
		vectors = append(vectors, normalize(embedding.Values))
	}
	return vectors, nil
}

func (g *Gemini) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	vectors, err := g.embed(ctx, []string{text}, "RETRIEVAL_QUERY")
	if err != nil {
		return nil, err
	}
	if len(vectors) != 1 {
		return nil, fmt.Errorf("embedding service returned no query vector")
	}
	return vectors[0], nil
}

// embedWaits are the pauses before each retry of a batch that hit a rate limit or an
// overloaded model. A long document embeds in many batches, and on a free-tier key a bulk
// import reaches the per-minute limit within seconds; waiting it out keeps the batches already
// embedded instead of failing the document and starting it again later.
var embedWaits = []time.Duration{10 * time.Second, 20 * time.Second, 40 * time.Second, 60 * time.Second, 60 * time.Second, 60 * time.Second}

// documentBatches lets one document batch at a time, with its retries, reach the embedding API
// from this process. Every document being indexed shares the key's per-minute token limit, so
// batches sent in parallel only collide and back off in step. Query embeddings for the chat do
// not wait here.
var documentBatches = make(chan struct{}, 1)

func (g *Gemini) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	const batch = 32
	all := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += batch {
		vectors, err := g.embedBatch(ctx, texts[start:min(start+batch, len(texts))])
		if err != nil {
			return nil, err
		}
		all = append(all, vectors...)
	}
	return all, nil
}

func (g *Gemini) embedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	select {
	case documentBatches <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-documentBatches }()
	vectors, err := g.embed(ctx, texts, "RETRIEVAL_DOCUMENT")
	for attempt := 0; err != nil && attempt < len(embedWaits) && embedRetryable(err); attempt++ {
		slog.WarnContext(ctx, "embedding batch failed, retrying", "attempt", attempt+1, "wait", embedWaits[attempt].String(),
			"error", shortError(err))
		if waitErr := pause(ctx, embedWaits[attempt]); waitErr != nil {
			return nil, err
		}
		vectors, err = g.embed(ctx, texts, "RETRIEVAL_DOCUMENT")
	}
	return vectors, err
}

// embedRetryable is a quota (429) or server-side failure; a request the API rejects outright is not.
func embedRetryable(err error) bool {
	var api genai.APIError
	if errors.As(err, &api) {
		return api.Code == 429 || api.Code >= 500
	}
	sameModel, _ := retryable(err)
	return sameModel || errors.Is(err, context.DeadlineExceeded)
}

func usageOf(model string, response *genai.GenerateContentResponse) Usage {
	usage := Usage{Model: model}
	if response != nil && response.UsageMetadata != nil {
		usage.InputTokens = int(response.UsageMetadata.PromptTokenCount)
		usage.OutputTokens = int(response.UsageMetadata.CandidatesTokenCount)
	}
	return usage
}

// GenerateJSON asks for schema-constrained output. The schema keeps the shape honest;
// the caller still validates the football rules before anything is stored. Overloaded or
// rate-limited models are retried and then replaced by the configured fallbacks.
func (g *Gemini) GenerateJSON(ctx context.Context, system, prompt string, schema *genai.Schema, out any) (Usage, error) {
	return g.generateJSON(ctx, g.Models(), system, prompt, schema, out)
}

// GenerateLightJSON is for small bookkeeping calls such as intent classification. It runs on
// the light model first, whose quota is separate, so the main model's allowance is kept for
// answering the coach.
func (g *Gemini) GenerateLightJSON(ctx context.Context, system, prompt string, schema *genai.Schema, out any) (Usage, error) {
	return g.generateJSON(ctx, append([]string{g.cfg.GeminiLightModel}, g.Models()...), system, prompt, schema, out)
}

func (g *Gemini) generateJSON(ctx context.Context, models []string, system, prompt string, schema *genai.Schema, out any) (Usage, error) {
	if !g.Available() {
		return Usage{}, ErrUnconfigured
	}
	call, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	var response *genai.GenerateContentResponse
	model, err := withFallback(call, distinct(models), nil, func(ctx context.Context, model string) error {
		attempt, stop := context.WithTimeout(ctx, 90*time.Second)
		defer stop()
		var err error
		response, err = g.client.Models.GenerateContent(attempt, model,
			[]*genai.Content{{Role: "user", Parts: []*genai.Part{{Text: prompt}}}},
			&genai.GenerateContentConfig{
				SystemInstruction: &genai.Content{Parts: []*genai.Part{{Text: system}}},
				ResponseMIMEType:  "application/json",
				ResponseSchema:    schema,
				Temperature:       genai.Ptr[float32](0.2),
				// Thinking tokens count against this cap; a full-season curriculum needs the room.
				MaxOutputTokens: 32768,
			})
		if err != nil && attempt.Err() != nil && ctx.Err() == nil {
			return errSilentModel
		}
		return err
	})
	if err != nil {
		return Usage{}, err
	}
	text := strings.TrimSpace(response.Text())
	if text == "" {
		return usageOf(model, response), fmt.Errorf("the model returned an empty response")
	}
	if err := json.Unmarshal([]byte(text), out); err != nil {
		return usageOf(model, response), fmt.Errorf("the model returned malformed JSON: %w", err)
	}
	return usageOf(model, response), nil
}
