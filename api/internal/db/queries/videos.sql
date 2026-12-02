-- name: CreateVideo :one
INSERT INTO videos (title, source_key, source_url, licence, attribution, visibility, idempotency_key)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetVideo :one
SELECT * FROM videos WHERE id = $1;

-- name: GetVideoByIdempotencyKey :one
SELECT * FROM videos WHERE idempotency_key = $1;

-- name: ListPublicVideos :many
SELECT * FROM videos
WHERE visibility = 'public' AND created_at < $1
ORDER BY created_at DESC
LIMIT $2;
