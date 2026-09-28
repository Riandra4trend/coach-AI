package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"

	"github.com/football-coach-ai/api/internal/knowledge"
	"github.com/football-coach-ai/api/internal/storage"
)

// -scan catalogues whatever sits in the library folder, so adding a document is: copy the file
// into library/<publisher>/ and scan. It reads every file with the worker's own extractor, so a
// file the scan accepts is one the worker can index. What the bytes tell (checksum, size,
// format, pages, whether there is text, a title, the language) is filled in; what they cannot
// tell (where the file was downloaded from, its licence) is recorded as not known, never
// guessed. Existing entries keep their curated fields; only a changed file's checksum, size,
// pages and text flag are refreshed, which the next import indexes as a new version.

type scanOutcome struct {
	File    string
	ID      string
	Outcome string
	Detail  string
}

type publisherInfo struct {
	name     string
	kind     string
	language string
}

// publishers maps library folder names to the issuing body. A folder that is not listed is
// catalogued under its own name with publisher_type UNSPECIFIED, for a curator to complete.
var publishers = map[string]publisherInfo{
	"afc":                {"Asian Football Confederation (AFC)", "CONFEDERATION", "en"},
	"aiff":               {"All India Football Federation (AIFF)", "NATIONAL_ASSOCIATION", "en"},
	"aossm":              {"American Orthopaedic Society for Sports Medicine (AOSSM)", "PROFESSIONAL_BODY", "en"},
	"biology-of-sport":   {"Biology of Sport", "OPEN_ACCESS_JOURNAL", "en"},
	"caf":                {"Confederation of African Football (CAF)", "CONFEDERATION", "en"},
	"canada-soccer":      {"Canada Soccer", "NATIONAL_ASSOCIATION", "en"},
	"cdc":                {"U.S. Centers for Disease Control and Prevention (CDC)", "GOVERNMENT_AGENCY", "en"},
	"dbu":                {"Danish Football Association (DBU)", "NATIONAL_ASSOCIATION", "da"},
	"dfb":                {"German Football Association (DFB)", "NATIONAL_ASSOCIATION", "de"},
	"elsevier":           {"Elsevier (open-access article)", "OPEN_ACCESS_JOURNAL", "en"},
	"fai":                {"Football Association of Ireland (FAI)", "NATIONAL_ASSOCIATION", "en"},
	"fam":                {"Football Association of Malaysia (FAM)", "NATIONAL_ASSOCIATION", "en"},
	"fas":                {"Football Association of Singapore (FAS)", "NATIONAL_ASSOCIATION", "en"},
	"faw":                {"Football Association of Wales (FAW)", "NATIONAL_ASSOCIATION", "en"},
	"fifa":               {"FIFA", "WORLD_GOVERNING_BODY", "en"},
	"figc":               {"Italian Football Federation (FIGC)", "NATIONAL_ASSOCIATION", "it"},
	"football-australia": {"Football Australia", "NATIONAL_ASSOCIATION", "en"},
	"frontiers":          {"Frontiers (open-access article)", "OPEN_ACCESS_JOURNAL", "en"},
	"ifab":               {"The International Football Association Board (IFAB)", "WORLD_GOVERNING_BODY", "en"},
	"ioc":                {"International Olympic Committee (IOC)", "INTERNATIONAL_SPORTS_BODY", "en"},
	"irish-fa":           {"Irish Football Association", "NATIONAL_ASSOCIATION", "en"},
	"jfa":                {"Japan Football Association (JFA)", "NATIONAL_ASSOCIATION", "ja"},
	"knvb":               {"Royal Dutch Football Association (KNVB)", "NATIONAL_ASSOCIATION", "nl"},
	"ksi":                {"Football Association of Iceland (KSÍ)", "NATIONAL_ASSOCIATION", "is"},
	"mdpi":               {"MDPI (open-access article)", "OPEN_ACCESS_JOURNAL", "en"},
	"nff":                {"Norwegian Football Federation (NFF)", "NATIONAL_ASSOCIATION", "no"},
	"oefb":               {"Austrian Football Association (ÖFB)", "NATIONAL_ASSOCIATION", "de"},
	"palloliitto":        {"Football Association of Finland (Palloliitto)", "NATIONAL_ASSOCIATION", "fi"},
	"plos":               {"PLOS (open-access article)", "OPEN_ACCESS_JOURNAL", "en"},
	"premier-league":     {"Premier League", "LEAGUE", "en"},
	"pssi":               {"Football Association of Indonesia (PSSI)", "NATIONAL_ASSOCIATION", "id"},
	"rbfa":               {"Royal Belgian Football Association (RBFA)", "NATIONAL_ASSOCIATION", "nl"},
	"safa":               {"South African Football Association (SAFA)", "NATIONAL_ASSOCIATION", "en"},
	"sage":               {"SAGE (open-access article)", "OPEN_ACCESS_JOURNAL", "en"},
	"scottish-fa":        {"Scottish Football Association", "NATIONAL_ASSOCIATION", "en"},
	"sma":                {"Sports Medicine Australia (SMA)", "PROFESSIONAL_BODY", "en"},
	"special-olympics":   {"Special Olympics", "INTERNATIONAL_SPORTS_BODY", "en"},
	"sport-for-life":     {"Sport for Life", "NON_PROFIT_ORGANIZATION", "en"},
	"springer":           {"Springer (open-access article)", "OPEN_ACCESS_JOURNAL", "en"},
	"svff":               {"Swedish Football Association (SvFF)", "NATIONAL_ASSOCIATION", "sv"},
	"the-fa":             {"The Football Association (England)", "NATIONAL_ASSOCIATION", "en"},
	"uefa":               {"UEFA", "CONFEDERATION", "en"},
	"us-soccer":          {"U.S. Soccer", "NATIONAL_ASSOCIATION", "en"},
	"us-youth-soccer":    {"US Youth Soccer", "YOUTH_ASSOCIATION", "en"},
}

