package main

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
	"testing"
	"time"
)

var testToday = time.Date(2026, 9, 22, 0, 0, 0, 0, time.UTC)

func sum(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func intp(v int) *int    { return &v }
func boolp(v bool) *bool { return &v }

// fixture is a complete, valid manifest entry for content.
func fixture(id string, content []byte) Document {
	return Document{
		ID: id, Title: "Grassroots Coaching Manual", Publisher: "Test Federation", PublisherType: "NATIONAL_ASSOCIATION",
		Year: intp(2023), Language: "en", SourceURL: "https://example.org/files/" + id + ".md",
		LandingURL: "https://example.org/coaching", File: "library/test/" + id + ".md", Format: "md",
		SHA256: sum(content), Bytes: int64(len(content)), TextExtractable: boolp(true),
		AgeGroups: []string{"U8", "U10"}, Topics: []string{"curriculum", "small-sided games"},
		Summary: "Session design for young players.", LicenseNote: "Publicly available; internal reference only.",
		Verification: "Downloaded from the publisher's coaching page.", RetrievedAt: "2026-09-22",
	}
}

func TestParseManifestRejectsUnknownFieldsAndTrailingContent(t *testing.T) {
	valid := `{"version":1,"generated_at":"2026-09-22T10:00:00Z","documents":[]}`
	if _, err := parseManifest([]byte(valid)); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	if _, err := parseManifest([]byte(`{"version":1,"generated_at":"2026-09-22","documents":[{"id":"a","landing_ulr":"x"}]}`)); err == nil ||
		!strings.Contains(err.Error(), "landing_ulr") {
		t.Fatalf("a misspelt field must be named in the error, got %v", err)
	}
	for _, tail := range []string{`{}`, `}`, `]`, ` x`, `1`} {
		if _, err := parseManifest([]byte(valid + tail)); err == nil {
			t.Fatalf("content %q after the manifest object must be rejected", tail)
		}
	}
	if _, err := parseManifest([]byte(valid + "\n\t ")); err != nil {
		t.Fatalf("trailing whitespace is harmless: %v", err)
	}
}

func TestCheckManifestStopsOnAmbiguity(t *testing.T) {
	a, b := fixture("doc-a", []byte("a")), fixture("doc-b", []byte("b"))
	good := Manifest{Version: 1, GeneratedAt: "2026-09-22", Documents: []Document{a, b}}
	if err := checkManifest(good); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	sameFile := b
	sameFile.File = strings.ToUpper(a.File[:1]) + a.File[1:]
	sameHash := b
	sameHash.SHA256 = a.SHA256
	cases := map[string]struct {
		manifest Manifest
		want     string
	}{
		"version":       {Manifest{Version: 2, GeneratedAt: "2026-09-22", Documents: []Document{a}}, "version must be 1"},
		"generated_at":  {Manifest{Version: 1, GeneratedAt: "yesterday", Documents: []Document{a}}, "generated_at"},
		"empty":         {Manifest{Version: 1, GeneratedAt: "2026-09-22"}, "documents is empty"},
		"missing id":    {Manifest{Version: 1, GeneratedAt: "2026-09-22", Documents: []Document{{}}}, "has no id"},
		"duplicate id":  {Manifest{Version: 1, GeneratedAt: "2026-09-22", Documents: []Document{a, a}}, `id "doc-a" is used by`},
		"same file":     {Manifest{Version: 1, GeneratedAt: "2026-09-22", Documents: []Document{a, sameFile}}, "point at the same file"},
		"same checksum": {Manifest{Version: 1, GeneratedAt: "2026-09-22", Documents: []Document{a, sameHash}}, "same sha256"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := checkManifest(c.manifest)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want %q, got %v", c.want, err)
			}
		})
	}
}

