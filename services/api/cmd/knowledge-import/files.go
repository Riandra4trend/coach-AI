package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"time"

	"github.com/football-coach-ai/api/internal/storage"
)

var errMissing = errors.New("original is missing")

// readOriginal opens the file through the manifest directory's os.Root, so neither a crafted
// path nor a symlink can make the importer read or upload anything outside the library.
func readOriginal(root *os.Root, d Document, limit int64) ([]byte, error) {
	f, err := root.Open(d.File)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errMissing
	}
	if err != nil {
		return nil, fmt.Errorf("%s cannot be opened: %w", d.File, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", d.File)
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("%s is %d bytes, above the %d MiB import limit", d.File, info.Size(), limit>>20)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read: %w", d.File, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s grew above the %d MiB import limit while being read", d.File, limit>>20)
	}
	return data, nil
}

// verify pins the bytes to the manifest. A publisher silently replacing a file must never
// change what coaches are shown without a curator reviewing and re-recording it.
func verify(d Document, data []byte) error {
	sum := sha256.Sum256(data)
	if actual := hex.EncodeToString(sum[:]); actual != d.SHA256 {
		return fmt.Errorf("%s has sha256 %s but the manifest records %s; review the file and update the manifest, or restore the recorded edition",
			d.File, actual, d.SHA256)
	}
	if int64(len(data)) != d.Bytes {
		return fmt.Errorf("%s is %d bytes but the manifest records %d", d.File, len(data), d.Bytes)
	}
	return nil
}

// A mainstream browser identity: several federation sites refuse unknown clients outright.
const browserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"

// fetcher downloads a missing original from its manifest source_url. It trusts nothing it
// receives: the bytes are kept only when their sha256 and size match the manifest.
type fetcher struct {
	client *http.Client
	limit  int64
}

func newFetcher() *fetcher {
	return &fetcher{
		client: &http.Client{Timeout: 5 * time.Minute, CheckRedirect: httpsRedirects},
		limit:  storage.MaxImport,
	}
}

func httpsRedirects(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if req.URL.Scheme != "https" {
		return fmt.Errorf("refused a redirect to non-HTTPS %s", req.URL.Redacted())
	}
	return nil
}

func (f *fetcher) fetch(ctx context.Context, root *os.Root, d Document) error {
	if checkURL("source_url", d.SourceURL) != "" {
		return fmt.Errorf("source_url %q is not an https URL", d.SourceURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.SourceURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", browserAgent)
	req.Header.Set("Accept", "application/pdf,text/html;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en;q=0.9,*;q=0.5")
	res, err := f.client.Do(req)
	if err != nil {
		return fmt.Errorf("download from %s failed: %w", d.SourceURL, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("download from %s returned HTTP %d", d.SourceURL, res.StatusCode)
	}
	if res.ContentLength > f.limit {
		return fmt.Errorf("%s announces %d bytes, above the %d MiB import limit", d.SourceURL, res.ContentLength, f.limit>>20)
	}
	if err := root.MkdirAll(path.Dir(d.File), 0o755); err != nil {
		return fmt.Errorf("cannot create the folder for %s: %w", d.File, err)
	}
	// A unique partial name keeps an interrupted or concurrent download from ever being
	// mistaken for the original; only verified bytes are renamed into place.
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		return err
	}
	partial := d.File + ".part-" + hex.EncodeToString(suffix)
	out, err := root.OpenFile(partial, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("cannot write %s: %w", partial, err)
	}
	kept := false
	defer func() {
		if !kept {
			out.Close()
			root.Remove(partial)
		}
	}()
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(res.Body, f.limit+1))
	if err != nil {
		return fmt.Errorf("download from %s was interrupted: %w", d.SourceURL, err)
	}
	if written > f.limit {
		return fmt.Errorf("%s is larger than the %d MiB import limit", d.SourceURL, f.limit>>20)
	}
	if actual := hex.EncodeToString(hash.Sum(nil)); actual != d.SHA256 {
		return fmt.Errorf("%s served content with sha256 %s but the manifest records %s; the publisher may have changed the file, so review the new edition before updating the manifest",
			d.SourceURL, actual, d.SHA256)
	}
	if written != d.Bytes {
		return fmt.Errorf("%s served %d bytes but the manifest records %d", d.SourceURL, written, d.Bytes)
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := root.Rename(partial, d.File); err != nil {
		return fmt.Errorf("cannot move the download into %s: %w", d.File, err)
	}
	kept = true
	return nil
}
