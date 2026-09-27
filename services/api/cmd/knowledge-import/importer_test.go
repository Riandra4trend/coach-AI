package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/football-coach-ai/api/internal/store"
)

// memoryStore stands in for S3 so the tests never write into a shared bucket.
type memoryStore struct {
	mu      sync.Mutex
	objects map[string][]byte
	fail    error
}

func (m *memoryStore) Put(_ context.Context, key, _ string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	m.objects[key] = append([]byte(nil), data...)
	return nil
}

func (m *memoryStore) get(key string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, ok := m.objects[key]
	return data, ok
}

type live struct {
	im    *importer
	db    *store.Store
	files *memoryStore
	dir   string
	email string
}

// liveImporter runs against a migrated database through the application role, so row-level
// security applies exactly as in production. Only the object store is replaced.
func liveImporter(t *testing.T) live {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to the coach_app role on a migrated test database to run the import tests")
	}
	ctx := context.Background()
	db, err := store.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Pool.Close)
	email := "import-" + uuid.NewString()[:8] + "@example.test"
	var actor string
	if err := db.Pool.QueryRow(ctx, `INSERT INTO users(id,email,name) VALUES($1,$2,'Import test') RETURNING id::text`,
		store.NewID(), email).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	queue, err := river.NewClient(riverpgxv5.New(db.Pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	files := &memoryStore{objects: map[string][]byte{}}
	dir := t.TempDir()
	im := &importer{db: db, files: files, queue: queue, root: openRoot(t, dir), actorID: actor,
		indexVersion: "wf-import-test", today: time.Now().UTC()}
	return live{im: im, db: db, files: files, dir: dir, email: email}
}

func (l live) document(t *testing.T, id string, content []byte) Document {
	t.Helper()
	d := fixture(id, content)
	writeFile(t, filepath.Join(l.dir, filepath.FromSlash(d.File)), content)
	return d
}

func uniqueID(prefix string) string {
	return prefix + "-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
}

type row struct {
	org                                                                  *string
	title, filename, kind, key, source, author, status, creator, errText string
	year                                                                 *int
}

func (l live) row(t *testing.T, id string) row {
	t.Helper()
	var r row
	if err := l.db.WithAdmin(context.Background(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT organization_id::text,title,filename,content_type,object_key,source,author,
		 status,created_by::text,error,publication_year FROM knowledge_documents WHERE id=$1`, id).
			Scan(&r.org, &r.title, &r.filename, &r.kind, &r.key, &r.source, &r.author, &r.status, &r.creator, &r.errText, &r.year)
	}); err != nil {
		t.Fatal(err)
	}
	return r
}

func (l live) versions(t *testing.T, id string) []int {
	t.Helper()
	var versions []int
	if err := l.db.WithAdmin(context.Background(), func(tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(), `SELECT version FROM document_versions
		 WHERE document_id=$1 AND organization_id IS NULL AND status='QUEUED' AND index_version='wf-import-test' ORDER BY version`, id)
		if err != nil {
			return err
		}
		versions, err = pgx.CollectRows(rows, pgx.RowTo[int])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return versions
}

// jobs returns the queued ingestion jobs for a document, as the worker will receive them.
func (l live) jobs(t *testing.T, id string) []map[string]any {
	t.Helper()
	rows, err := l.db.Pool.Query(context.Background(), `SELECT args FROM river_job
	 WHERE kind='knowledge_ingest' AND args->>'document_id'=$1 ORDER BY id`, id)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		t.Fatal(err)
	}
	jobs := make([]map[string]any, len(raw))
	for i, data := range raw {
		if err := json.Unmarshal(data, &jobs[i]); err != nil {
			t.Fatal(err)
		}
	}
	return jobs
}

func (l live) count(t *testing.T, manifestID string) int {
	t.Helper()
	var n int
	if err := l.db.WithAdmin(context.Background(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM knowledge_documents
		 WHERE organization_id IS NULL AND starts_with(object_key,$1)`, keyPrefix(manifestID)).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestImportLifecycle(t *testing.T) {
	l := liveImporter(t)
	ctx := context.Background()
	id := uniqueID("lifecycle")
	first := []byte("# Foundation phase\nShort sessions with many touches of the ball.")
	d := l.document(t, id, first)

	l.im.dryRun = true
	if r := l.im.process(ctx, d); r.Failed || r.Outcome != "would import" {
		t.Fatalf("dry run: %+v", r)
	}
	l.im.dryRun = false
	if l.count(t, id) != 0 || len(l.files.objects) != 0 {
		t.Fatal("a dry run must not write anything")
	}

	imported := l.im.process(ctx, d)
	if imported.Failed || imported.Outcome != "imported" || imported.Version != 1 || !validUUID(imported.DocumentID) {
		t.Fatalf("import: %+v", imported)
	}
	if stored, ok := l.files.get(d.objectKey()); !ok || string(stored) != string(first) {
		t.Fatalf("the original must be stored at %s", d.objectKey())
	}
	r := l.row(t, imported.DocumentID)
	if r.org != nil || r.title != d.Title || r.author != "Test Federation" || r.source != "Test Federation — https://example.org/coaching" ||
		r.year == nil || *r.year != 2023 || r.filename != id+".md" || r.kind != "text/plain" || r.key != d.objectKey() ||
		r.status != "QUEUED" || r.creator != l.im.actorID {
		t.Fatalf("unexpected global document row %+v", r)
	}
	if v := l.versions(t, imported.DocumentID); len(v) != 1 || v[0] != 1 {
		t.Fatalf("want version 1 queued, got %v", v)
	}
	jobs := l.jobs(t, imported.DocumentID)
	if len(jobs) != 1 || jobs[0]["organization_id"] != "" || jobs[0]["version"] != float64(1) {
		t.Fatalf("want one global ingestion job for version 1, got %v", jobs)
	}

	if again := l.im.process(ctx, d); again.Failed || again.Outcome != "skipped" || again.DocumentID != imported.DocumentID {
		t.Fatalf("re-import of the same bytes must skip: %+v", again)
	}

	retitled := d
	retitled.Title, retitled.Year = "Grassroots Coaching Manual (revised title)", nil
	if m := l.im.process(ctx, retitled); m.Failed || m.Outcome != "metadata updated" {
		t.Fatalf("metadata change: %+v", m)
	}
	if r := l.row(t, imported.DocumentID); r.title != retitled.Title || r.year != nil || r.key != d.objectKey() {
		t.Fatalf("metadata must change without touching the original: %+v", r)
	}
	if len(l.versions(t, imported.DocumentID)) != 1 || len(l.jobs(t, imported.DocumentID)) != 1 {
		t.Fatal("a metadata change must not re-index")
	}

	second := []byte("# Foundation phase\nShort sessions, many touches, and more decisions per minute.")
	edition := l.document(t, id, second)
	edition.Title = retitled.Title
	l.im.dryRun = true
	if plan := l.im.process(ctx, edition); plan.Outcome != "would add version" || !strings.Contains(plan.Detail, d.SHA256) {
		t.Fatalf("dry run of a new edition: %+v", plan)
	}
	l.im.dryRun = false
	updated := l.im.process(ctx, edition)
	if updated.Failed || updated.Outcome != "new version" || updated.Version != 2 || updated.DocumentID != imported.DocumentID {
		t.Fatalf("new edition: %+v", updated)
	}
	if r := l.row(t, imported.DocumentID); r.key != edition.objectKey() || r.status != "QUEUED" || r.year == nil {
		t.Fatalf("the document must point at the new original: %+v", r)
	}
	if _, ok := l.files.get(d.objectKey()); !ok {
		t.Fatal("the superseded original is kept")
	}
	if jobs := l.jobs(t, imported.DocumentID); len(jobs) != 2 || jobs[1]["version"] != float64(2) {
		t.Fatalf("want a version 2 job, got %v", jobs)
	}

	// A failed index is left alone unless the operator asks for a retry.
	if err := l.db.WithAdmin(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE knowledge_documents SET status='FAILED',error='embedding quota' WHERE id=$1`, imported.DocumentID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if s := l.im.process(ctx, edition); s.Outcome != "skipped" || !strings.Contains(s.Detail, "FAILED") {
		t.Fatalf("without -retry-failed: %+v", s)
	}
	l.im.retryFailed = true
	if q := l.im.process(ctx, edition); q.Failed || q.Outcome != "requeued" || q.Version != 3 {
		t.Fatalf("with -retry-failed: %+v", q)
	}
	if r := l.row(t, imported.DocumentID); r.status != "QUEUED" || r.errText != "" {
		t.Fatalf("a retry clears the failure: %+v", r)
	}
}

func validUUID(id string) bool { _, err := uuid.Parse(id); return err == nil }

// Organizations can read the global library but never change it: only the platform
// administration path the importer uses can write rows without an organization.
func TestTenantsCannotModifyGlobalDocuments(t *testing.T) {
	l := liveImporter(t)
	ctx := context.Background()
	d := l.document(t, uniqueID("tenant"), []byte("# Heading guidance\nNo heading in training for the youngest ages."))
	imported := l.im.process(ctx, d)
	if imported.Failed {
		t.Fatalf("import: %+v", imported)
	}
	org := uuid.NewString()
	var title string
	var updated int64
	err := l.db.WithOrg(ctx, org, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT title FROM knowledge_documents WHERE id=$1`, imported.DocumentID).Scan(&title); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE knowledge_documents SET title='changed by a tenant' WHERE id=$1`, imported.DocumentID)
		updated = tag.RowsAffected()
		return err
	})
	if err != nil || title != d.Title || updated != 0 {
		t.Fatalf("tenant must read but not update the global document: title=%q updated=%d err=%v", title, updated, err)
	}
	err = l.db.WithOrg(ctx, org, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO knowledge_documents(id,organization_id,title,filename,content_type,object_key,created_by)
		 VALUES($1,NULL,'forged','f.md','text/plain','global/documents/forged/x/f.md',$2)`, store.NewID(), l.im.actorID)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "row-level security") {
		t.Fatalf("a tenant must not create global documents, got %v", err)
	}
}

func TestConcurrentImportsCreateOneDocument(t *testing.T) {
	l := liveImporter(t)
	id := uniqueID("concurrent")
	d := l.document(t, id, []byte("# Rondo\nFour against two in a ten metre square."))
	results := make([]result, 4)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = l.im.process(context.Background(), d)
		}()
	}
	wg.Wait()
	imported := 0
	for _, r := range results {
		switch {
		case r.Failed:
			t.Fatalf("concurrent run failed: %+v", r)
		case r.Outcome == "imported":
			imported++
		case r.Outcome != "skipped":
			t.Fatalf("unexpected outcome %+v", r)
		}
	}
	if imported != 1 || l.count(t, id) != 1 {
		t.Fatalf("want exactly one document, got %d imported and %d rows", imported, l.count(t, id))
	}
}

