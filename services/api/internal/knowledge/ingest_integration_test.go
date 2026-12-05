package knowledge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/messages"
	"github.com/football-coach-ai/api/internal/rag"
	"github.com/football-coach-ai/api/internal/storage"
	"github.com/football-coach-ai/api/internal/store"
)

// These run the ingestion worker against real PostgreSQL (as the application role, so row-level
// security applies), object storage and Chroma, with an embedder double that can refuse the way
// Gemini's quotas do. Set TEST_DATABASE_URL to the coach_app role on a migrated test database,
// CHROMA_URL, and S3_ENDPOINT, S3_ACCESS_KEY, S3_SECRET_KEY and S3_BUCKET.

type embedderDouble struct {
	err   error
	calls int
}

func (e *embedderDouble) Available() bool { return true }
func (e *embedderDouble) EmbedQuery(context.Context, string) ([]float32, error) {
	return []float32{1, 0, 0, 0, 0, 0, 0, 0}, e.err
}
func (e *embedderDouble) EmbedDocuments(_ context.Context, texts []string) ([][]float32, error) {
	e.calls++
	if e.err != nil {
		return nil, e.err
	}
	vectors := make([][]float32, len(texts))
	for index := range texts {
		vectors[index] = make([]float32, 8)
		vectors[index][index%8] = 1
	}
	return vectors, nil
}

type ingestBed struct {
	t      *testing.T
	db     *store.Store
	cfg    config.Config
	files  *storage.S3
	chroma *rag.Chroma
	org    string
	user   string
}

func newIngestBed(t *testing.T) *ingestBed {
	t.Helper()
	url, chromaURL, endpoint := os.Getenv("TEST_DATABASE_URL"), os.Getenv("CHROMA_URL"), os.Getenv("S3_ENDPOINT")
	if url == "" || chromaURL == "" || endpoint == "" {
		t.Skip("set TEST_DATABASE_URL, CHROMA_URL and the S3_* settings to run the ingestion integration tests")
	}
	ctx := context.Background()
	b := &ingestBed{t: t, org: store.NewID(), user: store.NewID(), cfg: config.Config{
		ChromaURL: chromaURL, ChromaTenant: "default_tenant", ChromaDatabase: "default_database",
		IndexVersion: "ingest-test-" + uuid.NewString()[:8], GeminiEmbeddingModel: "ingest-test-model", EmbeddingDimensions: 8,
		S3Endpoint: endpoint, S3AccessKey: os.Getenv("S3_ACCESS_KEY"), S3SecretKey: os.Getenv("S3_SECRET_KEY"), S3Bucket: os.Getenv("S3_BUCKET"),
	}}
	var err error
	if b.db, err = store.New(ctx, url); err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(b.db.Pool.Close)
	if b.files, err = storage.New(ctx, b.cfg); err != nil || b.files == nil {
		t.Fatalf("object storage: %v", err)
	}
	b.chroma = rag.NewChroma(b.cfg)
	if err := b.db.WithIdentity(ctx, "", "", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO users(id,email,name) VALUES($1,$2,'Ingest test')`, b.user, b.user+"@example.test")
		return err
	}); err != nil {
		t.Fatalf("user: %v", err)
	}
	b.exec(func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO organizations(id,name,timezone) VALUES($1,'Ingest Test Academy','Asia/Jakarta')`, b.org); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO memberships(organization_id,user_id,role) VALUES($1,$2,'OWNER')`, b.org, b.user)
		return err
	})
	return b
}

func (b *ingestBed) exec(fn func(pgx.Tx) error) {
	b.t.Helper()
	if err := b.db.WithIdentity(context.Background(), b.org, b.user, fn); err != nil {
		b.t.Fatalf("database: %v", err)
	}
}

// upload stores a Markdown original and queues version 1, as the upload endpoint does.
func (b *ingestBed) upload(text string) IngestArgs {
	b.t.Helper()
	ctx := context.Background()
	id := store.NewID()
	key := "organizations/" + b.org + "/documents/" + id + "/guide.md"
	if err := b.files.Put(ctx, key, "text/plain", []byte(text)); err != nil {
		b.t.Fatalf("store original: %v", err)
	}
	b.t.Cleanup(func() {
		_ = b.files.Delete(context.Background(), key)
		_ = b.chroma.DeleteDocument(context.Background(), b.org, id)
	})
	b.exec(func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO knowledge_documents(id,organization_id,title,filename,content_type,object_key,status,created_by)
		 VALUES($1,$2,'Pressing guide','guide.md','text/plain',$3,'QUEUED',$4)`, id, b.org, key, b.user); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO document_versions(id,organization_id,document_id,version,status,index_version)
		 VALUES($1,$2,$3,1,'QUEUED',$4)`, store.NewID(), b.org, id, b.cfg.IndexVersion)
		return err
	})
	return IngestArgs{DocumentID: id, OrganizationID: b.org, Version: 1}
}

type documentState struct {
	status, message string
	active, chunks  int
	ids             []string
}

func (b *ingestBed) state(document string) documentState {
	b.t.Helper()
	var s documentState
	b.exec(func(tx pgx.Tx) error {
		if err := tx.QueryRow(context.Background(), `SELECT status,error,active_version,chunk_count FROM knowledge_documents WHERE id=$1`,
			document).Scan(&s.status, &s.message, &s.active, &s.chunks); err != nil {
			return err
		}
		rows, err := tx.Query(context.Background(), `SELECT c.id::text FROM document_chunks c JOIN knowledge_documents d ON d.id=c.document_id
		 WHERE c.document_id=$1 AND c.version=d.active_version ORDER BY c.chunk_index`, document)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			s.ids = append(s.ids, id)
		}
		return rows.Err()
	})
	return s
}

func (b *ingestBed) search(query string) ([]rag.Citation, string) {
	b.t.Helper()
	found, mode, err := rag.NewRetriever(b.cfg, b.db, b.chroma, nil).Search(context.Background(), b.org, query, 6)
	if err != nil {
		b.t.Fatalf("search: %v", err)
	}
	return found, mode
}

const pressingGuide = `# Pressing guide

