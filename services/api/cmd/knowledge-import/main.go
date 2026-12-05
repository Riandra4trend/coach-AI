package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/storage"
	"github.com/football-coach-ai/api/internal/store"
)

// knowledge-import loads the curated global coaching library described by
// knowledge/manifest.json. Global documents are readable by every organization and writable
// only through platform administration, so this trusted command is their only entry point.
func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

type options struct {
	scan        bool
	manifest    string
	actorEmail  string
	only        []string
	fetch       bool
	dryRun      bool
	retryFailed bool
}

func parseFlags(args []string, output io.Writer) (options, error) {
	var o options
	var only string
	flags := flag.NewFlagSet("knowledge-import", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.StringVar(&o.manifest, "manifest", "../../knowledge/manifest.json", "path to the library manifest; files resolve relative to its directory")
	flags.StringVar(&o.actorEmail, "actor-email", "", "email of an existing user recorded as the importer (required unless -dry-run)")
	flags.StringVar(&only, "only", "", "comma-separated manifest ids to import; default is every entry")
	flags.BoolVar(&o.fetch, "fetch", false, "download missing originals from source_url and keep them only if the sha256 matches")
	flags.BoolVar(&o.dryRun, "dry-run", false, "validate and report what would happen without downloading or writing anything")
	flags.BoolVar(&o.retryFailed, "retry-failed", false, "queue a new indexing version for documents whose indexing FAILED or that are searchable by keyword only (KEYWORD_ONLY)")
	flags.BoolVar(&o.scan, "scan", false, "catalogue every file in the library folder into the manifest (with -dry-run, only report); imports nothing")
	if err := flags.Parse(args); err != nil {
		return o, err
	}
	if flags.NArg() > 0 {
		return o, fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	o.actorEmail = strings.ToLower(strings.TrimSpace(o.actorEmail))
	if o.actorEmail == "" && !o.dryRun && !o.scan {
		return o, errors.New("-actor-email is required: the address of an existing user, recorded as the creator of imported documents")
	}
	for _, id := range strings.Split(only, ",") {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(o.only, id) {
			o.only = append(o.only, id)
		}
	}
	return o, nil
}

// run returns the exit status: 0 when every selected entry succeeded or was skipped, 1 when
// any failed or the run stopped, 2 for invalid flags.
func run(args []string, output, stderr io.Writer) int {
	o, err := parseFlags(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, "knowledge-import:", err)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if o.scan {
		if err := scan(ctx, o, output); err != nil {
			fmt.Fprintln(stderr, "knowledge-import scan stopped:", err)
			return 1
		}
		return 0
	}
	failures, err := execute(ctx, o, output)
	if err != nil {
		// Printed as-is: a structured log line would escape the one-problem-per-line manifest report.
		fmt.Fprintln(stderr, "knowledge-import stopped:", err)
		return 1
	}
	if failures > 0 {
		return 1
	}
	return 0
}

// execute wires configuration, the database, object storage and the insert-only queue the
// same way the API does, then imports the selected entries and reports the failures.
func execute(ctx context.Context, o options, output io.Writer) (int, error) {
	m, err := loadManifest(o.manifest)
	if err != nil {
		return 0, err
	}
	if err := checkManifest(m); err != nil {
		return 0, fmt.Errorf("manifest %s cannot be imported:\n%w", o.manifest, err)
	}
	selected, err := selectDocuments(m, o.only)
	if err != nil {
		return 0, err
	}
	root, err := os.OpenRoot(filepath.Dir(o.manifest))
	if err != nil {
		return 0, fmt.Errorf("cannot open the manifest directory: %w", err)
	}
	defer root.Close()

	im := &importer{root: root, dryRun: o.dryRun, retryFailed: o.retryFailed, today: time.Now().UTC()}
	if o.fetch {
		im.fetch = newFetcher()
	}
	var offline string
	cfg, err := config.Load()
	if err == nil {
		im.db, err = store.New(ctx, cfg.DatabaseURL)
	}
	switch {
	case err != nil && o.dryRun:
		// A dry run still validates files and checksums without a database, for curators.
		offline = err.Error()
	case err != nil:
		return 0, err
	default:
		defer im.db.Pool.Close()
		im.indexVersion = cfg.IndexVersion
		if o.actorEmail != "" {
			if im.actorID, err = resolveActor(ctx, im.db, o.actorEmail); err != nil {
				return 0, err
			}
		}
	}
	if !o.dryRun {
		files, err := storage.New(ctx, cfg)
		if err != nil {
			return 0, err
		}
		if files == nil {
			// The operator running this command is the one who can fix it, so name the settings.
			return 0, fmt.Errorf("%w (set S3_ENDPOINT, S3_ACCESS_KEY, S3_SECRET_KEY and S3_BUCKET)", storage.ErrUnavailable)
		}
		im.files = files
		// Insert-only River client, as in the API: the worker process runs the jobs.
		if im.queue, err = river.NewClient(riverpgxv5.New(im.db.Pool), &river.Config{}); err != nil {
			return 0, err
		}
	}

	fmt.Fprintf(output, "Manifest %s: %d documents, %d selected", o.manifest, len(m.Documents), len(selected))
	if o.dryRun {
		fmt.Fprint(output, " (dry run: nothing is downloaded or written)")
	}
	fmt.Fprintln(output)
	if offline != "" {
		fmt.Fprintf(output, "Database not checked: %s\n", offline)
	}
	results := make([]result, 0, len(selected))
	for _, d := range selected {
		results = append(results, im.process(ctx, d))
	}
	return report(output, results), nil
}

// scan catalogues the library into the manifest. Rejected files are reported and left out;
// they never stop the scan.
func scan(ctx context.Context, o options, output io.Writer) error {
	m, outcomes, err := scanLibrary(ctx, o.manifest, time.Now().UTC())
	if err != nil {
		return err
	}
	reportScan(output, outcomes)
	if err := checkManifest(m); err != nil {
		return fmt.Errorf("the scanned manifest is not consistent:\n%w", err)
	}
	if o.dryRun {
		fmt.Fprintf(output, "Dry run: %s was not changed.\n", o.manifest)
		return nil
	}
	if err := writeManifest(o.manifest, m); err != nil {
		return err
	}
	fmt.Fprintf(output, "Wrote %s with %d documents. Import them with -actor-email <your sign-in email>.\n", o.manifest, len(m.Documents))
	return nil
}

func selectDocuments(m Manifest, only []string) ([]Document, error) {
	if len(only) == 0 {
		return m.Documents, nil
	}
	byID := map[string]Document{}
	for _, d := range m.Documents {
		byID[d.ID] = d
	}
	selected := make([]Document, 0, len(only))
	var unknown []string
	for _, id := range only {
		d, ok := byID[id]
		if !ok {
			unknown = append(unknown, id)
			continue
		}
		selected = append(selected, d)
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("-only names ids that are not in the manifest: %s", strings.Join(unknown, ", "))
	}
	return selected, nil
}

// resolveActor finds the user recorded as creator. The users table is not tenant-scoped.
func resolveActor(ctx context.Context, db *store.Store, email string) (string, error) {
	var id string
	err := db.Pool.QueryRow(ctx, `SELECT id::text FROM users WHERE lower(email)=lower($1) ORDER BY created_at,id LIMIT 1`, email).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("no user has the email %s; sign in to the application once with that address (or run cmd/seed) and pass it as -actor-email", email)
	}
	return id, err
}

// report prints one line per document and a summary, and returns how many failed.
func report(output io.Writer, results []result) int {
	table := tabwriter.NewWriter(output, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "OUTCOME\tID\tDOCUMENT\tDETAIL")
	counts := map[string]int{}
	var order []string
	failures := 0
	for _, r := range results {
		document := r.DocumentID
		if document == "" {
			document = "-"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", r.Outcome, r.ID, document, r.Detail)
		if counts[r.Outcome] == 0 {
			order = append(order, r.Outcome)
		}
		counts[r.Outcome]++
		if r.Failed {
			failures++
		}
	}
	table.Flush()
	parts := make([]string, 0, len(order))
	for _, outcome := range order {
		parts = append(parts, fmt.Sprintf("%d %s", counts[outcome], outcome))
	}
	if len(parts) == 0 {
		parts = append(parts, "nothing selected")
	}
	fmt.Fprintf(output, "Summary: %s\n", strings.Join(parts, ", "))
	return failures
}