func TestCheckDocumentFields(t *testing.T) {
	if problems := checkDocument(fixture("valid-entry", []byte("x")), testToday); len(problems) > 0 {
		t.Fatalf("valid entry rejected: %v", problems)
	}
	undated := fixture("undated-entry", []byte("x"))
	undated.Year, undated.Pages, undated.LandingURL, undated.Notes = nil, nil, "", ""
	if problems := checkDocument(undated, testToday); len(problems) > 0 {
		t.Fatalf("optional fields must be optional: %v", problems)
	}
	cases := []struct {
		name   string
		change func(*Document)
		want   string
	}{
		{"id with capitals", func(d *Document) { d.ID = "FIFA-Manual" }, "id must be"},
		{"id with double hyphen", func(d *Document) { d.ID = "fifa--manual" }, "id must be"},
		{"short id", func(d *Document) { d.ID = "ab" }, "id must be"},
		{"missing title", func(d *Document) { d.Title = "  " }, "title is required"},
		{"padded title", func(d *Document) { d.Title = " Manual" }, "title has leading"},
		{"long title", func(d *Document) { d.Title = strings.Repeat("t", 201) }, "title must be at most 200"},
		{"missing publisher", func(d *Document) { d.Publisher = "" }, "publisher is required"},
		{"publisher type", func(d *Document) { d.PublisherType = "federation" }, "publisher_type"},
		{"year too early", func(d *Document) { d.Year = intp(1700) }, "year must be between"},
		{"year in future", func(d *Document) { d.Year = intp(2030) }, "year must be between"},
		{"language", func(d *Document) { d.Language = "English" }, "language"},
		{"http source", func(d *Document) { d.SourceURL = "http://example.org/a.md" }, "source_url must be"},
		{"source with credentials", func(d *Document) { d.SourceURL = "https://user:pw@example.org/a.md" }, "source_url must be"},
		{"relative landing", func(d *Document) { d.LandingURL = "/coaching" }, "landing_url must be"},
		{"unescaped space", func(d *Document) { d.SourceURL = "https://example.org/a manual.pdf" }, "source_url must be"},
		{"port without host", func(d *Document) { d.SourceURL = "https://:443/a.md" }, "source_url must be"},
		{"escaping file", func(d *Document) { d.File = "../secrets.md" }, "file path must not contain"},
		{"unknown format", func(d *Document) { d.Format = "epub" }, "format must be one of"},
		{"extension mismatch", func(d *Document) { d.Format = "pdf" }, "must end in .pdf"},
		{"uppercase sha", func(d *Document) { d.SHA256 = strings.ToUpper(d.SHA256) }, "sha256 must be"},
		{"short sha", func(d *Document) { d.SHA256 = "abc" }, "sha256 must be"},
		{"zero bytes", func(d *Document) { d.Bytes = 0 }, "bytes must be between"},
		{"too many bytes", func(d *Document) { d.Bytes = 100<<20 + 1 }, "bytes must be between"},
		{"zero pages", func(d *Document) { d.Pages = intp(0) }, "pages must be positive"},
		{"missing extractable", func(d *Document) { d.TextExtractable = nil }, "text_extractable is required"},
		{"no age groups", func(d *Document) { d.AgeGroups = nil }, "age_groups needs"},
		{"unknown age group", func(d *Document) { d.AgeGroups = []string{"U9"} }, `age group "U9"`},
		{"repeated age group", func(d *Document) { d.AgeGroups = []string{"U8", "U8"} }, "listed twice"},
		{"no topics", func(d *Document) { d.Topics = nil }, "topics needs"},
		{"empty topic", func(d *Document) { d.Topics = []string{""} }, "topic is required"},
		{"repeated topic", func(d *Document) { d.Topics = []string{"rondo", "rondo"} }, "listed twice"},
		{"missing summary", func(d *Document) { d.Summary = "" }, "summary is required"},
		{"missing license", func(d *Document) { d.LicenseNote = "" }, "license_note is required"},
		{"missing verification", func(d *Document) { d.Verification = "" }, "verification is required"},
		{"bad retrieval date", func(d *Document) { d.RetrievedAt = "22/09/2026" }, "retrieved_at must be"},
		{"future retrieval", func(d *Document) { d.RetrievedAt = "2026-10-30" }, "is in the future"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := fixture("valid-entry", []byte("x"))
			c.change(&d)
			problems := strings.Join(checkDocument(d, testToday), "\n")
			if !strings.Contains(problems, c.want) {
				t.Fatalf("want a problem containing %q, got %q", c.want, problems)
			}
		})
	}
}

