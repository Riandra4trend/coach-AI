package rag

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/db"
	"github.com/football-coach-ai/api/internal/logx"
	"github.com/football-coach-ai/api/internal/store"
)

// fallbackLog keeps an embedding or vector-index outage to one warning a minute per kind of
// failure; every search during the outage would otherwise warn, twice for the two scopes.
var fallbackLog = logx.NewThrottle(time.Minute)

const (
	eventSemanticUnavailable = "rag.semantic_unavailable"
	eventVectorSearchFailed  = "rag.vector_search_failed"
)

// Citation is what a coach can click: an authorized excerpt with its document location.
type Citation struct {
	ID         string  `json:"id"`
	DocumentID string  `json:"document_id"`
	Title      string  `json:"title"`
	Section    string  `json:"section"`
	Page       int     `json:"page"`
	Excerpt    string  `json:"excerpt"`
	Score      float64 `json:"score"`
	Scope      string  `json:"scope"`
}

type Embedder interface {
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
	EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error)
	Available() bool
}

// ErrDailyQuota wraps an embedding error caused by a quota that resets once a day, such as the
// free tier's daily embedding requests. Retrying within minutes cannot succeed, so indexing waits
// for the reset instead.
var ErrDailyQuota = errors.New("the daily embedding quota is used up")

type Retriever struct {
	cfg    config.Config
	store  *store.Store
	chroma *Chroma
	embed  Embedder
}

func NewRetriever(cfg config.Config, db *store.Store, chroma *Chroma, embed Embedder) *Retriever {
	return &Retriever{cfg: cfg, store: db, chroma: chroma, embed: embed}
}

const excerptLength = 700

// Search combines semantic and keyword candidates and then resolves every surviving
// identifier against PostgreSQL. Chroma never supplies text: it only proposes IDs, which
// are worthless unless the organization can still read that document version.
func (r *Retriever) Search(ctx context.Context, orgID, query string, limit int) ([]Citation, string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, "none", nil
	}
	if limit <= 0 || limit > 12 {
		limit = 6
	}
	mode := "keyword"
	ranks := map[string]float64{}
	addRanking := func(ids []string, weight float64) {
		for position, id := range ids {
			// Reciprocal rank fusion: a chunk found by both routes outranks one found by either.
			ranks[id] += weight / float64(60+position+1)
		}
	}
	keyword, err := r.keywordSearch(ctx, orgID, query)
	if err != nil {
		return nil, mode, err
	}
	addRanking(keyword, 1)
	if r.embed != nil && r.embed.Available() && r.chroma.Configured() {
		vector, err := r.embed.EmbedQuery(ctx, query)
		if err != nil {
			slog.Log(ctx, fallbackLog.Level(eventSemanticUnavailable, slog.LevelWarn), eventSemanticUnavailable,
				"detail", "using keyword search", logx.KeyError, err)
		} else {
			semantic := 0
			for _, scope := range []string{orgID, ""} {
				ids, err := r.chroma.Query(ctx, scope, vector)
				if err != nil {
					slog.Log(ctx, fallbackLog.Level(eventVectorSearchFailed, slog.LevelWarn), eventVectorSearchFailed,
						"detail", "using keyword search", logx.KeyError, err)
					continue
				}
				addRanking(ids, 1.2)
				semantic++
			}
			if semantic > 0 {
				mode = "hybrid"
			}
		}
	}
	if len(ranks) == 0 {
		return []Citation{}, mode, nil
	}
	candidates := make([]string, 0, len(ranks))
	for id := range ranks {
		candidates = append(candidates, id)
	}
	authorized, err := r.resolve(ctx, orgID, candidates)
	if err != nil {
		return nil, mode, err
	}
	for i := range authorized {
		authorized[i].Score = ranks[authorized[i].ID]
	}
	// Sort by fused score; the list is small, so an insertion pass is enough.
	for i := 1; i < len(authorized); i++ {
		for j := i; j > 0 && authorized[j].Score > authorized[j-1].Score; j-- {
			authorized[j], authorized[j-1] = authorized[j-1], authorized[j]
		}
	}
	if len(authorized) > limit {
		authorized = authorized[:limit]
	}
	return authorized, mode, nil
}

// keywordSearch uses the sqlc-generated query so the SQL is reviewed once and typed at the
// call site. Row-level security still applies inside the tenant transaction.
func (r *Retriever) keywordSearch(ctx context.Context, orgID, query string) ([]string, error) {
	var ids []string
	err := r.store.WithOrg(ctx, orgID, func(tx pgx.Tx) error {
		rows, err := db.New(tx).SearchKnowledge(ctx, db.SearchKnowledgeParams{
			Query: query, OrganizationID: orgID, IndexVersion: r.cfg.IndexVersion,
		})
		if err != nil {
			return err
		}
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		return nil
	})
	return ids, err
}

// resolve is the authorization boundary. Row-level security plus the active-version join
// means a deleted, superseded, or foreign chunk cannot return text even if its vector lingers.
func (r *Retriever) resolve(ctx context.Context, orgID string, ids []string) ([]Citation, error) {
	items := make([]Citation, 0, len(ids))
	err := r.store.WithOrg(ctx, orgID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT c.id::text,c.document_id::text,d.title,c.section,c.page,
		  left(c.chunk_text,$3),CASE WHEN c.organization_id IS NULL THEN 'GLOBAL' ELSE 'ORGANIZATION' END
		 FROM document_chunks c JOIN knowledge_documents d ON d.id=c.document_id
		 WHERE c.id=ANY($1::uuid[]) AND d.deleted_at IS NULL AND c.version=d.active_version AND c.index_version=$2`,
			ids, r.cfg.IndexVersion, excerptLength)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item Citation
			if err := rows.Scan(&item.ID, &item.DocumentID, &item.Title, &item.Section, &item.Page, &item.Excerpt, &item.Scope); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	return items, err
}

// Reauthorize confirms a set of chunk IDs is still readable, used before a plan that cites
// them is stored or shown.
func (r *Retriever) Reauthorize(ctx context.Context, orgID string, ids []string) ([]Citation, error) {
	if len(ids) == 0 {
		return []Citation{}, nil
	}
	return r.resolve(ctx, orgID, ids)
}
