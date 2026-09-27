-- +goose Up
-- Citations point at chunks of a specific document version. Deleting a document, or activating a
-- re-indexed version, removes those chunks; without a delete action the first cited chunk made
-- both operations fail with 23503. Citation lists already hide deleted and inactive versions, so
-- the reference rows go with their chunks.
ALTER TABLE training_source_references DROP CONSTRAINT training_source_references_chunk_id_fkey,
 ADD CONSTRAINT training_source_references_chunk_id_fkey FOREIGN KEY (chunk_id) REFERENCES document_chunks(id) ON DELETE CASCADE;
ALTER TABLE referenced_chunks DROP CONSTRAINT referenced_chunks_chunk_id_fkey,
 ADD CONSTRAINT referenced_chunks_chunk_id_fkey FOREIGN KEY (chunk_id) REFERENCES document_chunks(id) ON DELETE CASCADE;

-- +goose Down
ALTER TABLE training_source_references DROP CONSTRAINT training_source_references_chunk_id_fkey,
 ADD CONSTRAINT training_source_references_chunk_id_fkey FOREIGN KEY (chunk_id) REFERENCES document_chunks(id);
ALTER TABLE referenced_chunks DROP CONSTRAINT referenced_chunks_chunk_id_fkey,
 ADD CONSTRAINT referenced_chunks_chunk_id_fkey FOREIGN KEY (chunk_id) REFERENCES document_chunks(id);
