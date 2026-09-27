package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeLibraryFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func outcomeOf(outcomes []scanOutcome, file string) scanOutcome {
	for _, o := range outcomes {
		if o.File == file {
			return o
		}
	}
	return scanOutcome{}
}

const coachingText = `This manual explains how coaches plan a training session for players in the grassroots game.
The coaching methodology uses small-sided games such as 4v4 and 5v5, so that every player touches the ball often.
Each session has a warm-up, a main practice and a game, and the coach asks questions about what the players see.
Players learn to scan before they receive the ball and to play forward when the picture allows it.`

func TestScanCataloguesNewFilesAndKeepsCuratedEntries(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "manifest.json")
	today := time.Date(2026, 9, 27, 0, 0, 0, 0, time.UTC)
	writeLibraryFile(t, dir, "library/fifa/fifa-grassroots-coaching-u8-u10.md", "# Grassroots Coaching for Children\n\n"+coachingText)
	writeLibraryFile(t, dir, "library/new-body/session-notes-2024.txt", "Session notes\n\n"+coachingText)
	writeLibraryFile(t, dir, "library/fifa/diagram.png", "not indexable")
	writeLibraryFile(t, dir, "library/fifa/copy.md", "# Grassroots Coaching for Children\n\n"+coachingText)
	writeLibraryFile(t, dir, "library/.hidden/secret.txt", coachingText)

	m, outcomes, err := scanLibrary(context.Background(), manifest, today)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkManifest(m); err != nil {
		t.Fatalf("scanned manifest is inconsistent: %v", err)
	}
	if len(m.Documents) != 2 {
		t.Fatalf("got %d documents, want 2: %+v", len(m.Documents), outcomes)
	}
	if o := outcomeOf(outcomes, "library/fifa/diagram.png"); o.Outcome != "unsupported" {
		t.Errorf("png outcome = %q, want unsupported", o.Outcome)
	}
	// copy.md sorts first, so the later identical file is the duplicate.
	duplicate := outcomeOf(outcomes, "library/fifa/fifa-grassroots-coaching-u8-u10.md")
	if outcomeOf(outcomes, "library/fifa/copy.md").Outcome != "added" || duplicate.Outcome != "duplicate" {
		t.Errorf("identical files: %+v and %+v, want one added and one duplicate", outcomeOf(outcomes, "library/fifa/copy.md"), duplicate)
	}
	if o := outcomeOf(outcomes, "library/.hidden/secret.txt"); o.Outcome != "" {
		t.Errorf("hidden folder was scanned: %+v", o)
	}

	byFile := map[string]Document{}
	for _, d := range m.Documents {
		byFile[d.File] = d
		if problems := checkDocument(d, today); len(problems) > 0 {
			t.Errorf("%s is not importable: %v", d.File, problems)
		}
		if d.SourceURL != "" || !strings.HasPrefix(d.Verification, "Not verified") {
			t.Errorf("%s claims provenance it does not have: %q / %q", d.File, d.SourceURL, d.Verification)
		}
	}
	fifa := byFile["library/fifa/copy.md"]
	if fifa.Title != "Grassroots Coaching for Children" || fifa.Publisher != "FIFA" || fifa.PublisherType != "WORLD_GOVERNING_BODY" || fifa.Language != "en" {
		t.Errorf("fifa entry = %+v", fifa)
	}
	if !slices.Contains(fifa.Topics, "small-sided games") || !slices.Contains(fifa.Topics, "grassroots") {
		t.Errorf("fifa topics = %v", fifa.Topics)
	}
	notes := byFile["library/new-body/session-notes-2024.txt"]
	if notes.ID != "session-notes-2024" || notes.Year == nil || *notes.Year != 2024 || notes.PublisherType != "UNSPECIFIED" || notes.Publisher != "New Body" {
		t.Errorf("unknown-publisher entry = %+v", notes)
	}
	if !slices.Equal(notes.AgeGroups, []string{"ALL"}) {
		t.Errorf("age groups = %v, want ALL", notes.AgeGroups)
	}

	// A curator's edits survive a rescan; an edited file is refreshed; a removed one is kept and reported.
	m.Documents[0].Title = "Curated title"
	if err := writeManifest(manifest, m); err != nil {
		t.Fatal(err)
	}
	writeLibraryFile(t, dir, "library/new-body/session-notes-2024.txt", "Session notes, second edition\n\n"+coachingText)
	if err := os.Remove(filepath.Join(dir, "library/fifa/copy.md")); err != nil {
		t.Fatal(err)
	}
	again, outcomes, err := scanLibrary(context.Background(), manifest, today)
	if err != nil {
		t.Fatal(err)
	}
	if again.Documents[0].Title != "Curated title" {
		t.Errorf("curated title was overwritten: %q", again.Documents[0].Title)
	}
	if o := outcomeOf(outcomes, "library/new-body/session-notes-2024.txt"); o.Outcome != "changed" {
		t.Errorf("edited file outcome = %+v, want changed", o)
	}
	// copy.md is gone and its bytes remain under the other name: the entry moves there.
	if o := outcomeOf(outcomes, "library/fifa/fifa-grassroots-coaching-u8-u10.md"); o.Outcome != "moved" || o.ID != "copy" {
		t.Errorf("renamed file outcome = %+v, want moved keeping id copy", o)
	}
	if o := outcomeOf(outcomes, "library/fifa/copy.md"); o.Outcome != "" {
		t.Errorf("moved entry also reported as %+v", o)
	}
	if err := checkManifest(again); err != nil {
		t.Fatalf("rescanned manifest is inconsistent: %v", err)
	}

	if err := writeManifest(manifest, again); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "library/new-body/session-notes-2024.txt")); err != nil {
		t.Fatal(err)
	}
	last, outcomes, err := scanLibrary(context.Background(), manifest, today)
	if err != nil {
		t.Fatal(err)
	}
	if o := outcomeOf(outcomes, "library/new-body/session-notes-2024.txt"); o.Outcome != "missing" || len(last.Documents) != 2 {
		t.Errorf("deleted file outcome = %+v with %d documents, want missing and the entry kept", o, len(last.Documents))
	}
}

