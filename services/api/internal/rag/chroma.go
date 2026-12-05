package rag

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/messages"
	"github.com/google/uuid"
)

// CodeSearchUnconfigured tells the web app semantic search is switched off on this server. The
// missing setting is named in the startup log (config.Gaps), not to the coach.
const CodeSearchUnconfigured = "search_unconfigured"

var ErrSearchUnconfigured = apperr.Coded(apperr.KindUnavailable, CodeSearchUnconfigured, messages.SearchUnconfigured)

type Chroma struct {
	cfg    config.Config
	client *http.Client
}
type Vector struct {
	ID         string
	Values     []float32
	DocumentID string
	Version    int
}

func NewChroma(cfg config.Config) *Chroma {
	return &Chroma{cfg, &http.Client{Timeout: 45 * time.Second}}
}
func (c *Chroma) Configured() bool { return c != nil && c.cfg.ChromaURL != "" }
func (c *Chroma) collectionName(org string) (string, error) {
	scope := "global"
	if org != "" {
		id, err := uuid.Parse(org)
		if err != nil {
			return "", fmt.Errorf("invalid trusted organization ID")
		}
		scope = "org_" + strings.ReplaceAll(id.String(), "-", "")
	}
	h := sha256.Sum256([]byte(fmt.Sprintf("%s:%s:%d:paragraph-v1", c.cfg.IndexVersion, c.cfg.GeminiEmbeddingModel, c.cfg.EmbeddingDimensions)))
	return "coach_" + scope + "_" + hex.EncodeToString(h[:8]), nil
}
func (c *Chroma) path() string {
	return "/api/v2/tenants/" + url.PathEscape(c.cfg.ChromaTenant) + "/databases/" + url.PathEscape(c.cfg.ChromaDatabase) + "/collections"
}
func (c *Chroma) request(ctx context.Context, method, path string, body, out any) (int, error) {
	if !c.Configured() {
		return 0, ErrSearchUnconfigured
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.cfg.ChromaURL, "/")+path, reader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.ChromaToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.ChromaToken)
		req.Header.Set("X-Chroma-Token", c.cfg.ChromaToken)
	}
	res, err := c.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		return res.StatusCode, fmt.Errorf("Chroma returned HTTP %d", res.StatusCode)
	}
	if out != nil {
		err = json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(out)
	}
	return res.StatusCode, err
}
func (c *Chroma) collection(ctx context.Context, org string, create bool) (string, error) {
	name, err := c.collectionName(org)
	if err != nil {
		return "", err
	}
	var result struct {
		ID string `json:"id"`
	}
	if create {
		_, err = c.request(ctx, http.MethodPost, c.path(), map[string]any{"name": name, "get_or_create": true, "configuration": map[string]any{"hnsw": map[string]any{"space": "cosine"}}, "metadata": map[string]any{"embedding_model": c.cfg.GeminiEmbeddingModel, "dimensions": c.cfg.EmbeddingDimensions, "index_version": c.cfg.IndexVersion, "preprocessing": "paragraph-v1"}}, &result)
	} else {
		var code int
		code, err = c.request(ctx, http.MethodGet, c.path()+"/"+url.PathEscape(name), nil, &result)
		if code == 404 {
			return "", nil
		}
	}
	if err != nil {
		return "", err
	}
	if result.ID == "" {
		return "", fmt.Errorf("Chroma returned an empty collection ID")
	}
	return result.ID, nil
}
func (c *Chroma) Upsert(ctx context.Context, org string, vectors []Vector) error {
	id, err := c.collection(ctx, org, true)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(vectors))
	embeddings := make([][]float32, 0, len(vectors))
	meta := make([]map[string]any, 0, len(vectors))
	for _, v := range vectors {
		if len(v.Values) != c.cfg.EmbeddingDimensions {
			return fmt.Errorf("embedding dimensions do not match index")
		}
		ids = append(ids, v.ID)
		embeddings = append(embeddings, v.Values)
		meta = append(meta, map[string]any{"document_id": v.DocumentID, "version": v.Version, "index_version": c.cfg.IndexVersion})
	}
	_, err = c.request(ctx, http.MethodPost, c.path()+"/"+id+"/upsert", map[string]any{"ids": ids, "embeddings": embeddings, "metadatas": meta}, nil)
	return err
}
func (c *Chroma) Query(ctx context.Context, org string, vector []float32) ([]string, error) {
	id, err := c.collection(ctx, org, false)
	if err != nil || id == "" {
		return nil, err
	}
	var out struct {
		IDs [][]string `json:"ids"`
	}
	_, err = c.request(ctx, http.MethodPost, c.path()+"/"+id+"/query", map[string]any{"query_embeddings": [][]float32{vector}, "n_results": 24, "where": map[string]any{"index_version": c.cfg.IndexVersion}, "include": []string{"distances"}}, &out)
	if err != nil {
		return nil, err
	}
	if len(out.IDs) == 0 {
		return nil, nil
	}
	return out.IDs[0], nil
}
func (c *Chroma) DeleteDocument(ctx context.Context, org, document string) error {
	id, err := c.collection(ctx, org, false)
	if err != nil || id == "" {
		return err
	}
	_, err = c.request(ctx, http.MethodPost, c.path()+"/"+id+"/delete", map[string]any{"where": map[string]any{"document_id": document}}, nil)
	return err
}
func (c *Chroma) Verify(ctx context.Context, org string, ids []string) error {
	id, err := c.collection(ctx, org, false)
	if err != nil {
		return err
	}
	if id == "" {
		return fmt.Errorf("indexed collection missing")
	}
	var out struct {
		IDs []string `json:"ids"`
	}
	_, err = c.request(ctx, http.MethodPost, c.path()+"/"+id+"/get", map[string]any{"ids": ids, "include": []string{}}, &out)
	if err != nil {
		return err
	}
	if len(out.IDs) != len(ids) {
		return fmt.Errorf("only %d of %d vectors available", len(out.IDs), len(ids))
	}
	return nil
}
