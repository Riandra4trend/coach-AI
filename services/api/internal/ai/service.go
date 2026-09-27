package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/riverqueue/river"

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/knowledge"
	"github.com/football-coach-ai/api/internal/rag"
	"github.com/football-coach-ai/api/internal/storage"
	"github.com/football-coach-ai/api/internal/store"
)

type Service struct {
	cfg       config.Config
	store     *store.Store
	gemini    *Gemini
	chroma    *rag.Chroma
	retriever *rag.Retriever
	files     *storage.S3
	ingestor  *knowledge.Ingestor
	queue     *river.Client[pgx.Tx]
	tools     []tool
}

func New(ctx context.Context, cfg config.Config, db *store.Store) (*Service, error) {
	gemini, err := NewGemini(ctx, cfg)
	if err != nil {
		return nil, err
	}
	// A missing or unreachable dependency disables only the feature that needs it: the rest
	// of the coaching workspace keeps working, and the UI reports what is unavailable.
	files, err := storage.New(ctx, cfg)
	if err != nil {
		slog.Warn("document storage unavailable; knowledge uploads are disabled", "error", err.Error())
		files = nil
	}
	chroma := rag.NewChroma(cfg)
	var embedder rag.Embedder
	if gemini.Available() {
		embedder = gemini
	}
	service := &Service{
		cfg: cfg, store: db, gemini: gemini, chroma: chroma, files: files,
		retriever: rag.NewRetriever(cfg, db, chroma, embedder),
		ingestor:  knowledge.NewIngestor(cfg, db, files, chroma, embedder),
	}
	service.tools = service.toolset()
	return service, nil
}

func (s *Service) SetQueue(queue *river.Client[pgx.Tx]) { s.queue = queue }

func (s *Service) RegisterWorkers(workers *river.Workers) { s.ingestor.RegisterWorkers(workers) }

func (s *Service) Routes(r chi.Router) {
	assistant := auth.Require("ai:use")
	read := auth.Require("team:read")
	write := auth.Require("knowledge:write")
	r.With(assistant).Get("/conversations", s.listConversations)
	r.With(assistant).Post("/conversations", s.createConversation)
	r.With(assistant).Get("/conversations/{conversation}/messages", s.listMessages)
	r.With(assistant).Post("/conversations/{conversation}/messages", s.postMessage)
	// Linking changes what everyone reading the conversation is shown, so it takes the same
	// rights as drafting the curriculum.
	r.With(assistant, auth.Require("training:write")).Post("/conversations/{conversation}/messages/{message}/curriculum", s.linkCurriculum)
	r.With(read).Get("/knowledge/documents", s.listDocuments)
	r.With(write).Post("/knowledge/documents", s.uploadDocument)
	r.With(read).Get("/knowledge/documents/{document}", s.getDocument)
	r.With(write).Post("/knowledge/documents/{document}/reindex", s.reindexDocument)
	r.With(write).Delete("/knowledge/documents/{document}", s.deleteDocument)
	r.With(read).Post("/knowledge/search", s.searchKnowledge)
}

type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }
func fail(status int, message string) error {
	return &apiError{status, message}
}

func errorResponse(err error) (int, string) {
	var api *apiError
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &api):
		return api.status, api.message
	case errors.Is(err, auth.ErrForbidden):
		return 403, "You do not have access to this team."
	case errors.Is(err, ErrUnconfigured):
		return 503, ErrUnconfigured.Error()
	case errors.Is(err, pgx.ErrNoRows):
		return 404, "Resource not found."
	case errors.As(err, &pg):
		if pg.Code == "23505" {
			return 409, "That record already exists."
		}
	}
	return 500, "The request could not be completed; please retry."
}

func respond(w http.ResponseWriter, r *http.Request, err error) {
	status, message := errorResponse(err)
	if status >= 500 {
		slog.ErrorContext(r.Context(), "ai request failed", "path", r.URL.Path, "error", err.Error())
	}
	httpx.Error(w, status, message)
}

func (s *Service) run(w http.ResponseWriter, r *http.Request, fn func(tx pgx.Tx) error) bool {
	p := auth.Current(r.Context())
	if err := s.store.WithIdentity(r.Context(), p.OrganizationID, p.UserID, fn); err != nil {
		respond(w, r, err)
		return false
	}
	return true
}

