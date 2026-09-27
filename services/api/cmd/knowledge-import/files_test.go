package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

func writeFile(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadOriginalStaysInsideTheRoot(t *testing.T) {
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "secret.md"), []byte("secret"))
	dir := t.TempDir()
	content := []byte("# Rondo\nFour against two.")
	d := fixture("read-entry", content)
	writeFile(t, filepath.Join(dir, filepath.FromSlash(d.File)), content)
	root := openRoot(t, dir)

	data, err := readOriginal(root, d, 1<<20)
	if err != nil || string(data) != string(content) {
		t.Fatalf("got %q %v", data, err)
	}
	if err := verify(d, data); err != nil {
		t.Fatalf("matching bytes rejected: %v", err)
	}

	missing := d
	missing.File = "library/test/absent.md"
	if _, err := readOriginal(root, missing, 1<<20); !errors.Is(err, errMissing) {
		t.Fatalf("want errMissing, got %v", err)
	}

	if err := os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(dir, "library", "escape.md")); err != nil {
		t.Fatal(err)
	}
	escape := d
	escape.File = "library/escape.md"
	if data, err := readOriginal(root, escape, 1<<20); err == nil {
		t.Fatalf("a symlink out of the library must not be followed, read %q", data)
	}

	folder := d
	folder.File = "library/test"
	if _, err := readOriginal(root, folder, 1<<20); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("a directory must be refused, got %v", err)
	}
	if _, err := readOriginal(root, d, 4); err == nil || !strings.Contains(err.Error(), "import limit") {
		t.Fatalf("the size limit must apply, got %v", err)
	}
}

func TestVerifyRejectsChangedBytes(t *testing.T) {
	d := fixture("verify-entry", []byte("original"))
	if err := verify(d, []byte("replaced")); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("changed content must fail on the checksum, got %v", err)
	}
	d.Bytes++
	if err := verify(d, []byte("original")); err == nil || !strings.Contains(err.Error(), "bytes") {
		t.Fatalf("a wrong recorded size must be reported, got %v", err)
	}
}

