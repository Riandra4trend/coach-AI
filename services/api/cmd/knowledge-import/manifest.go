package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/football-coach-ai/api/internal/storage"
)

// Manifest is knowledge/manifest.json: the provenance record of the global coaching library.
// Its checksums, not whatever a URL serves today, decide which bytes are indexed.
type Manifest struct {
	Version     int        `json:"version"`
	GeneratedAt string     `json:"generated_at"`
	Documents   []Document `json:"documents"`
}

type Document struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Publisher       string   `json:"publisher"`
	PublisherType   string   `json:"publisher_type"`
	Year            *int     `json:"year"`
	Language        string   `json:"language"`
	SourceURL       string   `json:"source_url"`
	LandingURL      string   `json:"landing_url"`
	File            string   `json:"file"`
	Format          string   `json:"format"`
	SHA256          string   `json:"sha256"`
	Bytes           int64    `json:"bytes"`
	Pages           *int     `json:"pages"`
	TextExtractable *bool    `json:"text_extractable"`
	AgeGroups       []string `json:"age_groups"`
	Topics          []string `json:"topics"`
	Summary         string   `json:"summary"`
	LicenseNote     string   `json:"license_note"`
	Notes           string   `json:"notes"`
	Verification    string   `json:"verification"`
	RetrievedAt     string   `json:"retrieved_at"`
}

const maxManifestBytes = 8 << 20

var (
	idPattern       = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	sha256Pattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	constantPattern = regexp.MustCompile(`^[A-Z]+(_[A-Z]+)*$`)
	languagePattern = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

	// The worker picks an extractor from the content type, which storage derives from the
	// extension, so each format admits only the extensions that lead to its extractor.
	formatExtensions = map[string][]string{
		"pdf": {".pdf"}, "html": {".html", ".htm"}, "docx": {".docx"}, "txt": {".txt"}, "md": {".md"},
	}
	ageGroups = map[string]bool{
		"U6": true, "U8": true, "U10": true, "U12": true, "U14": true, "U16": true, "U19": true, "ADULT": true, "ALL": true,
	}
)

func loadManifest(file string) (Manifest, error) {
	var m Manifest
	f, err := os.Open(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return m, fmt.Errorf("manifest %s does not exist; pass -manifest with its path", file)
		}
		return m, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxManifestBytes+1))
	if err != nil {
		return m, err
	}
	if len(data) > maxManifestBytes {
		return m, fmt.Errorf("manifest %s is larger than %d MiB", file, maxManifestBytes>>20)
	}
	return parseManifest(data)
}

// parseManifest rejects unknown fields: a misspelt "landing_url" would otherwise drop
// provenance without anyone noticing.
func parseManifest(data []byte) (Manifest, error) {
	var m Manifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return m, fmt.Errorf("manifest is not valid: %w", err)
	}
	// More() would miss a stray closing '}' or ']', so require the end of input explicitly.
	if _, err := decoder.Token(); err != io.EOF {
		return m, fmt.Errorf("manifest has content after its top-level object")
	}
	return m, nil
}

// checkManifest reports problems that make the manifest as a whole ambiguous. They stop the
// run before anything is written; problems inside one entry fail only that entry.
func checkManifest(m Manifest) error {
	var problems []error
	if m.Version != 1 {
		problems = append(problems, fmt.Errorf("version must be 1, found %d", m.Version))
	}
	if !validTimestamp(m.GeneratedAt) {
		problems = append(problems, fmt.Errorf("generated_at must be an RFC 3339 timestamp or a YYYY-MM-DD date"))
	}
	if len(m.Documents) == 0 {
		problems = append(problems, fmt.Errorf("documents is empty"))
	}
	ids, files, hashes := map[string]int{}, map[string]string{}, map[string]string{}
	for index, d := range m.Documents {
		if d.ID == "" {
			problems = append(problems, fmt.Errorf("documents[%d] has no id", index))
			continue
		}
		if previous, ok := ids[d.ID]; ok {
			problems = append(problems, fmt.Errorf("id %q is used by documents[%d] and documents[%d]", d.ID, previous, index))
			continue
		}
		ids[d.ID] = index
		if d.File != "" {
			// Case-insensitive, because the library also lives on case-insensitive file systems.
			name := strings.ToLower(path.Clean(d.File))
			if other, ok := files[name]; ok {
				problems = append(problems, fmt.Errorf("%q and %q point at the same file %s", other, d.ID, d.File))
			}
			files[name] = d.ID
		}
		if sha256Pattern.MatchString(d.SHA256) {
			if other, ok := hashes[d.SHA256]; ok {
				problems = append(problems, fmt.Errorf("%q and %q have the same sha256; keep one entry per original", other, d.ID))
			}
			hashes[d.SHA256] = d.ID
		}
	}
	return errors.Join(problems...)
}

