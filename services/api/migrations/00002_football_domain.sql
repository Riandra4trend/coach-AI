-- +goose Up
CREATE TABLE player_assessments (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,player_id uuid NOT NULL,
 assessed_at timestamptz NOT NULL DEFAULT now(),assessor_id uuid NOT NULL REFERENCES users(id),
 technical jsonb NOT NULL DEFAULT '{}',tactical jsonb NOT NULL DEFAULT '{}',physical jsonb NOT NULL DEFAULT '{}',psychological jsonb NOT NULL DEFAULT '{}',social jsonb NOT NULL DEFAULT '{}',notes text NOT NULL DEFAULT '',
 UNIQUE(organization_id,id),FOREIGN KEY(organization_id,player_id) REFERENCES players(organization_id,id)
);
CREATE INDEX assessments_player_date_idx ON player_assessments(organization_id,player_id,assessed_at);
CREATE TABLE player_development_goals (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,player_id uuid NOT NULL,
 title text NOT NULL,target_date date,status text NOT NULL DEFAULT 'ACTIVE',success_metrics jsonb NOT NULL DEFAULT '[]',created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(organization_id,id),FOREIGN KEY(organization_id,player_id) REFERENCES players(organization_id,id)
);
CREATE TABLE availability (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,player_id uuid NOT NULL,
 starts_at timestamptz NOT NULL,ends_at timestamptz NOT NULL,status text NOT NULL,notes text NOT NULL DEFAULT '',
 CHECK(ends_at>starts_at),UNIQUE(organization_id,id),FOREIGN KEY(organization_id,player_id) REFERENCES players(organization_id,id)
);
CREATE TABLE matches (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,team_id uuid NOT NULL,
 opponent text NOT NULL,competition text NOT NULL DEFAULT '',match_type text NOT NULL DEFAULT 'LEAGUE',starts_at timestamptz NOT NULL,location text NOT NULL DEFAULT '',
 score_for integer CHECK(score_for>=0),score_against integer CHECK(score_against>=0),formation text NOT NULL DEFAULT '',
 possession numeric CHECK(possession BETWEEN 0 AND 100),shots integer CHECK(shots>=0),shots_on_target integer CHECK(shots_on_target>=0),xg numeric CHECK(xg>=0),
 passes integer CHECK(passes>=0),passes_completed integer CHECK(passes_completed>=0),progressive_passes integer CHECK(progressive_passes>=0),final_third_entries integer CHECK(final_third_entries>=0),turnovers integer CHECK(turnovers>=0),recoveries integer CHECK(recoveries>=0),duels_won integer CHECK(duels_won>=0),
 pressing_metrics jsonb NOT NULL DEFAULT '{}',notes text NOT NULL DEFAULT '',video_url text NOT NULL DEFAULT '',status text NOT NULL DEFAULT 'SCHEDULED',created_at timestamptz NOT NULL DEFAULT now(),
 CHECK(shots_on_target<=shots),CHECK(passes_completed<=passes),UNIQUE(organization_id,id),FOREIGN KEY(organization_id,team_id) REFERENCES teams(organization_id,id)
);
CREATE TABLE player_match_stats (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,match_id uuid NOT NULL,player_id uuid NOT NULL,
 started boolean NOT NULL DEFAULT false,minutes integer NOT NULL CHECK(minutes BETWEEN 0 AND 150),
 goals integer NOT NULL DEFAULT 0 CHECK(goals>=0),assists integer NOT NULL DEFAULT 0 CHECK(assists>=0),passes integer CHECK(passes>=0),passes_completed integer CHECK(passes_completed>=0),
 progressive_passes integer,shots integer,shots_on_target integer,dribbles integer,successful_dribbles integer,duels integer,duels_won integer,recoveries integer,interceptions integer,tackles integer,turnovers integer,
 custom_metrics jsonb NOT NULL DEFAULT '{}',UNIQUE(organization_id,id),UNIQUE(organization_id,match_id,player_id),
 FOREIGN KEY(organization_id,match_id) REFERENCES matches(organization_id,id),FOREIGN KEY(organization_id,player_id) REFERENCES players(organization_id,id),CHECK(passes_completed<=passes)
);
CREATE TABLE match_events (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,match_id uuid NOT NULL,player_id uuid,minute integer NOT NULL,event_type text NOT NULL,zone text NOT NULL DEFAULT '',data jsonb NOT NULL DEFAULT '{}',
 UNIQUE(organization_id,id),FOREIGN KEY(organization_id,match_id) REFERENCES matches(organization_id,id),FOREIGN KEY(organization_id,player_id) REFERENCES players(organization_id,id)
);
CREATE TABLE coach_observations (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,team_id uuid NOT NULL,player_id uuid,match_id uuid,training_id uuid,
 category text NOT NULL,observation text NOT NULL,severity text NOT NULL DEFAULT 'NORMAL',tags text[] NOT NULL DEFAULT '{}',created_by uuid NOT NULL REFERENCES users(id),created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(organization_id,id),FOREIGN KEY(organization_id,team_id) REFERENCES teams(organization_id,id),FOREIGN KEY(organization_id,player_id) REFERENCES players(organization_id,id),FOREIGN KEY(organization_id,match_id) REFERENCES matches(organization_id,id),FOREIGN KEY(organization_id,training_id) REFERENCES training_sessions(organization_id,id)
);
CREATE TABLE curricula (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,team_id uuid NOT NULL,title text NOT NULL,description text NOT NULL DEFAULT '',
 start_date date NOT NULL,end_date date NOT NULL,status text NOT NULL DEFAULT 'DRAFT',development_objectives jsonb NOT NULL DEFAULT '[]',created_at timestamptz NOT NULL DEFAULT now(),
 CHECK(end_date>=start_date),UNIQUE(organization_id,id),FOREIGN KEY(organization_id,team_id) REFERENCES teams(organization_id,id)
);
CREATE TABLE curriculum_blocks (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,curriculum_id uuid NOT NULL,sequence integer NOT NULL,title text NOT NULL,start_date date NOT NULL,end_date date NOT NULL,
 technical_focus text NOT NULL DEFAULT '',tactical_focus text NOT NULL DEFAULT '',physical_focus text NOT NULL DEFAULT '',psychological_focus text NOT NULL DEFAULT '',social_focus text NOT NULL DEFAULT '',
 CHECK(end_date>=start_date),UNIQUE(organization_id,id),UNIQUE(organization_id,curriculum_id,sequence),FOREIGN KEY(organization_id,curriculum_id) REFERENCES curricula(organization_id,id)
);
CREATE TABLE curriculum_session_templates (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,block_id uuid NOT NULL,training_id uuid NOT NULL,
 UNIQUE(organization_id,id),FOREIGN KEY(organization_id,block_id) REFERENCES curriculum_blocks(organization_id,id),FOREIGN KEY(organization_id,training_id) REFERENCES training_sessions(organization_id,id)
);
CREATE TABLE training_attendance (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,training_id uuid NOT NULL,player_id uuid NOT NULL,
 status text NOT NULL CHECK(status IN ('PRESENT','ABSENT','EXCUSED','LATE')),notes text NOT NULL DEFAULT '',UNIQUE(organization_id,id),UNIQUE(organization_id,training_id,player_id),
 FOREIGN KEY(organization_id,training_id) REFERENCES training_sessions(organization_id,id),FOREIGN KEY(organization_id,player_id) REFERENCES players(organization_id,id)
);
CREATE TABLE training_source_references (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,training_id uuid NOT NULL,chunk_id uuid NOT NULL REFERENCES document_chunks(id),
 UNIQUE(organization_id,id),FOREIGN KEY(organization_id,training_id) REFERENCES training_sessions(organization_id,id)
);
CREATE TABLE action_approvals (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,actor_id uuid NOT NULL REFERENCES users(id),
 tool text NOT NULL,arguments jsonb NOT NULL,arguments_hash text NOT NULL,resource_id uuid,resource_version integer,expires_at timestamptz NOT NULL,consumed_at timestamptz,idempotency_key text NOT NULL,
 UNIQUE(organization_id,id),UNIQUE(organization_id,idempotency_key),FOREIGN KEY(organization_id) REFERENCES organizations(id)
);
CREATE TABLE tool_calls (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,conversation_id uuid NOT NULL,actor_id uuid NOT NULL REFERENCES users(id),name text NOT NULL,category text NOT NULL CHECK(category IN ('READ','DRAFT','WRITE')),
 arguments jsonb NOT NULL,result jsonb NOT NULL DEFAULT '{}',status text NOT NULL,created_at timestamptz NOT NULL DEFAULT now(),UNIQUE(organization_id,id),FOREIGN KEY(organization_id,conversation_id) REFERENCES conversations(organization_id,id)
);
CREATE TABLE knowledge_collections (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid REFERENCES organizations(id),name text NOT NULL,index_version text NOT NULL,embedding_model text NOT NULL,embedding_dimensions integer NOT NULL,preprocessing_version text NOT NULL,created_at timestamptz NOT NULL DEFAULT now(),UNIQUE(organization_id,id),UNIQUE NULLS NOT DISTINCT(organization_id,index_version)
);
CREATE TABLE resource_bookings (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,event_id uuid NOT NULL,equipment_id uuid NOT NULL,quantity integer NOT NULL CHECK(quantity>0),
 UNIQUE(organization_id,id),FOREIGN KEY(organization_id,event_id) REFERENCES calendar_events(organization_id,id),FOREIGN KEY(organization_id,equipment_id) REFERENCES equipment_inventory(organization_id,id)
);
CREATE TABLE calendar_recurrence_exceptions (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,event_id uuid NOT NULL,original_start timestamptz NOT NULL,replacement_event_id uuid,cancelled boolean NOT NULL DEFAULT false,
 UNIQUE(organization_id,id),UNIQUE(organization_id,event_id,original_start),FOREIGN KEY(organization_id,event_id) REFERENCES calendar_events(organization_id,id),FOREIGN KEY(organization_id,replacement_event_id) REFERENCES calendar_events(organization_id,id)
);
CREATE TABLE event_participants (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,event_id uuid NOT NULL,player_id uuid,user_id uuid REFERENCES users(id),
 CHECK(player_id IS NOT NULL OR user_id IS NOT NULL),UNIQUE(organization_id,id),FOREIGN KEY(organization_id,event_id) REFERENCES calendar_events(organization_id,id),FOREIGN KEY(organization_id,player_id) REFERENCES players(organization_id,id)
);
CREATE TABLE referenced_entities (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,message_id uuid NOT NULL,entity_type text NOT NULL,entity_id uuid NOT NULL,
 UNIQUE(organization_id,id),FOREIGN KEY(organization_id,message_id) REFERENCES messages(organization_id,id)
);
CREATE TABLE referenced_chunks (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,message_id uuid NOT NULL,chunk_id uuid NOT NULL REFERENCES document_chunks(id),
 UNIQUE(organization_id,id),FOREIGN KEY(organization_id,message_id) REFERENCES messages(organization_id,id)
);
CREATE TABLE sync_cursors (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,connection_id uuid NOT NULL,sync_token text NOT NULL DEFAULT '',updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(organization_id,id),UNIQUE(organization_id,connection_id),FOREIGN KEY(organization_id,connection_id) REFERENCES oauth_connections(organization_id,id)
);
CREATE TABLE outbox_events (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL REFERENCES organizations(id),event_type text NOT NULL,resource_id uuid NOT NULL,payload jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),processed_at timestamptz,UNIQUE(organization_id,id)
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
 FOREACH t IN ARRAY ARRAY['player_assessments','player_development_goals','availability','matches','player_match_stats','match_events','coach_observations','curricula','curriculum_blocks','curriculum_session_templates','training_attendance','training_source_references','action_approvals','tool_calls','resource_bookings','calendar_recurrence_exceptions','event_participants','referenced_entities','referenced_chunks','sync_cursors','outbox_events'] LOOP
  EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t);
  EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
  EXECUTE format('CREATE POLICY tenant_isolation ON %I USING(organization_id=NULLIF(current_setting(''app.organization_id'',true),'''')::uuid) WITH CHECK(organization_id=NULLIF(current_setting(''app.organization_id'',true),'''')::uuid)',t);
 END LOOP;
END $$;
-- +goose StatementEnd
ALTER TABLE knowledge_collections ENABLE ROW LEVEL SECURITY;
ALTER TABLE knowledge_collections FORCE ROW LEVEL SECURITY;
CREATE POLICY collection_read ON knowledge_collections FOR SELECT USING(organization_id IS NULL OR organization_id=NULLIF(current_setting('app.organization_id',true),'')::uuid);
CREATE POLICY collection_write ON knowledge_collections FOR ALL USING(organization_id=NULLIF(current_setting('app.organization_id',true),'')::uuid) WITH CHECK(organization_id=NULLIF(current_setting('app.organization_id',true),'')::uuid);

-- +goose Down
DO $$ BEGIN RAISE EXCEPTION 'Historical football records require an approved backup restore'; END $$;
