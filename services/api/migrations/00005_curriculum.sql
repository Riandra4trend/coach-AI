-- +goose Up
-- Curricula gain a lifecycle (DRAFT -> ACTIVE -> COMPLETED/ARCHIVED), an origin, optimistic
-- versioning and the coach's approval record. Existing rows keep working: every new column has
-- a default, and checks that older rows might not satisfy are added NOT VALID.
ALTER TABLE curricula
 ADD COLUMN origin text NOT NULL DEFAULT 'COACH_CREATED',
 ADD COLUMN version integer NOT NULL DEFAULT 1,
 ADD COLUMN focus text NOT NULL DEFAULT '',
 ADD COLUMN rationale text NOT NULL DEFAULT '',
 ADD COLUMN notes text NOT NULL DEFAULT '',
 ADD COLUMN sessions_per_week integer NOT NULL DEFAULT 2,
 ADD COLUMN created_by uuid REFERENCES users(id),
 ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now(),
 ADD COLUMN approved_by uuid REFERENCES users(id),
 ADD COLUMN approved_at timestamptz,
 ADD COLUMN approved_version integer;
ALTER TABLE curricula ADD CONSTRAINT curricula_origin_check CHECK(origin IN ('AI_GENERATED','COACH_CREATED'));
ALTER TABLE curricula ADD CONSTRAINT curricula_version_check CHECK(version>0);
ALTER TABLE curricula ADD CONSTRAINT curricula_sessions_per_week_check CHECK(sessions_per_week BETWEEN 1 AND 7);
ALTER TABLE curricula ADD CONSTRAINT curricula_status_check CHECK(status IN ('DRAFT','ACTIVE','COMPLETED','ARCHIVED')) NOT VALID;
ALTER TABLE curricula ADD CONSTRAINT curricula_title_check CHECK(length(title) BETWEEN 1 AND 200) NOT VALID;
-- One approved plan per team at a time: two ACTIVE curricula with overlapping dates would give
-- the coach and the assistant contradictory answers about what the team is working on.
ALTER TABLE curricula ADD CONSTRAINT curricula_active_overlap EXCLUDE USING gist(
 organization_id WITH =, team_id WITH =, daterange(start_date,end_date,'[]') WITH &&) WHERE(status='ACTIVE');
CREATE INDEX curricula_team_idx ON curricula(organization_id,team_id,start_date DESC);

ALTER TABLE curriculum_blocks
 ADD COLUMN session_outlines jsonb NOT NULL DEFAULT '[]',
 ADD COLUMN assessment text NOT NULL DEFAULT '',
 ADD COLUMN success_indicators jsonb NOT NULL DEFAULT '[]';
ALTER TABLE curriculum_blocks ADD CONSTRAINT curriculum_blocks_outlines_check CHECK(jsonb_typeof(session_outlines)='array');
ALTER TABLE curriculum_blocks ADD CONSTRAINT curriculum_blocks_indicators_check CHECK(jsonb_typeof(success_indicators)='array');
ALTER TABLE curriculum_blocks ADD CONSTRAINT curriculum_blocks_sequence_check CHECK(sequence>0) NOT VALID;

-- A training session is one occurrence on the calendar, so it belongs to at most one block.
ALTER TABLE curriculum_session_templates
 ADD COLUMN outline_index integer,
 ADD COLUMN created_by uuid REFERENCES users(id),
 ADD COLUMN created_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE curriculum_session_templates ADD CONSTRAINT curriculum_session_outline_check CHECK(outline_index IS NULL OR outline_index>=0);
CREATE UNIQUE INDEX curriculum_session_training_unique ON curriculum_session_templates(organization_id,training_id);
CREATE INDEX curriculum_session_block_idx ON curriculum_session_templates(organization_id,block_id);

-- Knowledge a generated curriculum was grounded in. A chunk removed by re-indexing or document
-- deletion takes its reference with it, so a curriculum never cites text that no longer exists.
CREATE TABLE curriculum_source_references (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,curriculum_id uuid NOT NULL,
 chunk_id uuid NOT NULL REFERENCES document_chunks(id) ON DELETE CASCADE,created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(organization_id,id),UNIQUE(organization_id,curriculum_id,chunk_id),
 FOREIGN KEY(organization_id,curriculum_id) REFERENCES curricula(organization_id,id)
);
ALTER TABLE curriculum_source_references ENABLE ROW LEVEL SECURITY;
ALTER TABLE curriculum_source_references FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON curriculum_source_references USING(organization_id=NULLIF(current_setting('app.organization_id',true),'')::uuid) WITH CHECK(organization_id=NULLIF(current_setting('app.organization_id',true),'')::uuid);
GRANT SELECT,INSERT,UPDATE,DELETE ON curriculum_source_references TO coach_app;

-- +goose Down
DROP TABLE IF EXISTS curriculum_source_references;
DROP INDEX IF EXISTS curriculum_session_block_idx;
DROP INDEX IF EXISTS curriculum_session_training_unique;
ALTER TABLE curriculum_session_templates DROP CONSTRAINT IF EXISTS curriculum_session_outline_check;
ALTER TABLE curriculum_session_templates DROP COLUMN IF EXISTS created_at, DROP COLUMN IF EXISTS created_by, DROP COLUMN IF EXISTS outline_index;
ALTER TABLE curriculum_blocks DROP CONSTRAINT IF EXISTS curriculum_blocks_sequence_check;
ALTER TABLE curriculum_blocks DROP CONSTRAINT IF EXISTS curriculum_blocks_indicators_check;
ALTER TABLE curriculum_blocks DROP CONSTRAINT IF EXISTS curriculum_blocks_outlines_check;
ALTER TABLE curriculum_blocks DROP COLUMN IF EXISTS success_indicators, DROP COLUMN IF EXISTS assessment, DROP COLUMN IF EXISTS session_outlines;
DROP INDEX IF EXISTS curricula_team_idx;
ALTER TABLE curricula DROP CONSTRAINT IF EXISTS curricula_active_overlap;
ALTER TABLE curricula DROP CONSTRAINT IF EXISTS curricula_title_check;
ALTER TABLE curricula DROP CONSTRAINT IF EXISTS curricula_status_check;
ALTER TABLE curricula DROP CONSTRAINT IF EXISTS curricula_sessions_per_week_check;
ALTER TABLE curricula DROP CONSTRAINT IF EXISTS curricula_version_check;
ALTER TABLE curricula DROP CONSTRAINT IF EXISTS curricula_origin_check;
ALTER TABLE curricula DROP COLUMN IF EXISTS approved_version, DROP COLUMN IF EXISTS approved_at, DROP COLUMN IF EXISTS approved_by,
 DROP COLUMN IF EXISTS updated_at, DROP COLUMN IF EXISTS created_by, DROP COLUMN IF EXISTS sessions_per_week,
 DROP COLUMN IF EXISTS notes, DROP COLUMN IF EXISTS rationale, DROP COLUMN IF EXISTS focus,
 DROP COLUMN IF EXISTS version, DROP COLUMN IF EXISTS origin;
