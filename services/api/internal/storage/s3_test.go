package storage

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func pdfOfSize(n int) []byte {
	data := make([]byte, n)
	copy(data, "%PDF-1.7\n")
	return data
}

func TestUploadLimitIsUnchangedForHTTP(t *testing.T) {
	if _, err := ValidateUpload("manual.pdf", pdfOfSize(MaxUpload)); err != nil {
		t.Fatalf("a 20 MiB upload must be accepted: %v", err)
	}
	_, err := ValidateUpload("manual.pdf", pdfOfSize(MaxUpload+1))
	if err == nil || err.Error() != "file must be nonempty and at most 20 MiB" {
		t.Fatalf("HTTP uploads must keep the 20 MiB limit and message, got %v", err)
	}
	if _, err := ValidateUpload("manual.pdf", nil); err == nil {
		t.Fatal("an empty upload must be rejected")
	}
}

func TestImportAcceptsLargerOriginals(t *testing.T) {
	kind, err := ValidateImport("manual.pdf", pdfOfSize(MaxUpload+1))
	if err != nil || kind != "application/pdf" {
		t.Fatalf("a trusted import above 20 MiB must be accepted, got %q %v", kind, err)
	}
	if _, err := validate("manual.pdf", pdfOfSize(2<<20+1), 2<<20); err == nil || !strings.Contains(err.Error(), "at most 2 MiB") {
		t.Fatalf("the limit must be enforced and named, got %v", err)
	}
}

func TestImportKeepsTypeAndSignatureRules(t *testing.T) {
	cases := []struct {
		name, file string
		data       []byte
		kind       string
	}{
		{"pdf", "a.pdf", []byte("%PDF-1.4 body"), "application/pdf"},
		{"html", "a.html", []byte("<p>Rondo</p>"), "text/html"},
		{"htm", "a.HTM", []byte("<p>Rondo</p>"), "text/html"},
		{"markdown", "a.md", []byte("# Rondo"), "text/plain"},
		{"text", "a.txt", []byte("Rondo"), "text/plain"},
		{"docx", "a.docx", docx(t), "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
		{"pdf without signature", "a.pdf", []byte("<html>"), ""},
		{"zip that is not docx", "a.docx", zipWith(t, "other.xml"), ""},
		{"binary text", "a.txt", []byte{'a', 0, 'b'}, ""},
		{"unsupported extension", "a.exe", []byte("MZ"), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			kind, err := ValidateImport(c.file, c.data)
			if c.kind == "" {
				if err == nil {
					t.Fatalf("expected rejection, got %q", kind)
				}
				return
			}
			if err != nil || kind != c.kind {
				t.Fatalf("got %q %v, want %q", kind, err, c.kind)
			}
		})
	}
}

func zipWith(t *testing.T, names ...string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	w := zip.NewWriter(&buffer)
	for _, name := range names {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte("<x/>")); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func docx(t *testing.T) []byte { return zipWith(t, "[Content_Types].xml", "word/document.xml") }
