-- name: GetTeam :one
SELECT * FROM teams WHERE organization_id = $1 AND id = $2;

-- name: ListTeams :many
SELECT * FROM teams WHERE organization_id = $1 ORDER BY name,id LIMIT $2 OFFSET $3;

-- name: GetPlayer :one
SELECT * FROM players WHERE organization_id = $1 AND id = $2;

-- name: ListPlayers :many
SELECT * FROM players WHERE organization_id = $1 AND team_id = $2 ORDER BY first_name,last_name,id LIMIT $3 OFFSET $4;

-- name: GetTraining :one
SELECT * FROM training_sessions WHERE organization_id = $1 AND id = $2;

-- name: ListTraining :many
SELECT * FROM training_sessions WHERE organization_id = $1 AND team_id = $2 ORDER BY created_at DESC,id LIMIT $3 OFFSET $4;

-- name: GetMembership :one
SELECT * FROM memberships WHERE organization_id = $1 AND user_id = $2;

-- name: GetActiveChunks :many
SELECT c.id,c.document_id,c.title,c.section,c.page,c.chunk_text,c.chunk_index
FROM document_chunks c JOIN knowledge_documents d ON d.id=c.document_id
WHERE (c.organization_id = $1 OR c.organization_id IS NULL)
  AND d.deleted_at IS NULL AND c.version=d.active_version AND c.index_version=$2
  AND c.id=ANY($3::uuid[]) LIMIT 20;

-- name: SearchKnowledge :many
-- English stems and raw tokens are searched together so English and Indonesian queries both match.
-- Terms are combined with OR and ranked, so a natural-language question still surfaces its best
-- passages instead of returning nothing when one word is absent.
SELECT c.id,c.document_id,c.title,c.section,c.page,c.chunk_text,
 ts_rank_cd(c.search_vector,
  replace(websearch_to_tsquery('english',sqlc.arg(query)::text)::text,'&','|')::tsquery ||
  replace(websearch_to_tsquery('simple',sqlc.arg(query)::text)::text,'&','|')::tsquery)::float8 AS score
FROM document_chunks c JOIN knowledge_documents d ON d.id=c.document_id
WHERE (c.organization_id=sqlc.arg(organization_id)::uuid OR c.organization_id IS NULL)
 AND d.deleted_at IS NULL AND c.version=d.active_version AND c.index_version=sqlc.arg(index_version)
 AND c.search_vector @@ (
  replace(websearch_to_tsquery('english',sqlc.arg(query)::text)::text,'&','|')::tsquery ||
  replace(websearch_to_tsquery('simple',sqlc.arg(query)::text)::text,'&','|')::tsquery)
ORDER BY score DESC,c.id LIMIT 20;

-- name: CreateAudit :exec
INSERT INTO audit_logs(organization_id,actor_id,action,resource_type,resource_id,metadata)
VALUES($1,$2,$3,$4,$5,$6);
