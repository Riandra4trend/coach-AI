package knowledge

import (
	"context"
	"strings"
	"testing"
)

func TestMarkdownKeepsHeadingsWithTheirParagraphs(t *testing.T) {
	document := "# Receiving\n\nScan before the ball arrives.\n\n## Practice design\n\nUse twelve metre squares.\n"
	paragraphs, err := Extract(context.Background(), "text/plain", []byte(document))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if len(paragraphs) != 2 {
		t.Fatalf("expected two paragraphs, got %d: %+v", len(paragraphs), paragraphs)
	}
	if paragraphs[0].Section != "Receiving" || paragraphs[1].Section != "Practice design" {
		t.Fatalf("section headings were lost: %+v", paragraphs)
	}
}

func TestHTMLExtractionDropsScriptsAndKeepsStructure(t *testing.T) {
	page := `<html><body><script>alert('x')</script><h2>Pressing</h2><p>Press on the first touch.</p>
	<ul><li>Cut the inside pass</li></ul></body></html>`
	paragraphs, err := Extract(context.Background(), "text/html", []byte(page))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	joined := ""
	for _, paragraph := range paragraphs {
		joined += paragraph.Text + "|"
	}
	if strings.Contains(joined, "alert") {
		t.Fatalf("script content must not be extracted: %s", joined)
	}
	if !strings.Contains(joined, "Press on the first touch.") || !strings.Contains(joined, "Cut the inside pass") {
		t.Fatalf("expected paragraph and list text, got %s", joined)
	}
	for _, paragraph := range paragraphs {
		if paragraph.Text == "Press on the first touch." && paragraph.Section != "Pressing" {
			t.Fatalf("heading was not carried onto the paragraph: %+v", paragraph)
		}
	}
}

// Citations are only trustworthy when a chunk belongs to exactly one page and section.
func TestChunksNeverSpanPagesOrSections(t *testing.T) {
	paragraphs := []Paragraph{
		{Text: strings.Repeat("first page content. ", 40), Section: "Build-up", Page: 1},
		{Text: strings.Repeat("second page content. ", 40), Section: "Build-up", Page: 2},
		{Text: strings.Repeat("third section content. ", 40), Section: "Finishing", Page: 2},
	}
	chunks := ChunkParagraphs(paragraphs)
	if len(chunks) < 3 {
		t.Fatalf("expected at least one chunk per page and section, got %d", len(chunks))
	}
	for _, chunk := range chunks {
		if strings.Contains(chunk.Text, "first page") && strings.Contains(chunk.Text, "second page") {
			t.Fatal("a chunk must not span two pages")
		}
		if strings.Contains(chunk.Text, "second page") && strings.Contains(chunk.Text, "third section") {
			t.Fatal("a chunk must not span two sections")
		}
		if chunk.Page == 0 || chunk.Section == "" {
			t.Fatalf("chunk lost its citation metadata: %+v", chunk)
		}
	}
}

func TestLongParagraphIsSplitWithinTheEmbeddingLimit(t *testing.T) {
	long := strings.Repeat("possession under pressure ", 900)
	chunks := ChunkParagraphs([]Paragraph{{Text: long, Section: "Possession", Page: 3}})
	if len(chunks) < 2 {
		t.Fatalf("an oversized paragraph must be split, got %d chunk(s)", len(chunks))
	}
	for _, chunk := range chunks {
		if runes := len([]rune(chunk.Text)); runes > 4800 {
			t.Fatalf("chunk of %d runes exceeds the configured ceiling", runes)
		}
		if chunk.Page != 3 {
			t.Fatalf("split chunks must keep the source page, got %d", chunk.Page)
		}
	}
}

func TestEmptyInputProducesNoChunks(t *testing.T) {
	if chunks := ChunkParagraphs([]Paragraph{{Text: "   ", Section: "", Page: 1}}); len(chunks) != 0 {
		t.Fatalf("blank input must not produce chunks, got %d", len(chunks))
	}
}