// Conversations -------------------------------------------------------------

type Conversation struct {
	ID        string    `json:"id"`
	TeamID    string    `json:"team_id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Service) listConversations(w http.ResponseWriter, r *http.Request) {
	teamID := r.URL.Query().Get("team_id")
	p := auth.Current(r.Context())
	items := make([]Conversation, 0)
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, teamID); err != nil {
			return err
		}
		rows, err := tx.Query(r.Context(), `SELECT id::text,team_id::text,title,created_at FROM conversations
		 WHERE organization_id=$1 AND team_id=$2 ORDER BY created_at DESC LIMIT 100`, p.OrganizationID, teamID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item Conversation
			if err := rows.Scan(&item.ID, &item.TeamID, &item.Title, &item.CreatedAt); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	}) {
		httpx.JSON(w, 200, map[string]any{"items": items})
	}
}

func (s *Service) createConversation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TeamID string `json:"team_id"`
		Title  string `json:"title"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		in.Title = "New conversation"
	}
	in.Title = truncate(in.Title, 160)
	p := auth.Current(r.Context())
	item := Conversation{ID: store.NewID(), TeamID: in.TeamID, Title: in.Title, CreatedAt: time.Now()}
	if s.run(w, r, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(r.Context(), tx, in.TeamID); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `INSERT INTO conversations(id,organization_id,team_id,title,created_by)
		 VALUES($1,$2,$3,$4,$5)`, item.ID, p.OrganizationID, in.TeamID, item.Title, p.UserID)
		return err
	}) {
		httpx.JSON(w, 201, item)
	}
}

type Message struct {
	ID        string         `json:"id"`
	Role      string         `json:"role"`
	Content   string         `json:"content"`
	Metadata  map[string]any `json:"metadata"`
	CreatedAt time.Time      `json:"created_at"`
}

// messageOrder is conversation order. Answers stored before persist used clock_timestamp()
// share their question's created_at, so on a tie the coach's message comes first.
// newestMessageFirst is its exact reverse.
const (
	messageOrder       = `created_at,CASE role WHEN 'user' THEN 0 ELSE 1 END,id`
	newestMessageFirst = `created_at DESC,CASE role WHEN 'user' THEN 0 ELSE 1 END DESC,id DESC`
)

func (s *Service) loadConversation(ctx context.Context, tx pgx.Tx, id string) (Conversation, error) {
	p := auth.Current(ctx)
	if !auth.ValidID(id) {
		return Conversation{}, fail(400, "Invalid conversation identifier.")
	}
	var item Conversation
	if err := tx.QueryRow(ctx, `SELECT id::text,team_id::text,title,created_at FROM conversations
	 WHERE organization_id=$1 AND id=$2`, p.OrganizationID, id).Scan(&item.ID, &item.TeamID, &item.Title, &item.CreatedAt); err != nil {
		return Conversation{}, err
	}
	return item, auth.CheckTeam(ctx, tx, item.TeamID)
}