// checkDocument lists every problem with one entry, so a curator can fix them in one pass.
func checkDocument(d Document, today time.Time) []string {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	// Stored values must be exact, so they may not carry stray whitespace; prose may.
	text := func(field, value string, maximum int, required, stored bool) {
		trimmed := strings.TrimSpace(value)
		switch {
		case required && trimmed == "":
			add("%s is required", field)
		case stored && trimmed != value:
			add("%s has leading or trailing whitespace", field)
		case utf8.RuneCountInString(trimmed) > maximum:
			add("%s must be at most %d characters", field, maximum)
		}
	}

	if len(d.ID) < 3 || len(d.ID) > 100 || !idPattern.MatchString(d.ID) {
		add("id must be 3-100 lowercase letters, digits and single hyphens")
	}
	text("title", d.Title, 200, true, true)
	text("publisher", d.Publisher, 120, true, true)
	if !constantPattern.MatchString(d.PublisherType) || len(d.PublisherType) > 60 {
		add("publisher_type must be an upper-case constant such as NATIONAL_ASSOCIATION")
	}
	if d.Year != nil && (*d.Year < 1850 || *d.Year > today.Year()+1) {
		add("year must be between 1850 and %d, or null when the publication is undated", today.Year()+1)
	}
	if !languagePattern.MatchString(d.Language) {
		add("language must be a BCP 47 code such as en, id or pt-BR")
	}
	// An original whose download address was not recorded may still be catalogued; its
	// verification note says so, and -fetch cannot restore it.
	if d.SourceURL != "" {
		if problem := checkURL("source_url", d.SourceURL); problem != "" {
			add("%s", problem)
		}
	}
	if d.LandingURL != "" {
		if problem := checkURL("landing_url", d.LandingURL); problem != "" {
			add("%s", problem)
		}
	}
	if err := checkPath(d.File); err != nil {
		add("file %v", err)
	}
	if extensions, ok := formatExtensions[d.Format]; !ok {
		add("format must be one of pdf, html, docx, txt or md")
	} else if !hasExtension(d.File, extensions) {
		add("file must end in %s for format %s", strings.Join(extensions, " or "), d.Format)
	}
	if !sha256Pattern.MatchString(d.SHA256) {
		add("sha256 must be 64 lowercase hexadecimal characters")
	}
	if d.Bytes < 1 || d.Bytes > storage.MaxImport {
		add("bytes must be between 1 and %d (the %d MiB import limit)", storage.MaxImport, storage.MaxImport>>20)
	}
	if d.Pages != nil && *d.Pages < 1 {
		add("pages must be positive, or null when the format has no pages")
	}
	if d.TextExtractable == nil {
		add("text_extractable is required")
	}
	if len(d.AgeGroups) == 0 {
		add("age_groups needs at least one of U6, U8, U10, U12, U14, U16, U19, ADULT or ALL")
	}
	seen := map[string]bool{}
	for _, group := range d.AgeGroups {
		if !ageGroups[group] {
			add("age group %q is not one of U6, U8, U10, U12, U14, U16, U19, ADULT or ALL", group)
		} else if seen[group] {
			add("age group %s is listed twice", group)
		}
		seen[group] = true
	}
	if len(d.Topics) == 0 {
		add("topics needs at least one entry")
	}
	seen = map[string]bool{}
	for _, topic := range d.Topics {
		text("topic", topic, 60, true, true)
		if seen[topic] {
			add("topic %q is listed twice", topic)
		}
		seen[topic] = true
	}
	text("summary", d.Summary, 4000, true, false)
	text("license_note", d.LicenseNote, 2000, true, false)
	text("notes", d.Notes, 4000, false, false)
	text("verification", d.Verification, 2000, true, false)
	if retrieved, err := time.Parse(time.DateOnly, d.RetrievedAt); err != nil {
		add("retrieved_at must be a YYYY-MM-DD date")
	} else if retrieved.After(today.AddDate(0, 0, 1)) {
		add("retrieved_at %s is in the future", d.RetrievedAt)
	}
	return problems
}