func TestImportFailuresWriteNothing(t *testing.T) {
	l := liveImporter(t)
	ctx := context.Background()
	d := l.document(t, uniqueID("failure"), []byte("# Cool-down\nWalk and stretch."))

	l.files.fail = errors.New("bucket unavailable")
	if r := l.im.process(ctx, d); !r.Failed || !strings.Contains(r.Detail, "object storage") {
		t.Fatalf("storage failure: %+v", r)
	}
	l.files.fail = nil
	if l.count(t, d.ID) != 0 {
		t.Fatal("a failed upload must not leave a document row")
	}
	// The transaction refuses to point a document at an original it did not upload.
	if _, err := l.im.apply(ctx, d, "text/plain", false); !errors.Is(err, errStateChanged) || l.count(t, d.ID) != 0 {
		t.Fatalf("want errStateChanged and no row, got %v", err)
	}
	tampered := d
	tampered.SHA256 = sum([]byte("another edition"))
	if r := l.im.process(ctx, tampered); !r.Failed || l.count(t, d.ID) != 0 {
		t.Fatalf("checksum mismatch: %+v", r)
	}
}

func TestResolveActor(t *testing.T) {
	l := liveImporter(t)
	ctx := context.Background()
	id, err := resolveActor(ctx, l.db, strings.ToUpper(l.email))
	if err != nil || id != l.im.actorID {
		t.Fatalf("the actor is found case-insensitively, got %q %v", id, err)
	}
	if _, err := resolveActor(ctx, l.db, "nobody-"+uuid.NewString()+"@example.test"); err == nil || !strings.Contains(err.Error(), "-actor-email") {
		t.Fatalf("an unknown actor needs an actionable error, got %v", err)
	}
}

