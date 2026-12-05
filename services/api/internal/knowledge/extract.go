package knowledge

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"unicode"

	"golang.org/x/net/html"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/messages"
)

var ErrOCRRequired = errors.New(messages.DocumentNeedsOCR)

// Failures the coach can act on carry their own message to the document's status; anything else
// (a missing pdftotext binary, a parser error) is logged and shown as a generic indexing failure.
var (
	errTextTooLarge    = apperr.New(apperr.KindValidation, messages.DocumentTextTooLarge)
	errDOCXMissingBody = apperr.New(apperr.KindValidation, messages.DocumentDOCXMissingBody)
)

type Paragraph struct {
	Text    string
	Section string
	Page    int
}
type Chunk struct {
	Text    string
	Section string
	Page    int
}

func Extract(ctx context.Context, kind string, data []byte) ([]Paragraph, error) {
	switch kind {
	case "application/pdf":
		f, err := os.CreateTemp("", "coach-document-*.pdf")
		if err != nil {
			return nil, err
		}
		defer os.Remove(f.Name())
		if _, err = f.Write(data); err != nil {
			f.Close()
			return nil, err
		}
		if err = f.Close(); err != nil {
			return nil, err
		}
		// Poppler runs without a shell; the temp path never comes from a filename.
		cmd := exec.CommandContext(ctx, "pdftotext", "-layout", "-enc", "UTF-8", f.Name(), "-")
		var out limitedBuffer
		cmd.Stdout = &out
		var stderr limitedBuffer
		cmd.Stderr = &stderr
		if err = cmd.Run(); err != nil {
			return nil, fmt.Errorf("PDF extraction failed (install Poppler pdftotext): %w", err)
		}
		if strings.TrimSpace(out.String()) == "" {
			return nil, ErrOCRRequired
		}
		var result []Paragraph
		for i, page := range strings.Split(out.String(), "\f") {
			result = append(result, paragraphs(page, i+1)...)
		}
		return result, nil
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return extractDOCX(data)
	case "text/html":
		root, err := html.Parse(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		var result []Paragraph
		section := ""
		var text func(*html.Node) string
		text = func(n *html.Node) string {
			if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style" || n.Data == "nav") {
				return ""
			}
			if n.Type == html.TextNode {
				return n.Data
			}
			var b strings.Builder
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				b.WriteString(text(c))
				if c.Type == html.ElementNode {
					b.WriteByte(' ')
				}
			}
			return b.String()
		}
		var walk func(*html.Node)
		walk = func(n *html.Node) {
			if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style" || n.Data == "nav") {
				return
			}
			if n.Type == html.ElementNode && (n.Data == "p" || n.Data == "li" || n.Data == "pre" || (len(n.Data) == 2 && n.Data[0] == 'h' && n.Data[1] >= '1' && n.Data[1] <= '6')) {
				t := strings.Join(strings.Fields(text(n)), " ")
				if strings.HasPrefix(n.Data, "h") {
					section = t
				}
				if t != "" {
					result = append(result, Paragraph{t, section, 1})
				}
				return
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(root)
		if len(result) == 0 {
			result = paragraphs(text(root), 1)
		}
		return result, nil
	default:
		return paragraphs(string(data), 1), nil
	}
}

type limitedBuffer struct{ bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 16<<20 {
		return 0, errTextTooLarge
	}
	return b.Buffer.Write(p)
}

func paragraphs(text string, page int) []Paragraph {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var result []Paragraph
	section := ""
	var current []string
	flush := func() {
		if len(current) > 0 {
			result = append(result, Paragraph{strings.Join(current, " "), section, page})
			current = nil
		}
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			flush()
			continue
		}
		heading := strings.HasPrefix(line, "#") || (len([]rune(line)) < 100 && line == strings.ToUpper(line) && strings.IndexFunc(line, unicode.IsLetter) >= 0)
		if heading {
			flush()
			section = strings.TrimSpace(strings.TrimLeft(line, "#"))
			continue
		}
		current = append(current, line)
	}
	flush()
	return result
}

func extractDOCX(data []byte) ([]Paragraph, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	for _, f := range z.File {
		if f.Name != "word/document.xml" {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		d := xml.NewDecoder(io.LimitReader(r, 16<<20))
		var result []Paragraph
		var b strings.Builder
		section := ""
		page := 1
		heading := false
		for {
			tok, e := d.Token()
			if e == io.EOF {
				break
			}
			if e != nil {
				return nil, e
			}
			switch t := tok.(type) {
			case xml.StartElement:
				if t.Name.Local == "p" {
					b.Reset()
					heading = false
				}
				if t.Name.Local == "pStyle" {
					for _, a := range t.Attr {
						if a.Name.Local == "val" && strings.HasPrefix(strings.ToLower(a.Value), "heading") {
							heading = true
						}
					}
				}
				if t.Name.Local == "t" {
					var s string
					if e = d.DecodeElement(&s, &t); e != nil {
						return nil, e
					}
					b.WriteString(s)
				}
				if t.Name.Local == "tab" {
					b.WriteByte(' ')
				}
				if t.Name.Local == "br" {
					b.WriteByte(' ')
					for _, a := range t.Attr {
						if a.Name.Local == "type" && a.Value == "page" {
							page++
						}
					}
				}
			case xml.EndElement:
				if t.Name.Local == "p" {
					s := strings.TrimSpace(b.String())
					if heading {
						section = s
					}
					if s != "" {
						result = append(result, Paragraph{s, section, page})
					}
				}
			}
		}
		return result, nil
	}
	return nil, errDOCXMissingBody
}

// ChunkParagraphs retains paragraph boundaries and never overlaps across a page or heading.
// A hard 4800-rune ceiling also bounds pathological no-whitespace input for embeddings.
func ChunkParagraphs(paras []Paragraph) []Chunk {
	const target = 3200
	const maximum = 4800
	const overlap = 400
	var chunks []Chunk
	var runes []rune
	section := ""
	page := 0
	flush := func(keep bool) {
		if len(runes) == 0 {
			return
		}
		chunks = append(chunks, Chunk{strings.TrimSpace(string(runes)), section, page})
		if keep && len(runes) > overlap {
			tail := runes[len(runes)-overlap:]
			if i := strings.IndexAny(string(tail), " \n"); i >= 0 {
				tail = []rune(string(tail)[i+1:])
			}
			runes = append([]rune(nil), tail...)
		} else {
			runes = nil
		}
	}
	for _, p := range paras {
		text := []rune(strings.TrimSpace(p.Text))
		if len(text) == 0 {
			continue
		}
		if p.Page != page || p.Section != section {
			flush(false)
			page = p.Page
			section = p.Section
		}
		for len(text) > 0 {
			if len(runes) > 0 && len(runes)+len(text)+2 > maximum {
				flush(true)
			}
			room := maximum - len(runes) - 2
			take := len(text)
			if take > room {
				take = room
				for i := take; i > take/2; i-- {
					if unicode.IsSpace(text[i-1]) {
						take = i
						break
					}
				}
			}
			if len(runes) > 0 {
				runes = append(runes, '\n', '\n')
			}
			runes = append(runes, text[:take]...)
			text = text[take:]
			if len(text) > 0 || len(runes) >= target {
				flush(len(text) > 0)
			}
		}
	}
	flush(false)
	return chunks
}
