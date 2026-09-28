package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/rag"
	"github.com/football-coach-ai/api/internal/storage"
	"github.com/football-coach-ai/api/internal/store"
)

type IngestArgs struct {
	DocumentID     string `json:"document_id"`
	OrganizationID string `json:"organization_id"`
	Version        int    `json:"version"`
}

func (IngestArgs) Kind() string { return "knowledge_ingest" }

// QueueName is the queue ingestion jobs wait in. Indexing sends embedding requests back to back,
// and several documents at once use up a free-tier key's per-minute quota for all of them, so the
// worker runs this queue one job at a time; calendar exports keep their own queue.
const QueueName = "knowledge"

// InsertOpts routes every ingestion job, from uploads, re-indexing and imports alike, to QueueName.
// An academy's own document goes ahead of the shared library (River runs priority 1 first), whose
// import can queue dozens of long manuals.
func (a IngestArgs) InsertOpts() river.InsertOpts {
	priority := 1
	if a.OrganizationID == "" {
		priority = 2
	}
	return river.InsertOpts{Queue: QueueName, Priority: priority}
}

type Ingestor struct {
	cfg    config.Config
	store  *store.Store
	files  *storage.S3
	chroma *rag.Chroma
	embed  rag.Embedder
}

func NewIngestor(cfg config.Config, db *store.Store, files *storage.S3, chroma *rag.Chroma, embed rag.Embedder) *Ingestor {
	return &Ingestor{cfg: cfg, store: db, files: files, chroma: chroma, embed: embed}
}

type ingestWorker struct {
	river.WorkerDefaults[IngestArgs]
	ingestor *Ingestor
}

// Timeout overrides River's one-minute default. Official manuals run to hundreds of pages, and
// cancelling their extraction and embedding part-way would fail them on every retry. Document
// batches take turns at the embedding API and wait out its per-minute limit, so during a
// library import a document also waits for the others; the bound stays below River's one-hour
// stuck-job rescue.
func (w *ingestWorker) Timeout(*river.Job[IngestArgs]) time.Duration { return 45 * time.Minute }

func (i *Ingestor) RegisterWorkers(workers *river.Workers) {
	river.AddWorker(workers, &ingestWorker{ingestor: i})
}

// scope runs a transaction in the right authority: an organization document uses that
// organization's tenant context, the shared global library uses platform administration.
func (i *Ingestor) scope(ctx context.Context, orgID string, fn func(pgx.Tx) error) error {
	if orgID == "" {
		return i.store.WithAdmin(ctx, fn)
	}
	return i.store.WithOrg(ctx, orgID, fn)
}

func (i *Ingestor) setStatus(ctx context.Context, args IngestArgs, status, message string) {
	err := i.scope(ctx, args.OrganizationID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE knowledge_documents SET status=$2,error=$3,updated_at=now() WHERE id=$1`,
			args.DocumentID, status, message); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE document_versions SET status=$3,error=$4 WHERE document_id=$1 AND version=$2`,
			args.DocumentID, args.Version, status, message)
		return err
	})
	if err != nil {
		slog.ErrorContext(ctx, "could not record document status", "document", args.DocumentID, "error", err.Error())
	}
}

// StatusKeywordOnly marks a document whose chunks are stored and answer keyword searches while
// its vectors are missing, because embeddings are unconfigured, over quota or failing. A later
// attempt adds the vectors to the same chunks, so citations made in the meantime stay valid.
const StatusKeywordOnly = "KEYWORD_ONLY"

// vectorsPending is a failure to add vectors after the version's chunks were stored and already
// answer keyword searches.
type vectorsPending struct{ err error }

func (e *vectorsPending) Error() string { return e.err.Error() }
func (e *vectorsPending) Unwrap() error { return e.err }

// quotaReset is when Gemini's daily quotas renew, midnight Pacific time, plus a small margin.
func quotaReset(now time.Time) time.Time {
	pacific, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		return now.Add(6 * time.Hour)
	}
	local := now.In(pacific)
	return time.Date(local.Year(), local.Month(), local.Day()+1, 0, 5, 0, 0, pacific)
}

func limit(message string) string {
	if len(message) > 500 {
		return message[:500]
	}
	return message
}