## Triggers

Press together on a back pass, a poor first touch or a pass to the touchline. The quokkatrigger
drill rehearses the moment the nearest player presses and the rest shift across.

## Recovery

When the press is broken, delay the ball carrier and recover into a compact mid-block.
`

func TestIngestionStoresKeywordChunksFirstAndAddsVectorsLater(t *testing.T) {
	b := newIngestBed(t)
	ctx := context.Background()
	embedder := &embedderDouble{err: fmt.Errorf("%w: embed_content_free_tier_requests", rag.ErrDailyQuota)}
	worker := &ingestWorker{ingestor: NewIngestor(b.cfg, b.db, b.files, b.chroma, embedder)}
	args := b.upload(pressingGuide)
	job := &river.Job[IngestArgs]{Args: args}

	// Daily quota: the chunks answer keyword searches at once and the job sleeps until the reset.
	err := worker.Work(ctx, job)
	var snooze *river.JobSnoozeError
	if !errors.As(err, &snooze) {
		t.Fatalf("a daily quota must snooze the job, got %v", err)
	}
	first := b.state(args.DocumentID)
	if first.status != StatusKeywordOnly || first.active != 1 || first.chunks == 0 || len(first.ids) != first.chunks ||
		!strings.Contains(first.message, "daily") {
		t.Fatalf("after a daily quota: %+v", first)
	}
	found, mode := b.search("quokkatrigger")
	if mode != "keyword" || len(found) == 0 || found[0].DocumentID != args.DocumentID {
		t.Fatalf("a keyword-only document must be searchable: mode=%s found=%+v", mode, found)
	}

	// A citation made while the document is keyword-only.
	conversation, message, team := store.NewID(), store.NewID(), store.NewID()
	b.exec(func(tx pgx.Tx) error {
		statements := []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO teams(id,organization_id,name,age_group) VALUES($1,$2,'Ingest U14','U14')`, []any{team, b.org}},
			{`INSERT INTO conversations(id,organization_id,team_id,title,created_by) VALUES($1,$2,$3,'Pressing',$4)`, []any{conversation, b.org, team, b.user}},
			{`INSERT INTO messages(id,organization_id,conversation_id,role,content) VALUES($1,$2,$3,'assistant','Press on triggers.')`, []any{message, b.org, conversation}},
			{`INSERT INTO referenced_chunks(id,organization_id,message_id,chunk_id) VALUES($1,$2,$3,$4)`, []any{store.NewID(), b.org, message, first.ids[0]}},
		}
		for _, statement := range statements {
			if _, err := tx.Exec(ctx, statement.sql, statement.args...); err != nil {
				return err
			}
		}
		return nil
	})
	citations := func() int {
		var n int
		b.exec(func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM referenced_chunks WHERE message_id=$1`, message).Scan(&n)
		})
		return n
	}

	// Any other embedding failure is retried by River, with the chunks left in place.
	embedder.err = errors.New("connection reset by peer")
	if err := worker.Work(ctx, job); err == nil || errors.As(err, &snooze) {
		t.Fatalf("a transient failure must be retried, got %v", err)
	}
	second := b.state(args.DocumentID)
	if second.status != StatusKeywordOnly || strings.Join(second.ids, ",") != strings.Join(first.ids, ",") || citations() != 1 {
		t.Fatalf("a retry must keep the same chunks and citations: %+v, citations %d", second, citations())
	}

	// Once embeddings work, the retry adds vectors to the same chunks without dropping citations.
	embedder.err = nil
	if err := worker.Work(ctx, job); err != nil {
		t.Fatalf("with embeddings the job must succeed: %v", err)
	}
	third := b.state(args.DocumentID)
	if third.status != "PROCESSED" || third.message != "" || strings.Join(third.ids, ",") != strings.Join(first.ids, ",") || citations() != 1 {
		t.Fatalf("after vectors: %+v, citations %d", third, citations())
	}
	if ids, err := b.chroma.Query(ctx, b.org, []float32{1, 0, 0, 0, 0, 0, 0, 0}); err != nil || len(ids) == 0 {
		t.Fatalf("the vectors must be in Chroma: %v %v", ids, err)
	}

	// A late duplicate of the finished version does no work.
	calls := embedder.calls
	if err := worker.Work(ctx, job); err != nil || embedder.calls != calls {
		t.Fatalf("a duplicate job must be a no-op: %v, embedding calls %d -> %d", err, calls, embedder.calls)
	}

	// Re-indexing a document that has vectors keeps the complete version serving until the new
	// one is complete, as before.
	b.exec(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO document_versions(id,organization_id,document_id,version,status,index_version)
		 VALUES($1,$2,$3,2,'QUEUED',$4)`, store.NewID(), b.org, args.DocumentID, b.cfg.IndexVersion)
		return err
	})
	embedder.err = fmt.Errorf("%w: embed_content_free_tier_requests", rag.ErrDailyQuota)
	next := &river.Job[IngestArgs]{Args: IngestArgs{DocumentID: args.DocumentID, OrganizationID: b.org, Version: 2}}
	if err := worker.Work(ctx, next); !errors.As(err, &snooze) {
		t.Fatalf("a re-index over quota must wait for the reset, got %v", err)
	}
	fourth := b.state(args.DocumentID)
	if fourth.active != 1 || strings.Join(fourth.ids, ",") != strings.Join(first.ids, ",") || citations() != 1 {
		t.Fatalf("the complete version must keep serving: %+v, citations %d", fourth, citations())
	}
	if found, _ := b.search("quokkatrigger"); len(found) == 0 {
		t.Fatal("the complete version must stay searchable during a re-index")
	}
}

func TestIngestionWithoutEmbeddingsIndexesForKeywordSearch(t *testing.T) {
	b := newIngestBed(t)
	worker := &ingestWorker{ingestor: NewIngestor(b.cfg, b.db, b.files, b.chroma, nil)}
	args := b.upload(pressingGuide)
	if err := worker.Work(context.Background(), &river.Job[IngestArgs]{Args: args}); err != nil {
		t.Fatalf("without embeddings the job completes as keyword-only: %v", err)
	}
	state := b.state(args.DocumentID)
	// The coach reads why the document is keyword-only; the missing settings are for the log.
	if state.status != StatusKeywordOnly || state.active != 1 || state.chunks == 0 || state.message != messages.DocumentKeywordOnly ||
		strings.Contains(state.message, "GEMINI_API_KEY") {
		t.Fatalf("without embeddings: %+v", state)
	}
	if found, mode := b.search("quokkatrigger"); mode != "keyword" || len(found) == 0 {
		t.Fatalf("the document must be searchable by keyword: mode=%s found=%d", mode, len(found))
	}
}
