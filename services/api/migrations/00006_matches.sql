-- +goose Up
-- Matches become editable records: an optimistic version for the fixture and a separate one for
-- the player sheet, so a coach entering the sheet and another correcting the score do not
-- overwrite each other. Constraints on pre-existing columns are NOT VALID: rows written before
-- this release stay as they are, while every new or updated row is checked.
ALTER TABLE matches ADD COLUMN venue text NOT NULL DEFAULT '';
ALTER TABLE matches ADD COLUMN version integer NOT NULL DEFAULT 1;
ALTER TABLE matches ADD COLUMN stats_version integer NOT NULL DEFAULT 0;
ALTER TABLE matches ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE matches ADD CONSTRAINT matches_venue_check CHECK(venue IN ('','HOME','AWAY','NEUTRAL'));
ALTER TABLE matches ADD CONSTRAINT matches_version_check CHECK(version>0 AND stats_version>=0);
ALTER TABLE matches ADD CONSTRAINT matches_status_check
 CHECK(status IN ('SCHEDULED','COMPLETED','CANCELLED','POSTPONED')) NOT VALID;
ALTER TABLE matches ADD CONSTRAINT matches_type_check
 CHECK(match_type IN ('LEAGUE','CUP','FRIENDLY','TOURNAMENT','INTERNAL')) NOT VALID;
ALTER TABLE matches ADD CONSTRAINT matches_completed_score_check
 CHECK(status<>'COMPLETED' OR (score_for IS NOT NULL AND score_against IS NOT NULL)) NOT VALID;
ALTER TABLE matches ADD CONSTRAINT matches_video_url_check CHECK(video_url='' OR video_url LIKE 'https://%') NOT VALID;
CREATE INDEX matches_team_date_idx ON matches(organization_id,team_id,starts_at DESC);

-- A NULL count means "not recorded"; the conjunction only fails when a recorded value is wrong.
ALTER TABLE player_match_stats ADD CONSTRAINT player_match_stats_counts_check CHECK(
 progressive_passes>=0 AND shots>=0 AND shots_on_target>=0 AND dribbles>=0 AND successful_dribbles>=0
 AND duels>=0 AND duels_won>=0 AND recoveries>=0 AND interceptions>=0 AND tackles>=0 AND turnovers>=0
 AND shots_on_target<=shots AND successful_dribbles<=dribbles AND duels_won<=duels) NOT VALID;

ALTER TABLE match_events ADD COLUMN period text NOT NULL DEFAULT '';
ALTER TABLE match_events ADD COLUMN note text NOT NULL DEFAULT '';
ALTER TABLE match_events ADD COLUMN created_by uuid REFERENCES users(id);
ALTER TABLE match_events ADD COLUMN created_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE match_events ADD CONSTRAINT match_events_period_check
 CHECK(period IN ('','FIRST_HALF','SECOND_HALF','EXTRA_TIME_FIRST','EXTRA_TIME_SECOND'));
ALTER TABLE match_events ADD CONSTRAINT match_events_note_check CHECK(length(note)<=280);
ALTER TABLE match_events ADD CONSTRAINT match_events_minute_check CHECK(minute BETWEEN 0 AND 150) NOT VALID;
ALTER TABLE match_events ADD CONSTRAINT match_events_type_check CHECK(event_type IN (
 'GOAL','GOAL_CONCEDED','SHOT','SHOT_CONCEDED','CHANCE_CREATED','CHANCE_CONCEDED','TURNOVER','RECOVERY',
 'PRESS_WIN','FOUL','FOUL_WON','CARD_YELLOW','CARD_RED','SUBSTITUTION','INJURY','SET_PIECE_FOR',
 'SET_PIECE_AGAINST','NOTE')) NOT VALID;
ALTER TABLE match_events ADD CONSTRAINT match_events_zone_check CHECK(zone IN (
 '','DEF_LEFT','DEF_CENTRE','DEF_RIGHT','MID_LEFT','MID_CENTRE','MID_RIGHT','ATT_LEFT','ATT_CENTRE','ATT_RIGHT')) NOT VALID;