func (w *ingestWorker) Work(ctx context.Context, job *river.Job[IngestArgs]) error {
	args := job.Args
	err := w.ingestor.process(ctx, args)
	var pending *vectorsPending
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrOCRRequired):
		// Not a transient failure: the coach must supply a searchable file.
		w.ingestor.setStatus(ctx, args, "OCR_REQUIRED", err.Error())
		return nil
	case errors.Is(err, errSuperseded):
		return nil
	case errors.Is(err, rag.ErrDailyQuota):
		// Any attempt before the quota renews fails the same way, so the job sleeps until then.
		// A snooze does not count against River's attempts, so it can wait as long as it takes.
		reset := quotaReset(time.Now())
		when := reset.UTC().Format("15:04 MST")
		status, message := "QUEUED", "Gemini's daily embedding limit is used up; indexing resumes after "+when+". The previous version keeps answering."
		if errors.As(err, &pending) {
			status, message = StatusKeywordOnly, "Searchable by keyword now. Vectors are added after Gemini's daily embedding limit resets at "+when+"."
		}
		w.ingestor.setStatus(ctx, args, status, message)
		return river.JobSnooze(time.Until(reset))
	case errors.As(err, &pending):
		// The chunks already answer keyword searches; River's retry adds the vectors.
		w.ingestor.setStatus(ctx, args, StatusKeywordOnly, limit("Searchable by keyword now; adding vectors is retried automatically: "+err.Error()))
		return err
	default:
		w.ingestor.setStatus(ctx, args, "FAILED", limit(err.Error()))
		return err
	}
}

var errSuperseded = errors.New("a newer version of this document is being indexed")