func TestCheckPathStaysInsideTheManifestDirectory(t *testing.T) {
	valid := []string{"library/fifa/manual.pdf", "manual.md", "library/the-fa/england-dna_2020.pdf"}
	for _, p := range valid {
		if err := checkPath(p); err != nil {
			t.Errorf("%q rejected: %v", p, err)
		}
	}
	invalid := []string{
		"", "/etc/passwd", "../outside.pdf", "library/../../outside.pdf", "library/./manual.pdf",
		"library//manual.pdf", "library/", ".hidden/manual.pdf", "library/.env", `library\manual.pdf`,
		"C:/library/manual.pdf", "library/manual.pdf\x00.md", strings.Repeat("a/", 300) + "x.pdf",
	}
	for _, p := range invalid {
		if err := checkPath(p); err == nil {
			t.Errorf("%q accepted", p)
		}
	}
}

func TestObjectKeyCarriesIdentity(t *testing.T) {
	d := fixture("fifa-grassroots-manual", []byte("content"))
	d.File = "library/fifa/FIFA Grassroots (2023).md"
	key := d.objectKey()
	if !strings.HasPrefix(key, keyPrefix(d.ID)) {
		t.Fatalf("key %q must start with the id prefix", key)
	}
	if keyHash(key) != d.SHA256 {
		t.Fatalf("key %q must carry the full sha256", key)
	}
	if !strings.HasSuffix(key, "/FIFA-Grassroots--2023-.md") {
		t.Fatalf("filename must be sanitised, got %q", key)
	}
	if keyHash("organizations/x/documents/y/z.pdf") != "" || keyHash("global/documents/a/b") != "" {
		t.Fatal("keys not made by the importer carry no hash")
	}
	if got := d.source(); got != "Test Federation (https://example.org/coaching)" {
		t.Fatalf("source prefers the landing page, got %q", got)
	}
	d.LandingURL = ""
	if got := d.source(); got != "Test Federation ("+d.SourceURL+")" {
		t.Fatalf("source falls back to source_url, got %q", got)
	}
	if strings.ContainsRune(d.source(), rune(0x2014)) {
		t.Fatal("the stored source must not use an em dash")
	}
}

func TestDecide(t *testing.T) {
	d := fixture("decide-entry", []byte("content"))
	current := existing{ID: "doc", ObjectKey: d.objectKey(), Status: "PROCESSED", Title: d.Title, Author: d.Publisher,
		Source: d.source(), Year: intp(2023)}
	changed := func(f func(*existing)) []existing {
		e := current
		f(&e)
		return []existing{e}
	}
	cases := []struct {
		name  string
		found []existing
		retry bool
		want  action
	}{
		{"new", nil, false, actionImport},
		{"identical", []existing{current}, false, actionSkip},
		{"new edition", changed(func(e *existing) { e.ObjectKey = keyPrefix(d.ID) + sum([]byte("old")) + "/a.md" }), false, actionVersion},
		{"renamed file, same bytes", changed(func(e *existing) { e.ObjectKey = keyPrefix(d.ID) + d.SHA256 + "/old-name.md" }), false, actionSkip},
		{"failed without retry", changed(func(e *existing) { e.Status = "FAILED" }), false, actionSkip},
		{"failed with retry", changed(func(e *existing) { e.Status = "FAILED" }), true, actionRequeue},
		{"keyword only without retry", changed(func(e *existing) { e.Status = "KEYWORD_ONLY" }), false, actionSkip},
		{"keyword only with retry", changed(func(e *existing) { e.Status = "KEYWORD_ONLY" }), true, actionRequeue},
		{"processed with retry", []existing{current}, true, actionSkip},
		{"title changed", changed(func(e *existing) { e.Title = "Old title" }), false, actionMetadata},
		{"year removed", changed(func(e *existing) { e.Year = nil }), false, actionMetadata},
		{"source changed", changed(func(e *existing) { e.Source = "Other" }), false, actionMetadata},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _, err := decide(d, c.found, c.retry)
			if err != nil || got != c.want {
				t.Fatalf("got %q %v, want %q", got, err, c.want)
			}
		})
	}
	if _, _, err := decide(d, []existing{current, current}, false); err == nil {
		t.Fatal("two live documents for one id must be refused")
	}
}