func TestScanHelpers(t *testing.T) {
	if got := humanize("fifa-grassroots-coaching-manual-u10", "fifa"); got != "Grassroots Coaching Manual U10" {
		t.Errorf("humanize = %q", got)
	}
	if got := humanize("the-fa-session-programme-12-16-attacking-skills-2023-24", "the-fa"); got != "Session Programme 12-16 Attacking Skills 2023-24" {
		t.Errorf("humanize ranges = %q", got)
	}
	for embedded, want := range map[string]bool{
		"Session programme - pressing and tackling to win the ball":  false, // another file's title
		"2023 Pro Licence Syllabus":                                  false,
		"Skills Development Programme Coaching Manual (10-12 Years)": true,
		"Session programme - pressing and covering to win the ball":  false, // shares only half its words
	} {
		name := map[bool]string{false: "Session Programme 12-16 Attacking Skills", true: "Skills Development Programme Coaching Manual 10-12"}[want]
		if embedded == "2023 Pro Licence Syllabus" {
			name = "C Diploma Syllabus 2023"
		}
		if got := sameDocument(embedded, name); got != want {
			t.Errorf("sameDocument(%q, %q) = %v, want %v", embedded, name, got, want)
		}
	}
	if got := ageGroupsIn("canada-soccer-ages-9-12 Learn to train"); !slices.Equal(got, []string{"U10", "U12"}) {
		t.Errorf("age range = %v", got)
	}
	if got := ageGroupsIn("uefa-u17-u19 youth report"); !slices.Equal(got, []string{"U19"}) {
		t.Errorf("under ages = %v", got)
	}
	for title, good := range map[string]bool{
		"Microsoft Word - manual.docx": false, "AFC_Coaching_Manual_v3": false, "Untitled": false,
		"Grassroots Coaching Manual": true, "Laws of the Game 2024/25": true,
	} {
		if goodTitle(cleanTitle(title)) != good {
			t.Errorf("goodTitle(%q) = %v, want %v", title, !good, good)
		}
	}
	fifa := publisherInfo{name: "FIFA"}
	if got := withoutSite("Ages 4-8: An introduction to Play-Practice-Play - FIFA Training Centre", fifa, "fifa"); got != "Ages 4-8: An introduction to Play-Practice-Play" {
		t.Errorf("withoutSite = %q", got)
	}
	if got := detectLanguage(strings.Repeat("dan yang untuk dengan pemain latihan sepak bola ", 10), "id"); got != "id" {
		t.Errorf("language = %q, want id", got)
	}
	if got := detectLanguage(strings.Repeat("og det er til med spillerne ikke som ", 10), "da"); got != "da" {
		t.Errorf("Scandinavian text in a DBU folder = %q, want da", got)
	}
}