func (i *Ingestor) process(ctx context.Context, args IngestArgs) error {
	if i.files == nil {
		return fmt.Errorf("original document storage is not configured; set S3_ENDPOINT, S3_ACCESS_KEY, S3_SECRET_KEY and S3_BUCKET")
	}
	var objectKey, contentType, title, activeStatus string
	var latest, active int
	if err := i.scope(ctx, args.OrganizationID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT d.object_key,d.content_type,d.title,d.active_version,
		 COALESCE((SELECT v.status FROM document_versions v WHERE v.document_id=d.id AND v.version=d.active_version),''),
		 (SELECT max(version) FROM document_versions v WHERE v.document_id=d.id)
		 FROM knowledge_documents d WHERE d.id=$1 AND d.deleted_at IS NULL`, args.DocumentID).
			Scan(&objectKey, &contentType, &title, &active, &activeStatus, &latest)
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errSuperseded
		}
		return err
	}
	if latest > args.Version {
		return errSuperseded
	}
	if active == args.Version && activeStatus == "PROCESSED" {
		// A duplicate or late retry of a version that is already fully indexed.
		return nil
	}
	// Unless a fully indexed version is serving, this version answers keyword searches as soon as
	// its chunks are stored, and its vectors follow when embeddings allow. A document that has
	// vectors keeps them serving until the new version is complete, as before.
	early := active == 0 || active == args.Version || activeStatus == StatusKeywordOnly
	vectorsReady := i.embed != nil && i.embed.Available() && i.chroma.Configured()
	if !vectorsReady && !early {
		return fmt.Errorf("document indexing needs Gemini embeddings and Chroma; set GEMINI_API_KEY and CHROMA_URL")
	}
	if active != args.Version {
		i.setStatus(ctx, args, "PROCESSING", "")
	}

	original, err := i.files.Get(ctx, objectKey)
	if err != nil {
		return fmt.Errorf("the stored original could not be read: %w", err)
	}
	paragraphs, err := Extract(ctx, contentType, original)
	if err != nil {
		return err
	}
	chunks := ChunkParagraphs(paragraphs)
	if len(chunks) == 0 {
		return ErrOCRRequired
	}
	ids, err := i.storeChunks(ctx, args, title, chunks, early)
	if err != nil {
		return err
	}
	if !vectorsReady {
		i.setStatus(ctx, args, StatusKeywordOnly,
			"Searchable by keyword only. Vectors need Gemini embeddings and Chroma: set GEMINI_API_KEY and CHROMA_URL, then re-index.")
		return nil
	}
	// A failure from here on leaves an early version searchable by keyword.
	pending := func(err error) error {
		if early {
			return &vectorsPending{err}
		}
		return err
	}
	texts := make([]string, len(chunks))
	for index, chunk := range chunks {
		texts[index] = chunk.Text
	}
	vectors, err := i.embed.EmbedDocuments(ctx, texts)
	if err != nil {
		return pending(fmt.Errorf("Gemini embeddings failed: %w", err))
	}
	if len(vectors) != len(chunks) {
		return pending(fmt.Errorf("embedding service returned %d vectors for %d chunks", len(vectors), len(chunks)))
	}
	indexed := make([]rag.Vector, len(chunks))
	for index := range chunks {
		indexed[index] = rag.Vector{ID: ids[index], Values: vectors[index], DocumentID: args.DocumentID, Version: args.Version}
	}
	for start := 0; start < len(indexed); start += 100 {
		end := min(start+100, len(indexed))
		if err := i.chroma.Upsert(ctx, args.OrganizationID, indexed[start:end]); err != nil {
			return pending(fmt.Errorf("vector indexing failed: %w", err))
		}
	}
	// A version replacing complete vectors only becomes active once its own are present, so a
	// partial index can never be retrieved as if it were complete.
	if err := i.chroma.Verify(ctx, args.OrganizationID, ids); err != nil {
		return pending(fmt.Errorf("indexed vectors could not be confirmed: %w", err))
	}
	return i.scope(ctx, args.OrganizationID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE knowledge_documents SET status='PROCESSED',error='',chunk_count=$2,
		 active_version=$3,index_version=$4,updated_at=now() WHERE id=$1`,
			args.DocumentID, len(indexed), args.Version, i.cfg.IndexVersion); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE document_versions SET status='PROCESSED',error='' WHERE document_id=$1 AND version=$2`,
			args.DocumentID, args.Version); err != nil {
			return err
		}
		// Superseded chunks are removed immediately; their vectors are replaced on the next
		// upsert of the same identifiers or cleaned up by document deletion.
		_, err := tx.Exec(ctx, `DELETE FROM document_chunks WHERE document_id=$1 AND version<>$2`, args.DocumentID, args.Version)
		return err
	})
}

// storeChunks writes this version's chunks and returns their identifiers. Rows are updated in
// place rather than deleted and inserted again: citations reference chunk identifiers and would
// be deleted with them, and the identifiers are deterministic, so a retry finds the same rows. An
// early version becomes the active one at once and replaces older keyword-only chunks.
func (i *Ingestor) storeChunks(ctx context.Context, args IngestArgs, title string, chunks []Chunk, early bool) ([]string, error) {
	namespace := uuid.NewSHA1(uuid.NameSpaceURL, []byte("football-coach-ai/chunk"))
	ids := make([]string, len(chunks))
	var org *string
	if args.OrganizationID != "" {
		org = &args.OrganizationID
	}
	err := i.scope(ctx, args.OrganizationID, func(tx pgx.Tx) error {
		for index, chunk := range chunks {
			// Deterministic identifiers make reindexing and retries idempotent across both stores.
			ids[index] = uuid.NewSHA1(namespace, []byte(fmt.Sprintf("%s:%d:%d", args.DocumentID, args.Version, index))).String()
			metadata, err := json.Marshal(map[string]any{"source_page": chunk.Page, "section": chunk.Section})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO document_chunks(id,organization_id,document_id,version,chunk_index,
			 title,section,page,chunk_text,embedding_model,embedding_dimensions,index_version,metadata)
			 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
			 ON CONFLICT (id) DO UPDATE SET title=EXCLUDED.title,section=EXCLUDED.section,page=EXCLUDED.page,
			  chunk_text=EXCLUDED.chunk_text,embedding_model=EXCLUDED.embedding_model,
			  embedding_dimensions=EXCLUDED.embedding_dimensions,index_version=EXCLUDED.index_version,metadata=EXCLUDED.metadata`,
				ids[index], org, args.DocumentID, args.Version, index, title, chunk.Section, chunk.Page, chunk.Text,
				i.cfg.GeminiEmbeddingModel, i.cfg.EmbeddingDimensions, i.cfg.IndexVersion, metadata); err != nil {
				return err
			}
		}
		// An earlier attempt that produced more chunks leaves the extra ones behind.
		if _, err := tx.Exec(ctx, `DELETE FROM document_chunks WHERE document_id=$1 AND version=$2 AND chunk_index>=$3`,
			args.DocumentID, args.Version, len(chunks)); err != nil {
			return err
		}
		if !early {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE knowledge_documents SET chunk_count=$2,active_version=$3,index_version=$4,updated_at=now()
		 WHERE id=$1`, args.DocumentID, len(chunks), args.Version, i.cfg.IndexVersion); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM document_chunks WHERE document_id=$1 AND version<>$2`, args.DocumentID, args.Version)
		return err
	})
	return ids, err
}

// RemoveVectors deletes a document's vectors after PostgreSQL has already revoked access.
func (i *Ingestor) RemoveVectors(ctx context.Context, orgID, documentID string) error {
	if !i.chroma.Configured() {
		return nil
	}
	return i.chroma.DeleteDocument(ctx, orgID, documentID)
}