func validTimestamp(value string) bool {
	if _, err := time.Parse(time.RFC3339, value); err == nil {
		return true
	}
	_, err := time.Parse(time.DateOnly, value)
	return err == nil
}

func checkURL(field, raw string) string {
	u, err := url.Parse(raw)
	if raw == "" || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(raw) > 2048 ||
		strings.ContainsFunc(raw, unicode.IsSpace) {
		return field + " must be an absolute https:// URL without credentials"
	}
	return ""
}

// checkPath accepts only a plain forward-slash path below the manifest directory. Files are
// also opened through os.Root, which additionally stops a symlink from leading outside it.
func checkPath(p string) error {
	switch {
	case p == "":
		return errors.New("is required")
	case len(p) > 512:
		return errors.New("path must be at most 512 bytes")
	case !utf8.ValidString(p) || strings.ContainsAny(p, "\\:\x00"):
		return errors.New("path must use forward slashes and no drive letters, backslashes or NUL bytes")
	case strings.HasPrefix(p, "/") || filepath.IsAbs(p):
		return errors.New("path must be relative to the manifest directory")
	}
	for _, segment := range strings.Split(p, "/") {
		if segment == "" || strings.HasPrefix(segment, ".") {
			return errors.New("path must not contain empty, hidden, '.' or '..' segments")
		}
	}
	if !filepath.IsLocal(filepath.FromSlash(p)) {
		return errors.New("path must stay inside the manifest directory")
	}
	return nil
}

func hasExtension(file string, extensions []string) bool {
	extension := strings.ToLower(path.Ext(file))
	for _, allowed := range extensions {
		if extension == allowed {
			return true
		}
	}
	return false
}

// source is what coaches see next to a global document: who published it and where. A source
// stored in an earlier format differs from this one, so the next import refreshes it as a
// metadata-only change, without re-indexing the document.
func (d Document) source() string {
	link := d.LandingURL
	if link == "" {
		link = d.SourceURL
	}
	if link == "" {
		return d.Publisher
	}
	return d.Publisher + " (" + link + ")"
}

func (d Document) filename() string { return path.Base(d.File) }

// objectKey is content-addressed: the manifest id and the full sha256 identify the original,
// so re-uploading the same bytes is harmless and a changed edition gets a key of its own.
func (d Document) objectKey() string {
	return "global/documents/" + d.ID + "/" + d.SHA256 + "/" + safeFilename(d.filename())
}

func keyPrefix(id string) string { return "global/documents/" + id + "/" }

// keyHash recovers the sha256 an imported document's object key was built from.
func keyHash(key string) string {
	parts := strings.Split(key, "/")
	if len(parts) != 5 || parts[0] != "global" || parts[1] != "documents" {
		return ""
	}
	return parts[3]
}

// safeFilename mirrors the upload handler's object-key sanitising.
func safeFilename(name string) string {
	var builder strings.Builder
	for _, letter := range name {
		switch {
		case letter >= 'a' && letter <= 'z', letter >= 'A' && letter <= 'Z', letter >= '0' && letter <= '9',
			letter == '.', letter == '-', letter == '_':
			builder.WriteRune(letter)
		default:
			builder.WriteByte('-')
		}
	}
	result := strings.Trim(builder.String(), "-.")
	if result == "" {
		return "document"
	}
	if len(result) > 120 {
		result = result[len(result)-120:]
	}
	return result
}
