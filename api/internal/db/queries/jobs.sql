-- name: CreateJob :one
INSERT INTO jobs (video_id, pipeline, config)
VALUES ($1, $2, $3)
RETURNING *;

-- name: CreateJobStep :exec
INSERT INTO job_steps (job_id, step, step_key, seq) VALUES ($1, $2, '', $3);

-- name: GetJob :one
SELECT * FROM jobs WHERE id = $1;

-- name: ListJobSteps :many
SELECT * FROM job_steps WHERE job_id = $1 ORDER BY seq;

-- name: ActiveJobForVideo :one
SELECT * FROM jobs
WHERE video_id = $1 AND state IN ('queued', 'running', 'retry_scheduled')
ORDER BY created_at DESC LIMIT 1;

-- name: SetJobState :execrows
-- Compare-and-set: only changes the row if it is still in from_state.
UPDATE jobs
SET state = sqlc.arg(to_state), error = sqlc.narg(error), finished_at = sqlc.narg(finished_at)
WHERE id = sqlc.arg(id) AND state = sqlc.arg(from_state);

-- name: SetJobStep :execrows
-- Compare-and-set on the step state.
UPDATE job_steps
SET state = sqlc.arg(to_state),
    step_key = sqlc.arg(step_key),
    attempts = sqlc.arg(attempts),
    started_at = sqlc.narg(started_at),
    finished_at = sqlc.narg(finished_at),
    error = sqlc.narg(error)
WHERE job_id = sqlc.arg(job_id) AND step = sqlc.arg(step) AND state = sqlc.arg(from_state);

-- name: GetArtifact :one
SELECT * FROM artifacts WHERE step_key = $1;

-- name: PutArtifact :exec
INSERT INTO artifacts (step_key, object_key, bytes, meta)
VALUES ($1, $2, $3, $4)
ON CONFLICT (step_key) DO NOTHING;

-- name: InsertCost :exec
INSERT INTO cost_ledger (job_id, kind, provider, quantity, usd) VALUES ($1, $2, $3, $4, 0);
