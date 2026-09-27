-- +goose Up
-- The keyword half of retrieval indexed only the unstemmed 'simple' configuration, so an English
-- query like "scanning" never matched a document that says "scan". Indexing the English stems and
-- the raw tokens together keeps English recall high while leaving Indonesian terms, which have no
-- PostgreSQL configuration, searchable as written.
DROP INDEX IF EXISTS chunks_search_idx;
ALTER TABLE document_chunks DROP COLUMN search_vector;
ALTER TABLE document_chunks ADD COLUMN search_vector tsvector
 GENERATED ALWAYS AS (to_tsvector('english', chunk_text) || to_tsvector('simple', chunk_text)) STORED;
CREATE INDEX chunks_search_idx ON document_chunks USING gin(search_vector);

-- +goose Down
DROP INDEX IF EXISTS chunks_search_idx;
ALTER TABLE document_chunks DROP COLUMN search_vector;
ALTER TABLE document_chunks ADD COLUMN search_vector tsvector
 GENERATED ALWAYS AS (to_tsvector('simple', chunk_text)) STORED;
CREATE INDEX chunks_search_idx ON document_chunks USING gin(search_vector);