func (s *Service) listMessages(w http.ResponseWriter, r *http.Request) {
	p := auth.Current(r.Context())
	items := make([]Message, 0)
	if s.run(w, r, func(tx pgx.Tx) error {
		conversation, err := s.loadConversation(r.Context(), tx, chi.URLParam(r, "conversation"))
		if err != nil {
			return err
		}
		// The newest 200 in conversation order, like loadHistory, so a long conversation still
		// shows its latest answers.
		rows, err := tx.Query(r.Context(), `SELECT id::text,role,content,metadata,created_at FROM (
		 SELECT id,role,content,metadata,created_at FROM messages WHERE organization_id=$1 AND conversation_id=$2 AND role<>'tool'
		 ORDER BY `+newestMessageFirst+` LIMIT 200) recent ORDER BY `+messageOrder,
			p.OrganizationID, conversation.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item Message
			if err := rows.Scan(&item.ID, &item.Role, &item.Content, &item.Metadata, &item.CreatedAt); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	}) {
		httpx.JSON(w, 200, map[string]any{"items": items})
	}
}

// linkCurriculum records on an answer the curriculum that was drafted from its suggestion, so
// the conversation shows that draft instead of offering to create another.
func (s *Service) linkCurriculum(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CurriculumID string `json:"curriculum_id"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	messageID := chi.URLParam(r, "message")
	if !auth.ValidID(messageID) {
		respond(w, r, fail(400, "Invalid message identifier."))
		return
	}
	if !auth.ValidID(in.CurriculumID) {
		respond(w, r, fail(400, "curriculum_id must be a curriculum identifier."))
		return
	}
	ctx := r.Context()
	p := auth.Current(ctx)
	var curriculumID string
	if s.run(w, r, func(tx pgx.Tx) error {
		conversation, err := s.loadConversation(ctx, tx, chi.URLParam(r, "conversation"))
		if err != nil {
			return err
		}
		var role, previous string
		var suggested bool
		err = tx.QueryRow(ctx, `SELECT id::text,role,metadata ? 'curriculum_suggestion',COALESCE(metadata->>'curriculum_id','') FROM messages
		 WHERE organization_id=$1 AND conversation_id=$2 AND id=$3 FOR UPDATE`, p.OrganizationID, conversation.ID, messageID).
			Scan(&messageID, &role, &suggested, &previous)
		if errors.Is(err, pgx.ErrNoRows) {
			return fail(404, "Message not found in this conversation.")
		}
		if err != nil {
			return err
		}
		if role != "assistant" || !suggested {
			return fail(409, "Only an assistant answer that suggested a curriculum can be linked to one.")
		}
		var teamID string
		err = tx.QueryRow(ctx, `SELECT id::text,team_id::text FROM curricula WHERE organization_id=$1 AND id=$2`,
			p.OrganizationID, in.CurriculumID).Scan(&curriculumID, &teamID)
		if errors.Is(err, pgx.ErrNoRows) {
			return fail(404, "Curriculum not found.")
		}
		if err != nil {
			return err
		}
		if teamID != conversation.TeamID {
			return fail(409, "This curriculum belongs to a different team than the conversation.")
		}
		if _, err = tx.Exec(ctx, `UPDATE messages SET metadata=metadata||jsonb_build_object('curriculum_id',$3::text)
		 WHERE organization_id=$1 AND id=$2`, p.OrganizationID, messageID, curriculumID); err != nil {
			return err
		}
		// A second link replaces the first, so the log keeps the one it replaced.
		raw, err := json.Marshal(map[string]string{"conversation": conversation.ID, "curriculum": curriculumID, "previous": previous})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO audit_logs(id,organization_id,actor_id,action,resource_type,resource_id,metadata)
		 VALUES($1,$2,$3,'conversation.curriculum_linked','message',$4,$5)`, store.NewID(), p.OrganizationID, p.UserID, messageID, raw)
		return err
	}) {
		httpx.JSON(w, 200, map[string]string{"message_id": messageID, "curriculum_id": curriculumID})
	}
}

// Knowledge -----------------------------------------------------------------

type Document struct {
	ID            string     `json:"id"`
	Scope         string     `json:"scope"`
	Title         string     `json:"title"`
	Filename      string     `json:"filename"`
	Source        string     `json:"source"`
	Status        string     `json:"status"`
	Error         string     `json:"error"`
	ChunkCount    int        `json:"chunk_count"`
	ActiveVersion int        `json:"active_version"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	Chunks        []DocChunk `json:"chunks,omitempty"`
}

type DocChunk struct {
	ID      string `json:"id"`
	Index   int    `json:"chunk_index"`
	Section string `json:"section"`
	Page    int    `json:"page"`
	Text    string `json:"chunk_text"`
}

const documentColumns = `id::text,CASE WHEN organization_id IS NULL THEN 'GLOBAL' ELSE 'ORGANIZATION' END,
 title,filename,source,status,error,chunk_count,active_version,created_at,updated_at`

func scanDocument(row pgx.Row) (Document, error) {
	var d Document
	err := row.Scan(&d.ID, &d.Scope, &d.Title, &d.Filename, &d.Source, &d.Status, &d.Error, &d.ChunkCount,
		&d.ActiveVersion, &d.CreatedAt, &d.UpdatedAt)
	return d, err
}

func (s *Service) listDocuments(w http.ResponseWriter, r *http.Request) {
	items := make([]Document, 0)
	if s.run(w, r, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT `+documentColumns+` FROM knowledge_documents
		 WHERE deleted_at IS NULL ORDER BY created_at DESC,id LIMIT 300`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			document, err := scanDocument(rows)
			if err != nil {
				return err
			}
			items = append(items, document)
		}
		return rows.Err()
	}) {
		httpx.JSON(w, 200, map[string]any{"items": items, "indexing_available": s.gemini.Available() && s.chroma.Configured() && s.files != nil})
	}
}