func TestFetch(t *testing.T) {
	content := []byte("# Coaching manual\nPlay small-sided games.")
	var agent string
	mux := http.NewServeMux()
	mux.HandleFunc("/manual.md", func(w http.ResponseWriter, r *http.Request) {
		agent = r.UserAgent()
		w.Write(content)
	})
	mux.HandleFunc("/changed.md", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("a different edition")) })
	mux.HandleFunc("/gone.md", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("/downgrade.md", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.org/manual.md", http.StatusFound)
	})
	mux.HandleFunc("/streamed.md", func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush() // no Content-Length: the cap must hold while streaming
		w.Write([]byte(strings.Repeat("x", 64)))
	})
	server := httptest.NewTLSServer(mux)
	defer server.Close()
	client := server.Client()
	client.CheckRedirect = httpsRedirects
	f := &fetcher{client: client, limit: 32}

	fetchInto := func(t *testing.T, route string, d Document) (string, error) {
		t.Helper()
		dir := t.TempDir()
		d.SourceURL = server.URL + route
		err := f.fetch(context.Background(), openRoot(t, dir), d)
		return dir, err
	}
	leftovers := func(t *testing.T, dir string) []string {
		t.Helper()
		var names []string
		filepath.WalkDir(dir, func(p string, entry os.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				names = append(names, p)
			}
			return nil
		})
		return names
	}

	t.Run("verified download", func(t *testing.T) {
		f.limit = 1 << 20
		d := fixture("fetch-entry", content)
		dir, err := fetchInto(t, "/manual.md", d)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(d.File)))
		if err != nil || string(saved) != string(content) {
			t.Fatalf("saved %q %v", saved, err)
		}
		if !strings.HasPrefix(agent, "Mozilla/5.0") {
			t.Fatalf("expected a browser user agent, got %q", agent)
		}
		if files := leftovers(t, dir); len(files) != 1 {
			t.Fatalf("only the original may remain, found %v", files)
		}
	})
	t.Run("checksum mismatch keeps nothing", func(t *testing.T) {
		d := fixture("fetch-entry", content)
		dir, err := fetchInto(t, "/changed.md", d)
		if err == nil || !strings.Contains(err.Error(), "sha256") {
			t.Fatalf("a changed file must be refused, got %v", err)
		}
		if files := leftovers(t, dir); len(files) != 0 {
			t.Fatalf("a refused download must leave nothing behind, found %v", files)
		}
	})
	t.Run("http error", func(t *testing.T) {
		if _, err := fetchInto(t, "/gone.md", fixture("fetch-entry", content)); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("redirect to plain http", func(t *testing.T) {
		if _, err := fetchInto(t, "/downgrade.md", fixture("fetch-entry", content)); err == nil || !strings.Contains(err.Error(), "non-HTTPS") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("size cap", func(t *testing.T) {
		f.limit = 32
		dir, err := fetchInto(t, "/streamed.md", fixture("fetch-entry", content))
		if err == nil || !strings.Contains(err.Error(), "import limit") {
			t.Fatalf("an oversized stream must be refused, got %v", err)
		}
		if files := leftovers(t, dir); len(files) != 0 {
			t.Fatalf("found %v", files)
		}
		if _, err := fetchInto(t, "/manual.md", fixture("fetch-entry", content)); err == nil || !strings.Contains(err.Error(), "import limit") {
			t.Fatalf("an announced oversized body must be refused, got %v", err)
		}
	})
	t.Run("plain http source", func(t *testing.T) {
		d := fixture("fetch-entry", content)
		d.SourceURL = "http://example.org/manual.md"
		if err := f.fetch(context.Background(), openRoot(t, t.TempDir()), d); err == nil {
			t.Fatal("a non-HTTPS source must be refused before any request")
		}
	})
}

func TestProcessWithoutDatabase(t *testing.T) {
	dir := t.TempDir()
	content := []byte("# Warm-up\nDynamic movement.")
	good := fixture("offline-entry", content)
	writeFile(t, filepath.Join(dir, filepath.FromSlash(good.File)), content)
	im := &importer{root: openRoot(t, dir), dryRun: true, today: testToday}

	if r := im.process(context.Background(), good); r.Failed || r.Outcome != "valid" || !strings.Contains(r.Detail, "database state not checked") {
		t.Fatalf("got %+v", r)
	}
	missing := fixture("absent-entry", content)
	missing.File = "library/test/absent-entry.md"
	if r := im.process(context.Background(), missing); !r.Failed || !strings.Contains(r.Detail, "-fetch") {
		t.Fatalf("a missing file must fail with the -fetch hint, got %+v", r)
	}
	im.fetch = newFetcher()
	if r := im.process(context.Background(), missing); r.Failed || !strings.Contains(r.Detail, "would download") {
		t.Fatalf("a dry run with -fetch must only report the download, got %+v", r)
	}
	scanned := good
	scanned.TextExtractable = boolp(false)
	if r := im.process(context.Background(), scanned); r.Failed || r.Outcome != "skipped" {
		t.Fatalf("a scanned original is skipped, got %+v", r)
	}
	tampered := good
	tampered.SHA256 = sum([]byte("something else"))
	if r := im.process(context.Background(), tampered); !r.Failed || !strings.Contains(r.Detail, "sha256") {
		t.Fatalf("a checksum mismatch must fail, got %+v", r)
	}
	invalid := good
	invalid.SourceURL = "ftp://example.org/x"
	if r := im.process(context.Background(), invalid); !r.Failed || !strings.Contains(r.Detail, "invalid manifest entry") {
		t.Fatalf("an invalid entry must fail, got %+v", r)
	}
	wrongType := fixture("wrong-type", []byte("not a pdf"))
	wrongType.File, wrongType.Format = "library/test/wrong-type.pdf", "pdf"
	writeFile(t, filepath.Join(dir, "library", "test", "wrong-type.pdf"), []byte("not a pdf"))
	if r := im.process(context.Background(), wrongType); !r.Failed || !strings.Contains(r.Detail, "signature") {
		t.Fatalf("a file that is not what its format says must fail, got %+v", r)
	}
}
