-- name: CreateVideo :one
INSERT INTO videos (title, source_key, source_url, licence, attribution, visibility, idempotency_key)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetVideo :one
SELECT * FROM videos WHERE id = $1;

-- name: GetVideoByIdempotencyKey :one
SELECT * FROM videos WHERE idempotency_key = $1;

-- name: ListVideos :many
-- Cursor pagination on created_at. Only public videos unless include_all is true (admin).
SELECT * FROM videos
WHERE created_at < sqlc.arg(before)
  AND (sqlc.arg(include_all)::boolean OR visibility = 'public')
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(lim);

-- name: SetVideoSource :exec
UPDATE videos SET source_sha256 = $2, source_key = $3, duration_s = $4 WHERE id = $1;

-- name: SetVideoStatus :exec
UPDATE videos SET status = $2 WHERE id = $1;

-- name: SetVideoManifest :exec
UPDATE videos SET manifest_key = $2 WHERE id = $1;

-- name: SubtitleLangs :many
SELECT language FROM transcripts
WHERE video_id = $1 AND is_current AND vtt_key IS NOT NULL
ORDER BY language;

-- name: LatestJobID :one
SELECT id FROM jobs WHERE video_id = $1 ORDER BY created_at DESC LIMIT 1;
