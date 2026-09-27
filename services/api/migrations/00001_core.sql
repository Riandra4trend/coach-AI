-- +goose Up
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE users (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), google_subject text UNIQUE,
 email text NOT NULL, name text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX users_email_idx ON users(lower(email));
CREATE TABLE sessions (
 token_hash text PRIMARY KEY, user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 csrf_token text NOT NULL, expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_expiry_idx ON sessions(expires_at);
CREATE TABLE organizations (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), name text NOT NULL CHECK(length(name) BETWEEN 1 AND 160),
 timezone text NOT NULL DEFAULT 'Asia/Jakarta', created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE oauth_states (
 state_hash text PRIMARY KEY, nonce text NOT NULL, verifier text NOT NULL,
 user_id uuid REFERENCES users(id) ON DELETE CASCADE, organization_id uuid REFERENCES organizations(id) ON DELETE CASCADE,
 purpose text NOT NULL, expires_at timestamptz NOT NULL
);
CREATE TABLE memberships (
 organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
 user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 role text NOT NULL CHECK(role IN ('OWNER','ACADEMY_ADMIN','TECHNICAL_DIRECTOR','HEAD_COACH','ASSISTANT_COACH','ANALYST','STRENGTH_COACH','TEAM_MANAGER','PLAYER','PARENT')),
 permissions text[] NOT NULL DEFAULT '{}', PRIMARY KEY(organization_id,user_id)
);
CREATE TABLE academies (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL REFERENCES organizations(id),
 name text NOT NULL, location text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(organization_id,id)
);
CREATE TABLE teams (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL REFERENCES organizations(id),
 academy_id uuid, name text NOT NULL CHECK(length(name) BETWEEN 1 AND 160), age_group text NOT NULL,
 level text NOT NULL DEFAULT '', season text NOT NULL DEFAULT '', formation text NOT NULL DEFAULT '',
 philosophy text NOT NULL DEFAULT '', training_days text[] NOT NULL DEFAULT '{}',
 duration_minutes integer NOT NULL DEFAULT 75 CHECK(duration_minutes BETWEEN 1 AND 300), data jsonb NOT NULL DEFAULT '{}',
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(organization_id,id), FOREIGN KEY(organization_id,academy_id) REFERENCES academies(organization_id,id)
);
CREATE TABLE team_assignments (
 organization_id uuid NOT NULL, user_id uuid NOT NULL, team_id uuid NOT NULL,
 PRIMARY KEY(organization_id,user_id,team_id),
 FOREIGN KEY(organization_id,user_id) REFERENCES memberships(organization_id,user_id) ON DELETE CASCADE,
 FOREIGN KEY(organization_id,team_id) REFERENCES teams(organization_id,id) ON DELETE CASCADE
);
CREATE TABLE players (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL, team_id uuid NOT NULL,
 first_name text NOT NULL CHECK(length(first_name) BETWEEN 1 AND 100), last_name text NOT NULL DEFAULT '',
 date_of_birth date, position text NOT NULL DEFAULT '', dominant_foot text NOT NULL DEFAULT 'RIGHT' CHECK(dominant_foot IN ('LEFT','RIGHT','BOTH')),
 shirt_number integer CHECK(shirt_number BETWEEN 0 AND 999), status text NOT NULL DEFAULT 'AVAILABLE' CHECK(status IN ('AVAILABLE','INJURED','UNAVAILABLE','REHABILITATION','INACTIVE')),
 notes text NOT NULL DEFAULT '', data jsonb NOT NULL DEFAULT '{}', created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(organization_id,id), FOREIGN KEY(organization_id,team_id) REFERENCES teams(organization_id,id)
);
CREATE INDEX players_team_idx ON players(organization_id,team_id);
CREATE TABLE player_user_links (
 organization_id uuid NOT NULL, user_id uuid NOT NULL, player_id uuid NOT NULL,
 PRIMARY KEY(organization_id,user_id,player_id), FOREIGN KEY(organization_id,user_id) REFERENCES memberships(organization_id,user_id) ON DELETE CASCADE,
 FOREIGN KEY(organization_id,player_id) REFERENCES players(organization_id,id) ON DELETE CASCADE
);
CREATE TABLE parent_player_links (LIKE player_user_links INCLUDING ALL);
ALTER TABLE parent_player_links ADD FOREIGN KEY(organization_id,user_id) REFERENCES memberships(organization_id,user_id) ON DELETE CASCADE;
ALTER TABLE parent_player_links ADD FOREIGN KEY(organization_id,player_id) REFERENCES players(organization_id,id) ON DELETE CASCADE;

CREATE TABLE training_sessions (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL, team_id uuid NOT NULL,
 title text NOT NULL CHECK(length(title) BETWEEN 1 AND 200), primary_objective text NOT NULL,
 duration_minutes integer NOT NULL CHECK(duration_minutes BETWEEN 1 AND 300),
 training_load text NOT NULL CHECK(training_load IN ('LOW','MEDIUM','HIGH','RECOVERY')),
 player_count integer NOT NULL CHECK(player_count BETWEEN 1 AND 100),
 origin text NOT NULL CHECK(origin IN ('AI_GENERATED','COACH_CREATED')),
 status text NOT NULL DEFAULT 'DRAFT' CHECK(status IN ('DRAFT','APPROVED','SCHEDULED','COMPLETED','CANCELLED','ARCHIVED')),
 plan jsonb NOT NULL, version integer NOT NULL DEFAULT 1 CHECK(version>0),
 created_by uuid NOT NULL REFERENCES users(id), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(organization_id,id), FOREIGN KEY(organization_id,team_id) REFERENCES teams(organization_id,id)
);
CREATE INDEX training_team_idx ON training_sessions(organization_id,team_id,created_at DESC);
CREATE TABLE training_feedback (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL, training_id uuid NOT NULL,
 attendance integer NOT NULL CHECK(attendance BETWEEN 0 AND 100), actual_duration integer NOT NULL CHECK(actual_duration BETWEEN 1 AND 600),
 rpe integer NOT NULL CHECK(rpe BETWEEN 1 AND 10), objective_achieved boolean NOT NULL,
 notes text NOT NULL DEFAULT '', created_by uuid NOT NULL REFERENCES users(id), created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(organization_id,id), FOREIGN KEY(organization_id,training_id) REFERENCES training_sessions(organization_id,id)
);
CREATE TABLE facilities (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL REFERENCES organizations(id),
 name text NOT NULL, location text NOT NULL DEFAULT '', capacity integer NOT NULL DEFAULT 1 CHECK(capacity>0), UNIQUE(organization_id,id)
);
CREATE TABLE equipment_inventory (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL REFERENCES organizations(id),
 name text NOT NULL, quantity integer NOT NULL CHECK(quantity>=0), condition text NOT NULL DEFAULT 'GOOD', location text NOT NULL DEFAULT '', UNIQUE(organization_id,id)
);
CREATE TABLE calendar_events (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL, team_id uuid NOT NULL,
 training_id uuid, facility_id uuid, title text NOT NULL CHECK(length(title) BETWEEN 1 AND 200),
 event_type text NOT NULL CHECK(event_type IN ('TRAINING','MATCH','FRIENDLY','TOURNAMENT','RECOVERY','VIDEO_SESSION','ASSESSMENT','TEAM_MEETING','INDIVIDUAL_SESSION')),
 starts_at timestamptz NOT NULL, ends_at timestamptz NOT NULL, timezone text NOT NULL,
 location text NOT NULL DEFAULT '', description text NOT NULL DEFAULT '', status text NOT NULL DEFAULT 'CONFIRMED' CHECK(status IN ('CONFIRMED','CANCELLED')),
 version integer NOT NULL DEFAULT 1 CHECK(version>0), recurrence_rule text NOT NULL DEFAULT '',
 created_by uuid NOT NULL REFERENCES users(id), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK(ends_at>starts_at), UNIQUE(organization_id,id),
 FOREIGN KEY(organization_id,team_id) REFERENCES teams(organization_id,id),
 FOREIGN KEY(organization_id,training_id) REFERENCES training_sessions(organization_id,id),
 FOREIGN KEY(organization_id,facility_id) REFERENCES facilities(organization_id,id),
 EXCLUDE USING gist(organization_id WITH =,team_id WITH =,tstzrange(starts_at,ends_at,'[)') WITH &&) WHERE(status<>'CANCELLED'),
 EXCLUDE USING gist(organization_id WITH =,facility_id WITH =,tstzrange(starts_at,ends_at,'[)') WITH &&) WHERE(status<>'CANCELLED' AND facility_id IS NOT NULL)
);
CREATE UNIQUE INDEX calendar_training_unique ON calendar_events(organization_id,training_id) WHERE training_id IS NOT NULL AND status<>'CANCELLED';
CREATE INDEX calendar_range_idx ON calendar_events(organization_id,starts_at);

CREATE TABLE knowledge_documents (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid REFERENCES organizations(id),
 title text NOT NULL, filename text NOT NULL, content_type text NOT NULL, object_key text NOT NULL,
 source text NOT NULL DEFAULT '', author text NOT NULL DEFAULT '', publication_year integer,
 status text NOT NULL DEFAULT 'QUEUED', error text NOT NULL DEFAULT '', chunk_count integer NOT NULL DEFAULT 0,
 active_version integer NOT NULL DEFAULT 0, index_version text NOT NULL DEFAULT '',
 created_by uuid NOT NULL REFERENCES users(id), created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), deleted_at timestamptz,
 UNIQUE(organization_id,id)
);
CREATE TABLE document_versions (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid REFERENCES organizations(id), document_id uuid NOT NULL REFERENCES knowledge_documents(id) ON DELETE CASCADE,
 version integer NOT NULL CHECK(version>0), status text NOT NULL DEFAULT 'QUEUED', index_version text NOT NULL,
 error text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(document_id,version), UNIQUE(organization_id,id),
 FOREIGN KEY(organization_id,document_id) REFERENCES knowledge_documents(organization_id,id) ON DELETE CASCADE
);
CREATE TABLE document_chunks (
 id uuid PRIMARY KEY, organization_id uuid REFERENCES organizations(id), document_id uuid NOT NULL REFERENCES knowledge_documents(id) ON DELETE CASCADE,
 version integer NOT NULL, chunk_index integer NOT NULL CHECK(chunk_index>=0), title text NOT NULL,
 section text NOT NULL DEFAULT '', page integer NOT NULL DEFAULT 1, chunk_text text NOT NULL,
 embedding_model text NOT NULL, embedding_dimensions integer NOT NULL CHECK(embedding_dimensions>0), index_version text NOT NULL,
 metadata jsonb NOT NULL DEFAULT '{}', search_vector tsvector GENERATED ALWAYS AS(to_tsvector('simple',chunk_text)) STORED,
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(document_id,version,chunk_index), UNIQUE(organization_id,id),
 FOREIGN KEY(organization_id,document_id) REFERENCES knowledge_documents(organization_id,id) ON DELETE CASCADE
);
CREATE INDEX chunks_search_idx ON document_chunks USING gin(search_vector);
CREATE INDEX chunks_document_idx ON document_chunks(document_id,version);
CREATE TABLE conversations (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL, team_id uuid NOT NULL,
 title text NOT NULL, created_by uuid NOT NULL REFERENCES users(id), created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(organization_id,id), FOREIGN KEY(organization_id,team_id) REFERENCES teams(organization_id,id)
);
CREATE TABLE messages (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL, conversation_id uuid NOT NULL,
 role text NOT NULL CHECK(role IN ('user','assistant','tool','system')), content text NOT NULL, metadata jsonb NOT NULL DEFAULT '{}',
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(organization_id,id),
 FOREIGN KEY(organization_id,conversation_id) REFERENCES conversations(organization_id,id) ON DELETE CASCADE
);
CREATE INDEX messages_conversation_idx ON messages(organization_id,conversation_id,created_at);
CREATE TABLE ai_usage (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL REFERENCES organizations(id), user_id uuid NOT NULL REFERENCES users(id),
 model text NOT NULL, input_tokens integer NOT NULL DEFAULT 0, output_tokens integer NOT NULL DEFAULT 0,
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(organization_id,id)
);
CREATE INDEX usage_org_date_idx ON ai_usage(organization_id,created_at);
CREATE TABLE audit_logs (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL REFERENCES organizations(id), actor_id uuid NOT NULL REFERENCES users(id),
 action text NOT NULL, resource_type text NOT NULL, resource_id text NOT NULL, metadata jsonb NOT NULL DEFAULT '{}',
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(organization_id,id)
);
CREATE TABLE oauth_connections (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL REFERENCES organizations(id), user_id uuid NOT NULL REFERENCES users(id),
 provider text NOT NULL DEFAULT 'google_calendar', encrypted_token text NOT NULL, calendar_id text NOT NULL DEFAULT 'primary',
 status text NOT NULL DEFAULT 'CONNECTED', last_synced_at timestamptz, error text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(organization_id,id), UNIQUE(organization_id,user_id,provider)
);
CREATE TABLE calendar_event_mappings (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL, event_id uuid NOT NULL, connection_id uuid NOT NULL,
 google_event_id text NOT NULL, calendar_id text NOT NULL DEFAULT 'primary', synced_version integer NOT NULL DEFAULT 0 CHECK(synced_version>=0), last_synced_at timestamptz,
 UNIQUE(organization_id,id), UNIQUE(organization_id,event_id,connection_id),
 FOREIGN KEY(organization_id,event_id) REFERENCES calendar_events(organization_id,id),
 FOREIGN KEY(organization_id,connection_id) REFERENCES oauth_connections(organization_id,id) ON DELETE CASCADE
);
CREATE TABLE notifications (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), organization_id uuid NOT NULL REFERENCES organizations(id), user_id uuid REFERENCES users(id),
 title text NOT NULL, body text NOT NULL, href text NOT NULL, read_at timestamptz, created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(organization_id,id)
);

