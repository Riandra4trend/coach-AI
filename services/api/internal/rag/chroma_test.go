package rag

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/football-coach-ai/api/internal/config"
)

// These run against a real Chroma server, which is the only way to know that collection
// management, explicit vectors, filters and deletion behave as this code assumes.
// Start one with `docker compose up -d chroma` and set CHROMA_URL.
func liveChroma(t *testing.T) *Chroma {
	t.Helper()
	url := os.Getenv("CHROMA_URL")
	if url == "" {
		t.Skip("set CHROMA_URL to run the Chroma contract tests")
	}
	return NewChroma(config.Config{
		ChromaURL: url, ChromaTenant: "default_tenant", ChromaDatabase: "default_database",
		IndexVersion:         "contract-test-" + uuid.NewString()[:8],
		GeminiEmbeddingModel: "contract-test-model", EmbeddingDimensions: 8,
	})
}

func vector(id string, values ...float32) Vector {
	return Vector{ID: id, Values: values, DocumentID: "11111111-1111-4111-8111-111111111111", Version: 1}
}

func TestChromaUpsertQueryAndDelete(t *testing.T) {
	chroma := liveChroma(t)
	ctx := context.Background()
	org := uuid.NewString()
	near := uuid.NewString()
	far := uuid.NewString()

	if err := chroma.Upsert(ctx, org, []Vector{
		vector(near, 1, 0, 0, 0, 0, 0, 0, 0),
		vector(far, 0, 0, 0, 0, 0, 0, 0, 1),
	}); err != nil {
		t.Fatalf("upsert with explicit vectors failed: %v", err)
	}

	ids, err := chroma.Query(ctx, org, []float32{1, 0, 0, 0, 0, 0, 0, 0})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(ids) == 0 || ids[0] != near {
		t.Fatalf("expected the nearest vector first, got %v", ids)
	}

	if err := chroma.Verify(ctx, org, []string{near, far}); err != nil {
		t.Fatalf("verify should confirm both vectors: %v", err)
	}
	if err := chroma.Verify(ctx, org, []string{near, uuid.NewString()}); err == nil {
		t.Fatal("verify must fail when a vector is missing, otherwise a partial index could be published")
	}

	if err := chroma.DeleteDocument(ctx, org, "11111111-1111-4111-8111-111111111111"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := chroma.Verify(ctx, org, []string{near}); err == nil {
		t.Fatal("deleted vectors must no longer be present")
	}
}

// An organization's collection and the global collection are separate namespaces chosen by the
// backend, so one tenant's vectors can never be proposed for another.
func TestChromaCollectionsAreSeparatedByScope(t *testing.T) {
	chroma := liveChroma(t)
	ctx := context.Background()
	orgA, orgB := uuid.NewString(), uuid.NewString()
	id := uuid.NewString()
	if err := chroma.Upsert(ctx, orgA, []Vector{vector(id, 1, 0, 0, 0, 0, 0, 0, 0)}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	found, err := chroma.Query(ctx, orgB, []float32{1, 0, 0, 0, 0, 0, 0, 0})
	if err != nil {
		t.Fatalf("query for a second organization: %v", err)
	}
	for _, candidate := range found {
		if candidate == id {
			t.Fatal("a vector leaked across organization collections")
		}
	}
	globalHits, err := chroma.Query(ctx, "", []float32{1, 0, 0, 0, 0, 0, 0, 0})
	if err != nil {
		t.Fatalf("query the global collection: %v", err)
	}
	for _, candidate := range globalHits {
		if candidate == id {
			t.Fatal("an organization vector appeared in the global collection")
		}
	}
	_ = chroma.DeleteDocument(ctx, orgA, "11111111-1111-4111-8111-111111111111")
}

func TestCollectionNameRejectsUntrustedScope(t *testing.T) {
	chroma := NewChroma(config.Config{ChromaURL: "http://example.invalid", IndexVersion: "v1"})
	if _, err := chroma.collectionName("../global"); err == nil {
		t.Fatal("a collection name must never be built from an unvalidated scope value")
	}
}
