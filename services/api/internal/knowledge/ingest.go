package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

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

func (w *ingestWorker) Work(ctx context.Context, job *river.Job[IngestArgs]) error {
	args := job.Args
	err := w.ingestor.process(ctx, args)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrOCRRequired):
		// Not a transient failure: the coach must supply a searchable file.
		w.ingestor.setStatus(ctx, args, "OCR_REQUIRED", err.Error())
		return nil
	case errors.Is(err, errSuperseded):
		return nil
	default:
		message := err.Error()
		if len(message) > 500 {
			message = message[:500]
		}
		w.ingestor.setStatus(ctx, args, "FAILED", message)
		return err
	}
}

var errSuperseded = errors.New("a newer version of this document is being indexed")

func (i *Ingestor) process(ctx context.Context, args IngestArgs) error {
	if i.files == nil {
		return fmt.Errorf("original document storage is not configured; set S3_ENDPOINT, S3_ACCESS_KEY, S3_SECRET_KEY and S3_BUCKET")
	}
	if i.embed == nil || !i.embed.Available() {
		return fmt.Errorf("document indexing needs Gemini embeddings; set GEMINI_API_KEY")
	}
	if !i.chroma.Configured() {
		return fmt.Errorf("vector indexing needs Chroma; set CHROMA_URL")
	}
	var objectKey, contentType, title string
	var latest int
	if err := i.scope(ctx, args.OrganizationID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT d.object_key,d.content_type,d.title,
		 (SELECT max(version) FROM document_versions v WHERE v.document_id=d.id)
		 FROM knowledge_documents d WHERE d.id=$1 AND d.deleted_at IS NULL`, args.DocumentID).
			Scan(&objectKey, &contentType, &title, &latest)
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errSuperseded
		}
		return err
	}
	if latest > args.Version {
		return errSuperseded
	}
	i.setStatus(ctx, args, "PROCESSING", "")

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
	texts := make([]string, len(chunks))
	for index, chunk := range chunks {
		texts[index] = chunk.Text
	}
	vectors, err := i.embed.EmbedDocuments(ctx, texts)
	if err != nil {
		return fmt.Errorf("Gemini embeddings failed: %w", err)
	}
	if len(vectors) != len(chunks) {
		return fmt.Errorf("embedding service returned %d vectors for %d chunks", len(vectors), len(chunks))
	}

	namespace := uuid.NewSHA1(uuid.NameSpaceURL, []byte("football-coach-ai/chunk"))
	indexed := make([]rag.Vector, 0, len(chunks))
	if err := i.scope(ctx, args.OrganizationID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM document_chunks WHERE document_id=$1 AND version=$2`, args.DocumentID, args.Version); err != nil {
			return err
		}
		for index, chunk := range chunks {
			// Deterministic identifiers make reindexing and retries idempotent across both stores.
			id := uuid.NewSHA1(namespace, []byte(fmt.Sprintf("%s:%d:%d", args.DocumentID, args.Version, index))).String()
			metadata, err := json.Marshal(map[string]any{"source_page": chunk.Page, "section": chunk.Section})
			if err != nil {
				return err
			}
			var org *string
			if args.OrganizationID != "" {
				org = &args.OrganizationID
			}
			if _, err := tx.Exec(ctx, `INSERT INTO document_chunks(id,organization_id,document_id,version,chunk_index,
			 title,section,page,chunk_text,embedding_model,embedding_dimensions,index_version,metadata)
			 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
				id, org, args.DocumentID, args.Version, index, title, chunk.Section, chunk.Page, chunk.Text,
				i.cfg.GeminiEmbeddingModel, i.cfg.EmbeddingDimensions, i.cfg.IndexVersion, metadata); err != nil {
				return err
			}
			indexed = append(indexed, rag.Vector{ID: id, Values: vectors[index], DocumentID: args.DocumentID, Version: args.Version})
		}
		return nil
	}); err != nil {
		return err
	}

	for start := 0; start < len(indexed); start += 100 {
		end := min(start+100, len(indexed))
		if err := i.chroma.Upsert(ctx, args.OrganizationID, indexed[start:end]); err != nil {
			return fmt.Errorf("vector indexing failed: %w", err)
		}
	}
	// The version only becomes active once its vectors are actually present, so a partial
	// index can never be retrieved as if it were complete.
	ids := make([]string, len(indexed))
	for index, vector := range indexed {
		ids[index] = vector.ID
	}
	if err := i.chroma.Verify(ctx, args.OrganizationID, ids); err != nil {
		return fmt.Errorf("indexed vectors could not be confirmed: %w", err)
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

// RemoveVectors deletes a document's vectors after PostgreSQL has already revoked access.
func (i *Ingestor) RemoveVectors(ctx context.Context, orgID, documentID string) error {
	if !i.chroma.Configured() {
		return nil
	}
	return i.chroma.DeleteDocument(ctx, orgID, documentID)
}