CREATE INDEX match_events_match_idx ON match_events(organization_id,match_id,minute);

-- Categories are validated by the API only: earlier sample data used free-form categories.
ALTER TABLE coach_observations ADD CONSTRAINT coach_observations_severity_check
 CHECK(severity IN ('LOW','NORMAL','HIGH')) NOT VALID;
CREATE INDEX coach_observations_team_idx ON coach_observations(organization_id,team_id,created_at DESC);
CREATE INDEX coach_observations_match_idx ON coach_observations(organization_id,match_id) WHERE match_id IS NOT NULL;

-- AI match reviews are kept apart from coach observations: content is model output that passed
-- validation, inputs records what stored data it was grounded in.
CREATE TABLE match_reviews (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),organization_id uuid NOT NULL,match_id uuid NOT NULL,
 content jsonb NOT NULL CHECK(jsonb_typeof(content)='object'),inputs jsonb NOT NULL DEFAULT '{}',model text NOT NULL,
 created_by uuid NOT NULL REFERENCES users(id),created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(organization_id,id),FOREIGN KEY(organization_id,match_id) REFERENCES matches(organization_id,id)
);
CREATE INDEX match_reviews_match_idx ON match_reviews(organization_id,match_id,created_at DESC);
ALTER TABLE match_reviews ENABLE ROW LEVEL SECURITY;
ALTER TABLE match_reviews FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON match_reviews USING(organization_id=NULLIF(current_setting('app.organization_id',true),'')::uuid)
 WITH CHECK(organization_id=NULLIF(current_setting('app.organization_id',true),'')::uuid);

-- +goose Down
DROP TABLE IF EXISTS match_reviews;
DROP INDEX IF EXISTS coach_observations_match_idx;
DROP INDEX IF EXISTS coach_observations_team_idx;
ALTER TABLE coach_observations DROP CONSTRAINT IF EXISTS coach_observations_severity_check;
DROP INDEX IF EXISTS match_events_match_idx;
ALTER TABLE match_events DROP CONSTRAINT IF EXISTS match_events_zone_check;
ALTER TABLE match_events DROP CONSTRAINT IF EXISTS match_events_type_check;
ALTER TABLE match_events DROP CONSTRAINT IF EXISTS match_events_minute_check;
ALTER TABLE match_events DROP CONSTRAINT IF EXISTS match_events_note_check;
ALTER TABLE match_events DROP CONSTRAINT IF EXISTS match_events_period_check;
ALTER TABLE match_events DROP COLUMN IF EXISTS created_at;
ALTER TABLE match_events DROP COLUMN IF EXISTS created_by;
ALTER TABLE match_events DROP COLUMN IF EXISTS note;
ALTER TABLE match_events DROP COLUMN IF EXISTS period;
ALTER TABLE player_match_stats DROP CONSTRAINT IF EXISTS player_match_stats_counts_check;
DROP INDEX IF EXISTS matches_team_date_idx;
ALTER TABLE matches DROP CONSTRAINT IF EXISTS matches_video_url_check;
ALTER TABLE matches DROP CONSTRAINT IF EXISTS matches_completed_score_check;
ALTER TABLE matches DROP CONSTRAINT IF EXISTS matches_type_check;
ALTER TABLE matches DROP CONSTRAINT IF EXISTS matches_status_check;
ALTER TABLE matches DROP CONSTRAINT IF EXISTS matches_version_check;
ALTER TABLE matches DROP CONSTRAINT IF EXISTS matches_venue_check;
ALTER TABLE matches DROP COLUMN IF EXISTS updated_at;
ALTER TABLE matches DROP COLUMN IF EXISTS stats_version;
ALTER TABLE matches DROP COLUMN IF EXISTS version;
ALTER TABLE matches DROP COLUMN IF EXISTS venue;