func TestParseFlagsAndSelection(t *testing.T) {
	if _, err := parseFlags(nil, io.Discard); err == nil || !strings.Contains(err.Error(), "-actor-email is required") {
		t.Fatalf("a real import must name its actor, got %v", err)
	}
	o, err := parseFlags([]string{"-dry-run", "-only", "b, a,b,,"}, io.Discard)
	if err != nil {
		t.Fatalf("a dry run needs no actor: %v", err)
	}
	if strings.Join(o.only, ",") != "b,a" {
		t.Fatalf("-only must be trimmed and de-duplicated, got %v", o.only)
	}
	o, err = parseFlags([]string{"-actor-email", " Coach@Example.org "}, io.Discard)
	if err != nil || o.actorEmail != "coach@example.org" || o.manifest != "../../knowledge/manifest.json" {
		t.Fatalf("unexpected options %+v %v", o, err)
	}
	if _, err := parseFlags([]string{"-dry-run", "extra"}, io.Discard); err == nil {
		t.Fatal("stray arguments must be rejected")
	}

	m := Manifest{Documents: []Document{{ID: "a"}, {ID: "b"}, {ID: "c"}}}
	selected, err := selectDocuments(m, []string{"c", "a"})
	if err != nil || len(selected) != 2 || selected[0].ID != "c" || selected[1].ID != "a" {
		t.Fatalf("selection must follow -only, got %+v %v", selected, err)
	}
	if _, err := selectDocuments(m, []string{"a", "zz"}); err == nil || !strings.Contains(err.Error(), "zz") {
		t.Fatalf("unknown ids must be named, got %v", err)
	}
	if all, _ := selectDocuments(m, nil); len(all) != 3 {
		t.Fatal("no -only selects everything")
	}
}

func TestReportCountsFailures(t *testing.T) {
	var out strings.Builder
	failures := report(&out, []result{
		{ID: "a", Outcome: "imported", DocumentID: "d1", Detail: "version 1 queued for indexing"},
		{ID: "b", Outcome: "failed", Detail: "missing", Failed: true},
		{ID: "c", Outcome: "imported", DocumentID: "d2"},
	})
	if failures != 1 {
		t.Fatalf("want 1 failure, got %d", failures)
	}
	if !strings.Contains(out.String(), "Summary: 2 imported, 1 failed") {
		t.Fatalf("unexpected report:\n%s", out.String())
	}
}

func TestExitStatus(t *testing.T) {
	var stderr strings.Builder
	if code := run([]string{"-h"}, io.Discard, &stderr); code != 0 || !strings.Contains(stderr.String(), "-actor-email") {
		t.Fatalf("help: code %d, output %q", code, stderr.String())
	}
	stderr.Reset()
	if code := run(nil, io.Discard, &stderr); code != 2 || !strings.Contains(stderr.String(), "-actor-email is required") {
		t.Fatalf("usage error: code %d, output %q", code, stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"-dry-run", "-manifest", t.TempDir() + "/absent.json"}, io.Discard, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "absent.json does not exist") {
		t.Fatalf("a missing manifest must stop the run with status 1 and say why, got %d %q", code, stderr.String())
	}
	// Whole-manifest problems are reported one per line, not escaped into a single log value.
	manifest := t.TempDir() + "/manifest.json"
	writeFile(t, manifest, []byte(`{"version":2,"generated_at":"soon","documents":[]}`))
	stderr.Reset()
	if code := run([]string{"-dry-run", "-manifest", manifest}, io.Discard, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "\nversion must be 1, found 2\ngenerated_at must be") {
		t.Fatalf("manifest problems must be listed line by line, got %d %q", code, stderr.String())
	}
}