-- Membership selection does not trust the requested organization alone.
ALTER TABLE organizations ENABLE ROW LEVEL SECURITY;
ALTER TABLE organizations FORCE ROW LEVEL SECURITY;
CREATE POLICY organization_select ON organizations FOR SELECT USING(
 id=NULLIF(current_setting('app.organization_id',true),'')::uuid OR
 EXISTS(SELECT 1 FROM memberships m WHERE m.organization_id=organizations.id AND m.user_id=NULLIF(current_setting('app.user_id',true),'')::uuid)
);
CREATE POLICY organization_insert ON organizations FOR INSERT WITH CHECK(id=NULLIF(current_setting('app.organization_id',true),'')::uuid);
CREATE POLICY organization_update ON organizations FOR UPDATE USING(id=NULLIF(current_setting('app.organization_id',true),'')::uuid);
ALTER TABLE memberships ENABLE ROW LEVEL SECURITY;
ALTER TABLE memberships FORCE ROW LEVEL SECURITY;
CREATE POLICY membership_select ON memberships FOR SELECT USING(
 organization_id=NULLIF(current_setting('app.organization_id',true),'')::uuid OR user_id=NULLIF(current_setting('app.user_id',true),'')::uuid
);
CREATE POLICY membership_write ON memberships FOR ALL USING(organization_id=NULLIF(current_setting('app.organization_id',true),'')::uuid) WITH CHECK(organization_id=NULLIF(current_setting('app.organization_id',true),'')::uuid);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
 FOREACH t IN ARRAY ARRAY['academies','teams','team_assignments','players','player_user_links','parent_player_links','training_sessions','training_feedback','facilities','equipment_inventory','calendar_events','conversations','messages','ai_usage','audit_logs','oauth_connections','calendar_event_mappings','notifications'] LOOP
  EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t);
  EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
  EXECUTE format('CREATE POLICY tenant_isolation ON %I USING(organization_id=NULLIF(current_setting(''app.organization_id'',true),'''')::uuid) WITH CHECK(organization_id=NULLIF(current_setting(''app.organization_id'',true),'''')::uuid)',t);
 END LOOP;
 FOREACH t IN ARRAY ARRAY['knowledge_documents','document_versions','document_chunks'] LOOP
  EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t);
  EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
  EXECUTE format('CREATE POLICY knowledge_read ON %I FOR SELECT USING(organization_id IS NULL OR organization_id=NULLIF(current_setting(''app.organization_id'',true),'''')::uuid)',t);
  EXECUTE format('CREATE POLICY knowledge_write ON %I FOR ALL USING(organization_id=NULLIF(current_setting(''app.organization_id'',true),'''')::uuid) WITH CHECK(organization_id=NULLIF(current_setting(''app.organization_id'',true),'''')::uuid)',t);
 END LOOP;
END $$;
-- +goose StatementEnd

GRANT USAGE ON SCHEMA public TO coach_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO coach_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO coach_app;
REVOKE UPDATE, DELETE ON audit_logs FROM coach_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT,INSERT,UPDATE,DELETE ON TABLES TO coach_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE,SELECT ON SEQUENCES TO coach_app;

-- +goose Down
-- Deliberately require an explicit backup/restore decision for destructive rollback.
DO $$ BEGIN RAISE EXCEPTION 'Core schema rollback is destructive; restore an approved backup instead'; END $$;