const (
	scanLicense      = "Not recorded. Third-party publication kept for internal reference only; do not redistribute or re-host it."
	scanVerification = "Not verified: catalogued by knowledge-import -scan from a local file whose download source was not recorded."
)

// scanLibrary catalogues <manifest dir>/library into the manifest at manifestFile, keeping
// what an existing manifest already says, and returns the new manifest with one outcome per
// file or entry.
func scanLibrary(ctx context.Context, manifestFile string, today time.Time) (Manifest, []scanOutcome, error) {
	dir := filepath.Dir(manifestFile)
	current := Manifest{Version: 1}
	if _, err := os.Stat(manifestFile); err == nil {
		if current, err = loadManifest(manifestFile); err != nil {
			return Manifest{}, nil, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Manifest{}, nil, err
	}

	var outcomes []scanOutcome
	var files []string
	library := filepath.Join(dir, "library")
	err := filepath.WalkDir(library, func(full string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") && full != library {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() || strings.Contains(name, ".part-") {
			return nil
		}
		rel, err := filepath.Rel(dir, full)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case !entry.Type().IsRegular():
			outcomes = append(outcomes, scanOutcome{File: rel, Outcome: "ignored", Detail: "not a regular file (symlinks are not followed)"})
		case formatOf(rel) == "":
			outcomes = append(outcomes, scanOutcome{File: rel, Outcome: "unsupported",
				Detail: "only PDF, DOCX, HTML, TXT and MD files can be indexed; convert it to one of those"})
		default:
			files = append(files, rel)
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return Manifest{}, nil, fmt.Errorf("there is no library folder at %s; put documents in library/<publisher>/", library)
	}
	if err != nil {
		return Manifest{}, nil, err
	}
	if !hasTool("pdftotext") && slices.ContainsFunc(files, func(file string) bool { return formatOf(file) == "pdf" }) {
		return Manifest{}, nil, errors.New("reading PDFs needs Poppler's pdftotext: run the scan in Docker " +
			"(docker compose run --rm knowledge-import -scan) or install Poppler (brew install poppler)")
	}

	byFile := map[string]int{}
	for index, d := range current.Documents {
		byFile[strings.ToLower(path.Clean(d.File))] = index
	}
	described := describeAll(ctx, dir, files, today)

	ids, hashes := map[string]bool{}, map[string]string{}
	for _, d := range current.Documents {
		ids[d.ID] = true
		hashes[d.SHA256] = d.File
	}
	seen := map[int]bool{}
	for index, file := range files {
		if position, ok := byFile[strings.ToLower(file)]; ok && described[index].err == nil {
			seen[position] = true
		}
	}
	// An entry whose file is gone and whose bytes turn up under another name was moved or
	// renamed: it keeps its id and curated fields.
	moved := map[string]int{}
	for position, d := range current.Documents {
		if !seen[position] {
			moved[d.SHA256] = position
		}
	}
	var added []Document
	for index, file := range files {
		scanned := described[index]
		if scanned.err != nil {
			outcomes = append(outcomes, scanOutcome{File: file, Outcome: "rejected", Detail: scanned.err.Error()})
			continue
		}
		if position, ok := moved[scanned.doc.SHA256]; ok {
			if _, listed := byFile[strings.ToLower(file)]; !listed {
				delete(moved, scanned.doc.SHA256)
				seen[position] = true
				d := &current.Documents[position]
				outcomes = append(outcomes, scanOutcome{File: file, ID: d.ID, Outcome: "moved", Detail: "was " + d.File})
				hashes[d.SHA256] = file
				d.File, d.Format = file, scanned.doc.Format
				continue
			}
		}
		if position, ok := byFile[strings.ToLower(file)]; ok {
			d := &current.Documents[position]
			if d.SHA256 == scanned.doc.SHA256 {
				outcomes = append(outcomes, scanOutcome{File: file, ID: d.ID, Outcome: "unchanged"})
				continue
			}
			d.SHA256, d.Bytes, d.Pages, d.TextExtractable = scanned.doc.SHA256, scanned.doc.Bytes, scanned.doc.Pages, scanned.doc.TextExtractable
			outcomes = append(outcomes, scanOutcome{File: file, ID: d.ID, Outcome: "changed",
				Detail: "checksum, size and pages updated; the next import indexes it as a new version"})
			continue
		}
		d := scanned.doc
		if other, ok := hashes[d.SHA256]; ok {
			outcomes = append(outcomes, scanOutcome{File: file, Outcome: "duplicate", Detail: "same bytes as " + other + "; keep one copy"})
			continue
		}
		d.ID = freeID(d.ID, file, ids)
		ids[d.ID] = true
		hashes[d.SHA256] = file
		detail := d.Title
		if !*d.TextExtractable {
			detail = "no text layer (a scan): catalogued but skipped by the import until a searchable edition replaces it"
		}
		if problems := checkDocument(d, today); len(problems) > 0 {
			outcomes = append(outcomes, scanOutcome{File: file, ID: d.ID, Outcome: "rejected", Detail: strings.Join(problems, "; ")})
			continue
		}
		added = append(added, d)
		outcomes = append(outcomes, scanOutcome{File: file, ID: d.ID, Outcome: "added", Detail: detail})
	}
	for index, d := range current.Documents {
		if !seen[index] {
			outcomes = append(outcomes, scanOutcome{File: d.File, ID: d.ID, Outcome: "missing",
				Detail: "listed in the manifest but not in the library; kept (restore the file, or use -fetch when it has a source_url)"})
		}
	}
	current.Documents = append(current.Documents, added...)
	slices.SortStableFunc(current.Documents, func(a, b Document) int { return strings.Compare(a.File, b.File) })
	current.Version = 1
	current.GeneratedAt = today.Format(time.DateOnly)
	slices.SortStableFunc(outcomes, func(a, b scanOutcome) int { return strings.Compare(a.File, b.File) })
	return current, outcomes, nil
}

// writeManifest replaces the manifest in one rename, so an interrupted scan never leaves half a file.
func writeManifest(file string, m Manifest) error {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(m); err != nil {
		return err
	}
	partial := file + ".part-scan"
	if err := os.WriteFile(partial, buffer.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(partial, file)
}

func reportScan(output io.Writer, outcomes []scanOutcome) {
	table := tabwriter.NewWriter(output, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "OUTCOME\tFILE\tID\tDETAIL")
	counts := map[string]int{}
	var order []string
	for _, o := range outcomes {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", o.Outcome, o.File, o.ID, o.Detail)
		if counts[o.Outcome] == 0 {
			order = append(order, o.Outcome)
		}
		counts[o.Outcome]++
	}
	table.Flush()
	parts := make([]string, 0, len(order))
	for _, outcome := range order {
		parts = append(parts, fmt.Sprintf("%d %s", counts[outcome], outcome))
	}
	if len(parts) == 0 {
		parts = append(parts, "the library folder is empty")
	}
	fmt.Fprintf(output, "Scan: %s\n", strings.Join(parts, ", "))
}

type scanned struct {
	doc Document
	err error
}

// describeAll reads files in parallel; Poppler runs as a separate process per file.
func describeAll(ctx context.Context, dir string, files []string, today time.Time) []scanned {
	results := make([]scanned, len(files))
	jobs := make(chan int)
	var wait sync.WaitGroup
	for range max(1, min(runtime.NumCPU(), 6)) {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for index := range jobs {
				doc, err := describe(ctx, dir, files[index], today)
				results[index] = scanned{doc: doc, err: err}
			}
		}()
	}
	for index := range files {
		jobs <- index
	}
	close(jobs)
	wait.Wait()
	return results
}

func formatOf(file string) string {
	switch strings.ToLower(path.Ext(file)) {
	case ".pdf":
		return "pdf"
	case ".html", ".htm":
		return "html"
	case ".docx":
		return "docx"
	case ".txt":
		return "txt"
	case ".md":
		return "md"
	}
	return ""
}

func hasTool(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// describe builds a manifest entry from one file.
func describe(ctx context.Context, dir, file string, today time.Time) (Document, error) {
	full := filepath.Join(dir, filepath.FromSlash(file))
	info, err := os.Stat(full)
	if err != nil {
		return Document{}, err
	}
	if info.Size() > storage.MaxImport {
		return Document{}, fmt.Errorf("%d MiB is above the %d MiB import limit", info.Size()>>20, storage.MaxImport>>20)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return Document{}, err
	}
	contentType, err := storage.ValidateImport(path.Base(file), data)
	if err != nil {
		return Document{}, err
	}
	paragraphs, err := knowledge.Extract(ctx, contentType, data)
	if err != nil && !errors.Is(err, knowledge.ErrOCRRequired) {
		return Document{}, fmt.Errorf("text extraction failed: %w", err)
	}
	var sample strings.Builder
	lastPage := 0
	for _, paragraph := range paragraphs {
		if sample.Len() < 20000 {
			sample.WriteString(paragraph.Text)
			sample.WriteByte('\n')
		}
		lastPage = max(lastPage, paragraph.Page)
	}
	text := sample.String()
	extractable := len(knowledge.ChunkParagraphs(paragraphs)) > 0 && letterCount(text) >= 200

	folder, _, _ := strings.Cut(strings.TrimPrefix(file, "library/"), "/")
	if !strings.Contains(strings.TrimPrefix(file, "library/"), "/") {
		folder = ""
	}
	publisher, known := publishers[folder]
	if !known {
		publisher = publisherInfo{name: humanize(folder, ""), kind: "UNSPECIFIED"}
		if folder == "" {
			publisher.name = "Unknown publisher"
		}
	}
	format := formatOf(file)
	base := strings.TrimSuffix(path.Base(file), path.Ext(file))

	var meta fileMeta
	switch format {
	case "pdf":
		meta = pdfMeta(ctx, data)
		if meta.pages == 0 && lastPage > 0 {
			meta.pages = lastPage
		}
	case "html":
		meta = htmlMeta(data)
	case "md", "txt":
		meta = textMeta(string(data), format)
	}
	title, titleFrom := humanize(base, folder), "the file name"
	// A text file's heading is written by hand; PDF and HTML titles come from tools and templates.
	if candidate := withoutSite(cleanTitle(meta.title), publisher, folder); goodTitle(candidate) && (format == "md" || format == "txt" || sameDocument(candidate, title)) {
		title, titleFrom = candidate, "the document's own title"
	}
	year, yearFrom := yearIn(base, today)
	if year == 0 && meta.year >= 1950 && meta.year <= today.Year() {
		year, yearFrom = meta.year, "the PDF creation date"
	}
	language := meta.language
	if !languagePattern.MatchString(language) {
		language = detectLanguage(text, publisher.language)
	}

	sum := sha256.Sum256(data)
	doc := Document{
		ID:              slug(base),
		Title:           title,
		Publisher:       publisher.name,
		PublisherType:   publisher.kind,
		Language:        language,
		SourceURL:       meta.url,
		File:            file,
		Format:          format,
		SHA256:          hex.EncodeToString(sum[:]),
		Bytes:           int64(len(data)),
		TextExtractable: &extractable,
		AgeGroups:       ageGroupsIn(base + " " + title),
		Topics:          topicsIn(base+" "+title, text),
		LicenseNote:     scanLicense,
		Verification:    scanVerification,
		RetrievedAt:     earlier(info.ModTime().UTC(), today).Format(time.DateOnly),
	}
	if year > 0 {
		doc.Year = &year
	}
	if meta.pages > 0 {
		pages := meta.pages
		doc.Pages = &pages
	}
	pageNote := ""
	if doc.Pages != nil {
		pageNote = fmt.Sprintf(", %d pages", *doc.Pages)
	}
	doc.Summary = fmt.Sprintf("%s publication catalogued automatically from %s (%s%s); no curated summary yet.",
		publisher.name, path.Base(file), strings.ToUpper(format), pageNote)
	notes := []string{fmt.Sprintf("Generated by knowledge-import -scan on %s. Title from %s", today.Format(time.DateOnly), titleFrom)}
	if yearFrom != "" {
		notes = append(notes, "year from "+yearFrom)
	}
	if !known {
		notes = append(notes, "publisher folder "+strconv.Quote(folder)+" is not in the scanner's publisher list")
	}
	doc.Notes = strings.Join(notes, "; ") + ". Review the title, age groups and topics, and record the source if it is known."
	return doc, nil
}

type fileMeta struct {
	title    string
	pages    int
	year     int
	language string
	url      string
}

// pdfMeta reads the title, page count and creation year with Poppler's pdfinfo, when installed.
func pdfMeta(ctx context.Context, data []byte) fileMeta {
	var meta fileMeta
	if !hasTool("pdfinfo") {
		return meta
	}
	f, err := os.CreateTemp("", "coach-scan-*.pdf")
	if err != nil {
		return meta
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return meta
	}
	f.Close()
	out, err := exec.CommandContext(ctx, "pdfinfo", "-enc", "UTF-8", f.Name()).Output()
	if err != nil {
		return meta
	}
	lines := bufio.NewScanner(bytes.NewReader(out))
	for lines.Scan() {
		key, value, ok := strings.Cut(lines.Text(), ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch key {
		case "Title":
			meta.title = value
		case "Pages":
			meta.pages, _ = strconv.Atoi(value)
		case "CreationDate":
			if match := yearPattern.FindAllString(value, -1); len(match) > 0 {
				meta.year, _ = strconv.Atoi(match[len(match)-1])
			}
		}
	}
	return meta
}

// htmlMeta takes the page title, its declared language and its canonical https address.
func htmlMeta(data []byte) fileMeta {
	var meta fileMeta
	root, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return meta
	}
	attr := func(node *html.Node, name string) string {
		for _, a := range node.Attr {
			if strings.EqualFold(a.Key, name) {
				return strings.TrimSpace(a.Val)
			}
		}
		return ""
	}
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode {
			switch node.Data {
			case "html":
				if lang := strings.ToLower(attr(node, "lang")); lang != "" {
					if primary, _, _ := strings.Cut(lang, "-"); primary != "" {
						meta.language = primary
					}
				}
			case "title":
				if meta.title == "" && node.FirstChild != nil {
					meta.title = node.FirstChild.Data
				}
			case "link":
				if strings.EqualFold(attr(node, "rel"), "canonical") && checkURL("source_url", attr(node, "href")) == "" {
					meta.url = attr(node, "href")
				}
			case "meta":
				if meta.url == "" && strings.EqualFold(attr(node, "property"), "og:url") && checkURL("source_url", attr(node, "content")) == "" {
					meta.url = attr(node, "content")
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	return meta
}

// textMeta takes a Markdown document's first heading, or a text file's first short line.
func textMeta(text, format string) fileMeta {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if format == "md" {
			if strings.HasPrefix(line, "# ") {
				return fileMeta{title: strings.TrimSpace(strings.TrimPrefix(line, "# "))}
			}
			continue
		}
		if utf8.RuneCountInString(line) <= 120 {
			return fileMeta{title: line}
		}
		break
	}
	return fileMeta{}
}

var (
	spaces      = regexp.MustCompile(`\s+`)
	yearPattern = regexp.MustCompile(`(19[5-9][0-9]|20[0-9][0-9])`)
	// Titles that authoring tools leave behind rather than the publication's name.
	junkTitle = regexp.MustCompile(`(?i)^(microsoft (word|powerpoint|excel)|powerpoint presentation|untitled|document\d*$|presentation|slide|layout|print|adobe|indesign|pdf$)|\.(indd|docx?|pptx?|qxd|pdf|ai|pub|pmd)\b`)
	// "youth-heading-guidance-chart" inside a title is a file name that leaked into the metadata.
	fileNameRun = regexp.MustCompile(`[A-Za-z0-9]+-[A-Za-z0-9]+-[A-Za-z0-9]+-`)
	numbering   = regexp.MustCompile(`^\d+(\.\d+)*\s*[-.)]\s*`)
)

var titleStopwords = map[string]bool{"the": true, "and": true, "for": true, "with": true, "from": true, "dan": true,
	"und": true, "der": true, "die": true, "das": true, "het": true, "een": true, "van": true, "des": true, "les": true}

// significant are the words that say what a title is about: three letters or more, not a bare
// number, not a function word.
func significant(title string) map[string]bool {
	words := map[string]bool{}
	for _, word := range strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if utf8.RuneCountInString(word) >= 3 && !titleStopwords[word] && strings.TrimFunc(word, unicode.IsDigit) != "" {
			words[word] = true
		}
	}
	return words
}

// sameDocument accepts an embedded title only when it is about what the curated file name
// says and says at least about as much. Metadata titles are often a template's ("DIT IS EEN
// TITEL"), a letterhead's or another file's, copied along when the document was made.
func sameDocument(embedded, fromName string) bool {
	own, name := significant(embedded), significant(fromName)
	if len(own) == 0 || len(own) < len(name)-1 {
		return false
	}
	shared := 0
	for word := range own {
		if name[word] {
			shared++
		}
	}
	return shared*3 >= len(own)*2
}

// withoutSite drops a trailing " - FIFA Training Centre" that names the publisher's site.
func withoutSite(title string, publisher publisherInfo, folder string) string {
	before, site, ok := cutLast(title, " - ")
	if !ok || utf8.RuneCountInString(before) < 8 {
		return title
	}
	owner := significant(publisher.name + " " + strings.ReplaceAll(folder, "-", " "))
	for word := range significant(site) {
		if owner[word] {
			return before
		}
	}
	return title
}

func cutLast(value, separator string) (string, string, bool) {
	index := strings.LastIndex(value, separator)
	if index < 0 {
		return value, "", false
	}
	return value[:index], value[index+len(separator):], true
}

func cleanTitle(title string) string {
	title = numbering.ReplaceAllString(strings.TrimSpace(spaces.ReplaceAllString(title, " ")), "")
	// "Grassroots | FIFA Training Centre" keeps the part before the site name.
	if before, _, ok := strings.Cut(title, " | "); ok && utf8.RuneCountInString(before) >= 8 {
		title = before
	}
	if utf8.RuneCountInString(title) > 200 {
		title = strings.TrimSpace(string([]rune(title)[:200]))
	}
	return title
}

func goodTitle(title string) bool {
	if utf8.RuneCountInString(title) < 8 || letterCount(title) < 5 || junkTitle.MatchString(title) {
		return false
	}
	// "AFC_Coaching_Manual_v3" is a file name, not a title.
	return strings.Contains(title, " ") && !strings.Contains(title, "_") && !fileNameRun.MatchString(title)
}

var acronyms = map[string]string{
	"fifa": "FIFA", "uefa": "UEFA", "afc": "AFC", "caf": "CAF", "ifab": "IFAB", "ioc": "IOC", "pssi": "PSSI",
	"knvb": "KNVB", "dfb": "DFB", "dbu": "DBU", "jfa": "JFA", "nff": "NFF", "fai": "FAI", "faw": "FAW", "fas": "FAS",
	"fam": "FAM", "figc": "FIGC", "rbfa": "RBFA", "safa": "SAFA", "aiff": "AIFF", "ksi": "KSÍ", "oefb": "ÖFB",
	"svff": "SvFF", "cdc": "CDC", "acl": "ACL", "ssg": "SSG", "us": "US", "usa": "USA", "fa": "FA", "ltpd": "LTPD",
	"ltad": "LTAD", "rpe": "RPE", "gk": "GK", "pe": "PE", "faq": "FAQ", "sma": "SMA", "aossm": "AOSSM",
}

var smallWords = map[string]bool{"a": true, "an": true, "and": true, "of": true, "the": true, "for": true, "in": true,
	"on": true, "to": true, "with": true, "or": true, "at": true, "by": true}

var ageWord = regexp.MustCompile(`^u\d{1,2}s?$`)

// humanize turns "fifa-grassroots-coaching-manual-u10" into "Grassroots Coaching Manual U10",
// dropping the publisher folder the name repeats.
func humanize(name, folder string) string {
	if folder != "" {
		name = strings.TrimPrefix(strings.TrimPrefix(name, folder), "-")
	}
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == ' ' || r == '.' })
	for index, word := range words {
		lower := strings.ToLower(word)
		switch {
		case acronyms[lower] != "":
			words[index] = acronyms[lower]
		case ageWord.MatchString(lower):
			words[index] = strings.ToUpper(lower[:1]) + lower[1:]
		case index > 0 && smallWords[lower]:
			words[index] = lower
		default:
			first, size := utf8.DecodeRuneInString(word)
			words[index] = string(unicode.ToUpper(first)) + word[size:]
		}
	}
	// "12 16" is an age range and "2023 24" a season.
	for index := 1; index < len(words); index++ {
		low, errLow := strconv.Atoi(words[index-1])
		high, errHigh := strconv.Atoi(words[index])
		if errLow != nil || errHigh != nil {
			continue
		}
		if (low < high && high <= 23) || (low >= 1950 && len(words[index]) == 2 && high == (low+1)%100) {
			words[index-1] += "-" + words[index]
			words = slices.Delete(words, index, index+1)
		}
	}
	title := strings.Join(words, " ")
	if title == "" {
		return "Untitled document"
	}
	return title
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slug(name string) string {
	id := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(id) > 100 {
		id = strings.TrimRight(id[:100], "-")
	}
	return id
}

// freeID keeps the file's own slug when it is free, then prefixes the publisher folder, then numbers it.
func freeID(id, file string, taken map[string]bool) string {
	folder := slug(path.Base(path.Dir(file)))
	if len(id) < 3 {
		id = strings.Trim(folder+"-"+id, "-")
	}
	if len(id) < 3 {
		id = "document"
	}
	candidates := []string{id}
	if folder != "" && folder != "library" && !strings.HasPrefix(id, folder+"-") {
		candidates = append(candidates, slug(folder+"-"+id))
	}
	for _, candidate := range candidates {
		if !taken[candidate] {
			return candidate
		}
	}
	for number := 2; ; number++ {
		candidate := fmt.Sprintf("%s-%d", strings.TrimRight(id[:min(len(id), 95)], "-"), number)
		if !taken[candidate] {
			return candidate
		}
	}
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func letterCount(text string) int {
	count := 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			count++
		}
	}
	return count
}

// yearIn finds a publication year written in the file name, such as "laws-of-the-game-2024-25".
func yearIn(name string, today time.Time) (int, string) {
	for _, match := range yearPattern.FindAllString(name, -1) {
		if year, _ := strconv.Atoi(match); year <= today.Year()+1 {
			return year, "the file name"
		}
	}
	return 0, ""
}

var (
	underAge = regexp.MustCompile(`\bu[- ]?(\d{1,2})s?\b`)
	ageRange = regexp.MustCompile(`\b(?:ages?|age-group|years?|usia)[- ]?(\d{1,2})[- ](?:to[- ])?(\d{1,2})\b|\b(\d{1,2})[- ](?:to[- ])?(\d{1,2})[- ]?(?:years?|yrs|jahre|tahun|jaar|år)\b`)
	children = regexp.MustCompile(`\b(grassroots|mini|kids|children|kinder\w*|usia[- ]dini|fundamental\w*|first[- ]touch|playmaker|foundation)\b`)
	adults   = regexp.MustCompile(`\b(adult|senior|amateur|elite|professional|a[- ]licen[cs]e|pro[- ]licen[cs]e)\b`)
)

var ageOrder = []string{"U6", "U8", "U10", "U12", "U14", "U16", "U19", "ADULT"}

func ageGroupFor(age int) string {
	for _, limit := range []struct {
		age   int
		group string
	}{{6, "U6"}, {8, "U8"}, {10, "U10"}, {12, "U12"}, {14, "U14"}, {16, "U16"}, {21, "U19"}} {
		if age <= limit.age {
			return limit.group
		}
	}
	return "ADULT"
}

// ageGroupsIn reads age groups from the file name and title only; a manual's body mentions
// every age, which would tag everything as everything. Nothing found means ALL.
func ageGroupsIn(text string) []string {
	text = strings.ToLower(strings.NewReplacer("_", " ", ".", " ").Replace(text))
	found := map[string]bool{}
	for _, match := range underAge.FindAllStringSubmatch(text, -1) {
		if age, _ := strconv.Atoi(match[1]); age >= 4 && age <= 23 {
			found[ageGroupFor(age)] = true
		}
	}
	for _, match := range ageRange.FindAllStringSubmatch(text, -1) {
		low, high := match[1], match[2]
		if low == "" {
			low, high = match[3], match[4]
		}
		from, _ := strconv.Atoi(low)
		to, _ := strconv.Atoi(high)
		if from < 3 || to > 40 || from > to {
			continue
		}
		for age := from; age <= to; age++ {
			found[ageGroupFor(age)] = true
		}
	}
	if len(found) == 0 && children.MatchString(text) {
		found["U6"], found["U8"], found["U10"] = true, true, true
	}
	if len(found) == 0 && adults.MatchString(text) {
		found["ADULT"] = true
	}
	groups := make([]string, 0, len(found))
	for _, group := range ageOrder {
		if found[group] {
			groups = append(groups, group)
		}
	}
	if len(groups) == 0 {
		return []string{"ALL"}
	}
	return groups
}

// topicRules are matched against the name and title (weighted) and the opening text, in the
// library's main languages.
var topicRules = []struct {
	topic    string
	keywords []string
}{
	{"curriculum", []string{"curriculum", "syllabus", "leerplan", "kurikulum", "lehrplan", "programme", "program", "playing philosophy", "football philosophy", "game model"}},
	{"coaching methodology", []string{"coaching manual", "coach education", "methodology", "session plan", "coaching", "trainer", "pelatih", "training session"}},
	{"small-sided games", []string{"small-sided", "small sided", "3v3", "4v4", "5v5", "7v7", "9v9", "game format", "futsal", "rondo"}},
	{"grassroots", []string{"grassroots", "kinderfußball", "kinderfussball", "usia dini", "mini football", "children's football", "festival"}},
	{"player development", []string{"player development", "talent", "long-term", "pathway", "athlete development", "ltad", "ltpd", "youth development", "academy"}},
	{"tactics", []string{"tactic", "pressing", "build-up", "build up", "transition", "defending", "attacking", "possession", "formation"}},
	{"goalkeeping", []string{"goalkeep", "torwart", "keeper", "penjaga gawang", "maalivahti", "målvakt"}},
	{"laws of the game", []string{"laws of the game", "law 1", "offside", "referee", "wasit", "spielregeln"}},
	{"injury prevention", []string{"injury prevention", "11+", "fifa 11", "acl", "hamstring", "warm-up", "warm up", "injuries", "cedera"}},
	{"concussion", []string{"concussion", "head injur", "heading"}},
	{"heat and hydration", []string{"heat", "hydration", "hot weather", "dehydration"}},
	{"nutrition", []string{"nutrition", "diet", "gizi", "ernährung", "carbohydrate"}},
	{"physical development", []string{"conditioning", "strength", "speed", "fitness", "maturation", "growth", "physical", "agility", "endurance"}},
	{"sports science", []string{"training load", "rpe", "workload", "physiolog", "sports science", "monitoring"}},
	{"psychology", []string{"psycholog", "mental", "motivation", "wellbeing", "well-being", "mindset", "confidence"}},
	{"safeguarding", []string{"safeguard", "child protection", "welfare", "abuse", "code of conduct"}},
	{"women's and girls' football", []string{"women", "girls", "female", "frauen", "wanita"}},
	{"disability football", []string{"disabilit", "inclusive", "special olympics", "para football", "adapted"}},
}

func topicsIn(title, text string) []string {
	title = strings.ToLower(strings.NewReplacer("-", " ", "_", " ").Replace(title))
	text = strings.ToLower(text)
	if len(text) > 12000 {
		text = text[:12000]
	}
	type scored struct {
		topic string
		score int
	}
	var matches []scored
	for _, rule := range topicRules {
		score := 0
		for _, keyword := range rule.keywords {
			score += 5*strings.Count(title, strings.ReplaceAll(keyword, "-", " ")) + strings.Count(text, keyword)
		}
		if score >= 3 {
			matches = append(matches, scored{rule.topic, score})
		}
	}
	slices.SortStableFunc(matches, func(a, b scored) int { return b.score - a.score })
	topics := make([]string, 0, 6)
	for _, match := range matches[:min(len(matches), 6)] {
		topics = append(topics, match.topic)
	}
	if len(topics) == 0 {
		return []string{"coaching"}
	}
	return topics
}

// stopwords are frequent function words; the language whose words appear most wins.
var stopwords = map[string][]string{
	"en": {"the", "and", "of", "to", "is", "for", "with", "players", "that", "are", "this", "be"},
	"de": {"der", "die", "und", "das", "mit", "den", "für", "ist", "nicht", "spieler", "eine", "auf"},
	"nl": {"het", "een", "van", "en", "voor", "met", "spelers", "niet", "zijn", "op", "worden", "bij"},
	"da": {"og", "det", "af", "til", "med", "spillerne", "ikke", "som", "fodbold", "efter", "meget", "hvor"},
	"no": {"og", "det", "av", "til", "med", "spillerne", "ikke", "som", "fotball", "etter", "mye", "hvordan"},
	"sv": {"och", "att", "det", "som", "för", "med", "spelarna", "inte", "fotboll", "är", "på", "av"},
	"fi": {"ja", "on", "että", "pelaajat", "ei", "tai", "kanssa", "jalkapallo", "harjoitus", "myös", "kun", "ovat"},
	"is": {"og", "að", "er", "það", "sem", "með", "leikmenn", "knattspyrnu", "ekki", "til", "fyrir", "eru"},
	"fr": {"le", "les", "des", "et", "du", "pour", "joueurs", "dans", "est", "une", "sur", "avec"},
	"es": {"el", "los", "las", "y", "para", "jugadores", "con", "que", "una", "por", "del", "se"},
	"it": {"il", "di", "che", "per", "giocatori", "con", "del", "della", "gli", "sono", "una", "nel"},
	"pt": {"os", "e", "para", "jogadores", "com", "que", "não", "uma", "do", "da", "em", "são"},
	"id": {"dan", "yang", "untuk", "dengan", "pemain", "ini", "dalam", "tidak", "sepak", "bola", "latihan", "dari"},
}

func detectLanguage(text, folderDefault string) string {
	kana, hangul, han := 0, 0, 0
	for _, r := range text {
		switch {
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			kana++
		case unicode.Is(unicode.Hangul, r):
			hangul++
		case unicode.Is(unicode.Han, r):
			han++
		}
	}
	switch {
	case kana > 50:
		return "ja"
	case hangul > 50:
		return "ko"
	case han > 100:
		return "zh"
	}
	counts := map[string]int{}
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		for language, words := range stopwords {
			if slices.Contains(words, word) {
				counts[language]++
			}
		}
	}
	best, top := "", 0
	for language, count := range counts {
		if count > top || (count == top && language < best) {
			best, top = language, count
		}
	}
	if top < 20 {
		if folderDefault != "" {
			return folderDefault
		}
		return "und"
	}
	// Close relatives (Danish and Norwegian, Dutch and German) lean to the publisher's language.
	if folderDefault != "" && folderDefault != best && counts[folderDefault]*3 >= top*2 {
		return folderDefault
	}
	return best
}
