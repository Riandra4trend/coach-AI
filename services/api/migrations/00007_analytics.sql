-- +goose Up
-- Analytics reads player statistics and attendance by player, each session's feedback by session,
-- and a player's observations by player. The baseline schema only indexes these tables by primary
-- key and (organization_id, id), so every dashboard load would scan them. Matches by team and date
-- and curricula by team are indexed by the matches and curriculum migrations. Indexes only.
CREATE INDEX IF NOT EXISTS analytics_player_match_stats_player_idx ON player_match_stats(organization_id,player_id);
CREATE INDEX IF NOT EXISTS analytics_training_feedback_training_idx ON training_feedback(organization_id,training_id,created_at);
CREATE INDEX IF NOT EXISTS analytics_training_attendance_player_idx ON training_attendance(organization_id,player_id);
CREATE INDEX IF NOT EXISTS analytics_observations_player_idx ON coach_observations(organization_id,player_id,created_at)
 WHERE player_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS analytics_observations_player_idx;
DROP INDEX IF EXISTS analytics_training_attendance_player_idx;
DROP INDEX IF EXISTS analytics_training_feedback_training_idx;
DROP INDEX IF EXISTS analytics_player_match_stats_player_idx;
