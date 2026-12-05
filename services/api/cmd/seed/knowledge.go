package main

import (
	"bufio"
	"bytes"
	"context"
	"embed"
	"fmt"
	"path"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/knowledge"
	"github.com/football-coach-ai/api/internal/storage"
	"github.com/football-coach-ai/api/internal/store"
)

// documents are fictional academy documents, labelled as sample data inside. The PDF is a
// drawing without a text layer, so indexing reports OCR_REQUIRED for it, as it would for a scan.
//
//go:embed documents
var documents embed.FS

var documentTitles = map[string]string{"scanned-session-sheet.pdf": "Scanned session sheet (sample, no text layer)"}

// uploadDocuments takes the same path as a coach's upload: the original goes to object storage,
// then the document, its first version and the indexing job are written in one transaction. The
// worker extracts, embeds and indexes them, which needs GEMINI_API_KEY and Chroma.
func uploadDocuments(ctx context.Context, cfg config.Config, db *store.Store, orgID, uploader string) (int, error) {
	files, err := storage.New(ctx, cfg)
	if err != nil {
		return 0, err
	}
	if files == nil {
		// The operator running the seed is the one who can fix it, so name the settings.
		return 0, fmt.Errorf("%w (set S3_ENDPOINT, S3_ACCESS_KEY, S3_SECRET_KEY and S3_BUCKET)", storage.ErrUnavailable)
	}
	queue, err := river.NewClient(riverpgxv5.New(db.Pool), &river.Config{})
	if err != nil {
		return 0, err
	}
	entries, err := documents.ReadDir("documents")
	if err != nil {
		return 0, err
	}
	queued := 0
	for _, entry := range entries {
		data, err := documents.ReadFile(path.Join("documents", entry.Name()))
		if err != nil {
			return queued, err
		}
		contentType, err := storage.ValidateUpload(entry.Name(), data)
		if err != nil {
			return queued, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		id := store.NewID()
		key := "organizations/" + orgID + "/documents/" + id + "/" + entry.Name()
		if err := files.Put(ctx, key, contentType, data); err != nil {
			return queued, fmt.Errorf("storing %s: %w", entry.Name(), err)
		}
		source := "Garuda Academy internal coaching document (sample data)"
		if contentType == "application/pdf" {
			source = "Scanned paper session sheet (sample data)"
		}
		err = db.WithIdentity(ctx, orgID, uploader, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `INSERT INTO knowledge_documents(id,organization_id,title,filename,content_type,object_key,source,author,
			 status,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'QUEUED',$9)`,
				id, orgID, documentTitle(entry.Name(), data), entry.Name(), contentType, key, source, "Garuda Academy (sample)", uploader); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO document_versions(id,organization_id,document_id,version,status,index_version)
			 VALUES($1,$2,$3,1,'QUEUED',$4)`, store.NewID(), orgID, id, cfg.IndexVersion); err != nil {
				return err
			}
			_, err := queue.InsertTx(ctx, tx, knowledge.IngestArgs{DocumentID: id, OrganizationID: orgID, Version: 1}, nil)
			return err
		})
		if err != nil {
			return queued, fmt.Errorf("recording %s: %w", entry.Name(), err)
		}
		queued++
	}
	return queued, nil
}

// retryDocuments queues the next indexing version of every document in the academy whose
// indexing FAILED or that is searchable by keyword only, as pressing Re-index on each would:
// typically after GEMINI_API_KEY is added. An older job still waiting sees the newer version and
// stands down.
func retryDocuments(ctx context.Context, cfg config.Config, db *store.Store, orgID, userID string) (int, error) {
	queue, err := river.NewClient(riverpgxv5.New(db.Pool), &river.Config{})
	if err != nil {
		return 0, err
	}
	queued := 0
	err = db.WithIdentity(ctx, orgID, userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT d.id::text,COALESCE((SELECT max(v.version) FROM document_versions v WHERE v.document_id=d.id),0)+1
		 FROM knowledge_documents d WHERE d.organization_id=$1 AND d.deleted_at IS NULL AND d.status IN ('FAILED',$2)
		 ORDER BY d.created_at FOR UPDATE`, orgID, knowledge.StatusKeywordOnly)
		if err != nil {
			return err
		}
		type pending struct {
			id      string
			version int
		}
		var items []pending
		for rows.Next() {
			var item pending
			if err := rows.Scan(&item.id, &item.version); err != nil {
				rows.Close()
				return err
			}
			items = append(items, item)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, item := range items {
			if _, err := tx.Exec(ctx, `UPDATE knowledge_documents SET status='QUEUED',error='',updated_at=now() WHERE id=$1`, item.id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO document_versions(id,organization_id,document_id,version,status,index_version)
			 VALUES($1,$2,$3,$4,'QUEUED',$5)`, store.NewID(), orgID, item.id, item.version, cfg.IndexVersion); err != nil {
				return err
			}
			if _, err := queue.InsertTx(ctx, tx, knowledge.IngestArgs{DocumentID: item.id, OrganizationID: orgID, Version: item.version}, nil); err != nil {
				return err
			}
			queued++
		}
		return nil
	})
	return queued, err
}

// documentTitle is a Markdown document's first heading, which is how a coach would title it.
func documentTitle(name string, data []byte) string {
	if title, ok := documentTitles[name]; ok {
		return title
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
	}
	return strings.TrimSuffix(name, path.Ext(name))
}
