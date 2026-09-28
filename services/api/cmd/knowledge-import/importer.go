package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/football-coach-ai/api/internal/knowledge"
	"github.com/football-coach-ai/api/internal/storage"
	"github.com/football-coach-ai/api/internal/store"
)

type objectStore interface {
	Put(ctx context.Context, key, kind string, data []byte) error
}

type jobInserter interface {
	InsertTx(ctx context.Context, tx pgx.Tx, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

type action string

const (
	actionImport   action = "import"   // no live global document for this id yet
	actionVersion  action = "version"  // the id exists with a different sha256
	actionRequeue  action = "requeue"  // same bytes, indexing failed or has no vectors, -retry-failed given
	actionMetadata action = "metadata" // same bytes, title/publisher/year/source changed
	actionSkip     action = "skip"     // already imported exactly as recorded
)

// needsObject says whether the action points the document at the manifest's object key, which
// must therefore be uploaded before the transaction that queues indexing.
func (a action) needsObject() bool {
	return a == actionImport || a == actionVersion || a == actionRequeue
}

type existing struct {
	ID, ObjectKey, Status, Title, Author, Source string
	Year                                         *int
}

// decide compares a manifest entry with the live global documents recorded for its id. Content
// identity is the sha256 in the object key; everything else is descriptive metadata.
func decide(d Document, found []existing, retryFailed bool) (action, *existing, error) {
	switch len(found) {
	case 0:
		return actionImport, nil, nil
	case 1:
	default:
		ids := make([]string, len(found))
		for i, e := range found {
			ids[i] = e.ID
		}
		return "", nil, fmt.Errorf("%d live global documents (%s) use manifest id %s; mark the extra ones deleted before importing",
			len(found), strings.Join(ids, ", "), d.ID)
	}
	e := found[0]
	switch {
	case keyHash(e.ObjectKey) != d.SHA256:
		return actionVersion, &e, nil
	// A keyword-only document was stored without vectors, for example before GEMINI_API_KEY was set.
	case retryFailed && (e.Status == "FAILED" || e.Status == knowledge.StatusKeywordOnly):
		return actionRequeue, &e, nil
	case e.Title != d.Title || e.Author != d.Publisher || e.Source != d.source() || !sameYear(e.Year, d.Year):
		return actionMetadata, &e, nil
	}
	return actionSkip, &e, nil
}

func sameYear(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

type importer struct {
	db           *store.Store // nil only in a dry run that could not reach the database
	files        objectStore
	queue        jobInserter
	fetch        *fetcher // nil unless -fetch
	root         *os.Root
	actorID      string
	indexVersion string
	dryRun       bool
	retryFailed  bool
	today        time.Time
}

type result struct {
	ID         string
	Outcome    string
	DocumentID string
	Version    int
	Detail     string
	Failed     bool
}

var errStateChanged = errors.New("another import changed this document while it was being uploaded; run the import again")

func failed(id, format string, args ...any) result {
	return result{ID: id, Outcome: "failed", Detail: fmt.Sprintf(format, args...), Failed: true}
}

// process takes one manifest entry through verification, planning and, unless this is a dry
// run, upload and the single transaction that records it and queues indexing.
func (im *importer) process(ctx context.Context, d Document) result {
	if problems := checkDocument(d, im.today); len(problems) > 0 {
		return failed(d.ID, "invalid manifest entry: %s", strings.Join(problems, "; "))
	}
	if !*d.TextExtractable {
		return result{ID: d.ID, Outcome: "skipped",
			Detail: "the manifest marks it as not text-extractable (a scanned original); add a searchable edition instead"}
	}
	var notes []string
	data, err := readOriginal(im.root, d, storage.MaxImport)
	if errors.Is(err, errMissing) {
		switch {
		case d.SourceURL == "":
			return failed(d.ID, "%s is missing and has no source_url to download it from; put the file back in the library", d.File)
		case im.fetch == nil:
			return failed(d.ID, "%s is missing; run with -fetch to download it from source_url", d.File)
		case im.dryRun:
			notes = append(notes, "would download "+d.SourceURL)
			err = nil
		default:
			if err := im.fetch.fetch(ctx, im.root, d); err != nil {
				return failed(d.ID, "%v", err)
			}
			notes = append(notes, "downloaded from "+d.SourceURL)
			data, err = readOriginal(im.root, d, storage.MaxImport)
		}
	}
	if err != nil {
		return failed(d.ID, "%v", err)
	}
	contentType := ""
	if data != nil {
		if err := verify(d, data); err != nil {
			return failed(d.ID, "%v", err)
		}
		if contentType, err = storage.ValidateImport(d.filename(), data); err != nil {
			return failed(d.ID, "%s is not an acceptable %s file: %v", d.File, d.Format, err)
		}
	}
	if im.db == nil {
		return result{ID: d.ID, Outcome: "valid", Detail: joinNotes(append(notes, "database state not checked"))}
	}

	var found []existing
	if err := im.db.WithAdmin(ctx, func(tx pgx.Tx) error {
		found, err = lookup(ctx, tx, d.ID, false)
		return err
	}); err != nil {
		return failed(d.ID, "reading the current library failed: %v", err)
	}
	planned, current, err := decide(d, found, im.retryFailed)
	if err != nil {
		return failed(d.ID, "%v", err)
	}
	if im.dryRun {
		return planResult(d, planned, current, notes)
	}
	if planned == actionSkip {
		return result{ID: d.ID, Outcome: "skipped", DocumentID: current.ID,
			Detail: joinNotes(append(notes, "already imported with this sha256 (status "+current.Status+")"))}
	}
	if planned.needsObject() {
		if err := im.files.Put(ctx, d.objectKey(), contentType, data); err != nil {
			return failed(d.ID, "storing the original in object storage failed: %v", err)
		}
	}
	r, err := im.apply(ctx, d, contentType, planned.needsObject())
	if err != nil {
		return failed(d.ID, "recording the document failed: %v", err)
	}
	r.Detail = joinNotes(append(notes, r.Detail))
	return r
}

func joinNotes(notes []string) string {
	kept := notes[:0]
	for _, note := range notes {
		if note != "" {
			kept = append(kept, note)
		}
	}
	return strings.Join(kept, "; ")
}

func planResult(d Document, planned action, current *existing, notes []string) result {
	r := result{ID: d.ID}
	if current != nil {
		r.DocumentID = current.ID
	}
	switch planned {
	case actionImport:
		r.Outcome, r.Detail = "would import", "new global document "+d.objectKey()
	case actionVersion:
		r.Outcome, r.Detail = "would add version", "sha256 changed from "+keyHash(current.ObjectKey)
	case actionRequeue:
		r.Outcome, r.Detail = "would requeue", "indexing previously failed"
	case actionMetadata:
		r.Outcome, r.Detail = "would update metadata", "title, publisher, year or source changed"
	default:
		r.Outcome, r.Detail = "would skip", "already imported with this sha256 (status "+current.Status+")"
	}
	r.Detail = joinNotes(append(notes, r.Detail))
	return r
}

// lookup finds live global documents imported for a manifest id. The explicit organization
// predicate matters: platform administration can see every organization's documents.
func lookup(ctx context.Context, tx pgx.Tx, id string, lock bool) ([]existing, error) {
	query := `SELECT id::text,object_key,status,title,author,source,publication_year FROM knowledge_documents
	 WHERE organization_id IS NULL AND deleted_at IS NULL AND starts_with(object_key,$1) ORDER BY created_at,id`
	if lock {
		query += ` FOR UPDATE`
	}
	rows, err := tx.Query(ctx, query, keyPrefix(id))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []existing
	for rows.Next() {
		var e existing
		if err := rows.Scan(&e.ID, &e.ObjectKey, &e.Status, &e.Title, &e.Author, &e.Source, &e.Year); err != nil {
			return nil, err
		}
		found = append(found, e)
	}
	return found, rows.Err()
}

// apply records the document, its version and the ingestion job in one platform-admin
// transaction, re-deciding under a per-id lock so concurrent runs cannot both create it.
func (im *importer) apply(ctx context.Context, d Document, contentType string, uploaded bool) (result, error) {
	r := result{ID: d.ID}
	err := im.db.WithAdmin(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "knowledge-import:"+d.ID); err != nil {
			return err
		}
		found, err := lookup(ctx, tx, d.ID, true)
		if err != nil {
			return err
		}
		act, current, err := decide(d, found, im.retryFailed)
		if err != nil {
			return err
		}
		if act.needsObject() && !uploaded {
			return errStateChanged
		}
		switch act {
		case actionSkip:
			r.Outcome, r.DocumentID = "skipped", current.ID
			r.Detail = "imported by a concurrent run (status " + current.Status + ")"
			return nil
		case actionMetadata:
			r.Outcome, r.DocumentID, r.Detail = "metadata updated", current.ID, "same sha256; title, publisher, year and source refreshed"
			_, err := tx.Exec(ctx, `UPDATE knowledge_documents SET title=$2,author=$3,source=$4,publication_year=$5,updated_at=now()
			 WHERE id=$1`, current.ID, d.Title, d.Publisher, d.source(), d.Year)
			return err
		case actionImport:
			r.Outcome, r.DocumentID, r.Version = "imported", store.NewID(), 1
			if _, err := tx.Exec(ctx, `INSERT INTO knowledge_documents(id,organization_id,title,filename,content_type,object_key,
			 source,author,publication_year,status,created_by) VALUES($1,NULL,$2,$3,$4,$5,$6,$7,$8,'QUEUED',$9)`,
				r.DocumentID, d.Title, d.filename(), contentType, d.objectKey(), d.source(), d.Publisher, d.Year, im.actorID); err != nil {
				return err
			}
		default:
			// A new edition or a retry mirrors re-indexing: the next version is queued while the
			// previous active version keeps answering until the new one is fully indexed.
			r.DocumentID = current.ID
			r.Outcome = "new version"
			if act == actionRequeue {
				r.Outcome = "requeued"
			}
			if err := tx.QueryRow(ctx, `SELECT COALESCE(max(version),0)+1 FROM document_versions WHERE document_id=$1`,
				current.ID).Scan(&r.Version); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE knowledge_documents SET title=$2,filename=$3,content_type=$4,object_key=$5,source=$6,
			 author=$7,publication_year=$8,status='QUEUED',error='',updated_at=now() WHERE id=$1`,
				current.ID, d.Title, d.filename(), contentType, d.objectKey(), d.source(), d.Publisher, d.Year); err != nil {
				return err
			}
		}
		r.Detail = fmt.Sprintf("version %d queued for indexing", r.Version)
		if _, err := tx.Exec(ctx, `INSERT INTO document_versions(id,organization_id,document_id,version,status,index_version)
		 VALUES($1,NULL,$2,$3,'QUEUED',$4)`, store.NewID(), r.DocumentID, r.Version, im.indexVersion); err != nil {
			return err
		}
		_, err = im.queue.InsertTx(ctx, tx, knowledge.IngestArgs{DocumentID: r.DocumentID, OrganizationID: "", Version: r.Version}, nil)
		return err
	})
	return r, err
}