func safeFilename(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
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

func (s *Service) uploadDocument(w http.ResponseWriter, r *http.Request) {
	if s.files == nil {
		respond(w, r, fail(503, storage.ErrUnavailable.Error()))
		return
	}
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		respond(w, r, fail(400, "Upload a document as multipart form data."))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		respond(w, r, fail(400, "Attach a file in the 'file' field."))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, storage.MaxUpload+1))
	if err != nil {
		respond(w, r, fail(400, "The upload could not be read."))
		return
	}
	contentType, err := storage.ValidateUpload(header.Filename, data)
	if err != nil {
		respond(w, r, fail(415, err.Error()))
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = header.Filename
	}
	title = truncate(title, 200)
	source := truncate(strings.TrimSpace(r.FormValue("source")), 200)
	p := auth.Current(r.Context())
	id := store.NewID()
	objectKey := "organizations/" + p.OrganizationID + "/documents/" + id + "/" + safeFilename(header.Filename)
	if err := s.files.Put(r.Context(), objectKey, contentType, data); err != nil {
		respond(w, r, fail(502, "The document could not be stored. Check object storage and try again."))
		return
	}
	var document Document
	if !s.run(w, r, func(tx pgx.Tx) error {
		var err error
		document, err = scanDocument(tx.QueryRow(r.Context(),
			`INSERT INTO knowledge_documents(id,organization_id,title,filename,content_type,object_key,source,status,created_by)
			 VALUES($1,$2,$3,$4,$5,$6,$7,'QUEUED',$8) RETURNING `+documentColumns,
			id, p.OrganizationID, title, header.Filename, contentType, objectKey, source, p.UserID))
		if err != nil {
			return err
		}
		return s.queueIngestion(r.Context(), tx, p.OrganizationID, id, 1)
	}) {
		return
	}
	httpx.JSON(w, 202, document)
}

// queueIngestion enqueues the durable job in the same transaction as the document state
// change, so a crash cannot leave a document that is queued but never processed.
func (s *Service) queueIngestion(ctx context.Context, tx pgx.Tx, orgID, documentID string, version int) error {
	if _, err := tx.Exec(ctx, `INSERT INTO document_versions(id,organization_id,document_id,version,status,index_version)
	 VALUES($1,NULLIF($2,'')::uuid,$3,$4,'QUEUED',$5)`, store.NewID(), orgID, documentID, version, s.cfg.IndexVersion); err != nil {
		return err
	}
	if s.queue == nil {
		if _, err := tx.Exec(ctx, `UPDATE knowledge_documents SET status='FAILED',
		 error='The background worker is not running, so this document was not indexed. Start the worker and re-index.' WHERE id=$1`, documentID); err != nil {
			return err
		}
		return nil
	}
	_, err := s.queue.InsertTx(ctx, tx, knowledge.IngestArgs{DocumentID: documentID, OrganizationID: orgID, Version: version}, nil)
	return err
}

