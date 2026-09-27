-- +goose Up
-- Global coaching knowledge is readable by every organization but writable only by a
-- platform administration path the HTTP handlers never take. The flag is transaction-local
-- and can only be set by trusted backend code, not by a request parameter or a model.
-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
 FOREACH t IN ARRAY ARRAY['knowledge_documents','document_versions','document_chunks','knowledge_collections'] LOOP
  EXECUTE format('CREATE POLICY platform_admin ON %I FOR ALL USING(current_setting(''app.platform_admin'',true)=''true'') WITH CHECK(current_setting(''app.platform_admin'',true)=''true'')',t);
 END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP POLICY IF EXISTS platform_admin ON knowledge_collections;
DROP POLICY IF EXISTS platform_admin ON document_chunks;
DROP POLICY IF EXISTS platform_admin ON document_versions;
DROP POLICY IF EXISTS platform_admin ON knowledge_documents;
