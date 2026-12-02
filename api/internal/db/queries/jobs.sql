-- name: CreateJob :one
INSERT INTO jobs (video_id, pipeline, config)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetJob :one
SELECT * FROM jobs WHERE id = $1;

-- name: ListJobSteps :many
SELECT * FROM job_steps WHERE job_id = $1 ORDER BY started_at NULLS LAST;

-- name: UpdateJobState :exec
UPDATE jobs SET state = $2, error = $3, finished_at = $4 WHERE id = $1;

-- name: SimilarChunks :many
SELECT id, video_id, start_s, end_s, text, (embedding <=> $2)::float8 AS distance
FROM transcript_chunks
WHERE video_id = $1 AND embedding IS NOT NULL
ORDER BY embedding <=> $2
LIMIT $3;