func (s *Service) getDocument(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "document")
	if !auth.ValidID(id) {
		respond(w, r, fail(400, "Invalid document identifier."))
		return
	}
	var document Document
	if s.run(w, r, func(tx pgx.Tx) error {
		var err error
		document, err = scanDocument(tx.QueryRow(r.Context(), `SELECT `+documentColumns+` FROM knowledge_documents
		 WHERE id=$1 AND deleted_at IS NULL`, id))
		if err != nil {
			return err
		}
		rows, err := tx.Query(r.Context(), `SELECT c.id::text,c.chunk_index,c.section,c.page,left(c.chunk_text,1200)
		 FROM document_chunks c JOIN knowledge_documents d ON d.id=c.document_id
		 WHERE c.document_id=$1 AND c.version=d.active_version ORDER BY c.chunk_index LIMIT 200`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		document.Chunks = make([]DocChunk, 0)
		for rows.Next() {
			var chunk DocChunk
			if err := rows.Scan(&chunk.ID, &chunk.Index, &chunk.Section, &chunk.Page, &chunk.Text); err != nil {
				return err
			}
			document.Chunks = append(document.Chunks, chunk)
		}
		return rows.Err()
	}) {
		httpx.JSON(w, 200, document)
	}
}

func (s *Service) reindexDocument(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "document")
	if !auth.ValidID(id) {
		respond(w, r, fail(400, "Invalid document identifier."))
		return
	}
	p := auth.Current(r.Context())
	version := 0
	if s.run(w, r, func(tx pgx.Tx) error {
		var scope *string
		if err := tx.QueryRow(r.Context(), `SELECT organization_id::text,
		 COALESCE((SELECT max(version) FROM document_versions v WHERE v.document_id=d.id),0)+1
		 FROM knowledge_documents d WHERE d.id=$1 AND d.deleted_at IS NULL FOR UPDATE`, id).Scan(&scope, &version); err != nil {
			return err
		}
		if scope == nil {
			return fail(403, "Global library documents are maintained by the platform administrator.")
		}
		if _, err := tx.Exec(r.Context(), `UPDATE knowledge_documents SET status='QUEUED',error='',updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		return s.queueIngestion(r.Context(), tx, p.OrganizationID, id, version)
	}) {
		httpx.JSON(w, 202, map[string]any{"queued": true, "version": version})
	}
}

func (s *Service) deleteDocument(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "document")
	if !auth.ValidID(id) {
		respond(w, r, fail(400, "Invalid document identifier."))
		return
	}
	p := auth.Current(r.Context())
	var objectKey string
	if !s.run(w, r, func(tx pgx.Tx) error {
		var scope *string
		if err := tx.QueryRow(r.Context(), `SELECT organization_id::text,object_key FROM knowledge_documents
		 WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&scope, &objectKey); err != nil {
			return err
		}
		if scope == nil {
			return fail(403, "Global library documents are maintained by the platform administrator.")
		}
		// Access is revoked in PostgreSQL first: retrieval stops immediately even though the
		// vector and object cleanup below happens afterwards.
		if _, err := tx.Exec(r.Context(), `UPDATE knowledge_documents SET deleted_at=now(),status='DELETED',active_version=0,updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM document_chunks WHERE document_id=$1`, id); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `INSERT INTO audit_logs(id,organization_id,actor_id,action,resource_type,resource_id,metadata)
		 VALUES($1,$2,$3,'knowledge.deleted','knowledge_document',$4,'{}')`, store.NewID(), p.OrganizationID, p.UserID, id)
		return err
	}) {
		return
	}
	if err := s.ingestor.RemoveVectors(r.Context(), p.OrganizationID, id); err != nil {
		slog.WarnContext(r.Context(), "vector cleanup pending", "document", id, "error", err.Error())
	}
	if s.files != nil {
		if err := s.files.Delete(r.Context(), objectKey); err != nil {
			slog.WarnContext(r.Context(), "stored original cleanup pending", "document", id, "error", err.Error())
		}
	}
	httpx.JSON(w, 200, map[string]bool{"deleted": true})
}

func (s *Service) searchKnowledge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Query string `json:"query"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Query = strings.TrimSpace(in.Query)
	if in.Query == "" || len(in.Query) > 500 {
		respond(w, r, fail(400, "Enter a search query of at most 500 characters."))
		return
	}
	p := auth.Current(r.Context())
	items, mode, err := s.retriever.Search(r.Context(), p.OrganizationID, in.Query, 10)
	if err != nil {
		respond(w, r, err)
		return
	}
	httpx.JSON(w, 200, map[string]any{"items": items, "mode": mode})
}