// An organization's own document may carry any object key, even one shaped like the global
// library's; the importer must neither mistake it for the imported original nor touch it.
func TestTenantDocumentWithAGlobalKeyIsIgnored(t *testing.T) {
	l := liveImporter(t)
	ctx := context.Background()
	d := l.document(t, uniqueID("spoof"), []byte("# Spoof\nA tenant document that mimics a global key."))
	org, tenantDoc := uuid.NewString(), store.NewID()
	if err := l.db.WithOrg(ctx, org, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO organizations(id,name) VALUES($1,'Spoof FC')`, org); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO knowledge_documents(id,organization_id,title,filename,content_type,object_key,source,author,status,created_by)
		 VALUES($1,$2,'Tenant copy','x.md','text/plain',$3,$4,$5,'PROCESSED',$6)`,
			tenantDoc, org, d.objectKey(), d.source(), d.Publisher, l.im.actorID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	imported := l.im.process(ctx, d)
	if imported.Failed || imported.Outcome != "imported" || imported.DocumentID == tenantDoc || l.count(t, d.ID) != 1 {
		t.Fatalf("the tenant row must not count as the global import: %+v", imported)
	}
	var title string
	if err := l.db.WithOrg(ctx, org, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT title FROM knowledge_documents WHERE id=$1`, tenantDoc).Scan(&title)
	}); err != nil || title != "Tenant copy" {
		t.Fatalf("the tenant document must be untouched, got %q %v", title, err)
	}
}

// Two runs with different editions of one id race: one creates the document, the other
// re-decides under the lock and records its edition as the next version, never a duplicate.
func TestConcurrentEditionsBecomeVersions(t *testing.T) {
	l := liveImporter(t)
	id := uniqueID("editions")
	a := l.document(t, id, []byte("# Edition A\nFirst printing."))
	b := fixture(id, []byte("# Edition B\nRevised printing."))
	b.File = "library/test/" + id + "-revised.md"
	writeFile(t, filepath.Join(l.dir, filepath.FromSlash(b.File)), []byte("# Edition B\nRevised printing."))
	results := make([]result, 2)
	var wg sync.WaitGroup
	for i, d := range []Document{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = l.im.process(context.Background(), d)
		}()
	}
	wg.Wait()
	outcomes := map[string]int{}
	for _, r := range results {
		if r.Failed {
			t.Fatalf("concurrent edition failed: %+v", r)
		}
		outcomes[r.Outcome]++
	}
	if outcomes["imported"] != 1 || outcomes["new version"] != 1 || results[0].DocumentID != results[1].DocumentID || l.count(t, id) != 1 {
		t.Fatalf("want one document with two versions, got %+v", results)
	}
	if v := l.versions(t, results[0].DocumentID); len(v) != 2 || v[0] != 1 || v[1] != 2 {
		t.Fatalf("want versions 1 and 2 queued, got %v", v)
	}
}
