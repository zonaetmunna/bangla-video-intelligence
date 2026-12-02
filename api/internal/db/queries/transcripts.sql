-- name: LockVideo :one
SELECT id FROM videos WHERE id = $1 FOR UPDATE;

-- name: NextTranscriptVersion :one
SELECT (COALESCE(MAX(version), 0) + 1)::int AS next
FROM transcripts WHERE video_id = $1 AND language = $2;

-- name: ClearCurrentTranscript :exec
UPDATE transcripts SET is_current = false WHERE video_id = $1 AND language = $2 AND is_current;

-- name: InsertTranscript :one
INSERT INTO transcripts (video_id, version, language, asr_model, source, is_current, duration_s)
VALUES ($1, $2, $3, $4, $5, true, $6)
RETURNING *;

-- name: InsertSegment :exec
INSERT INTO segments (transcript_id, idx, start_s, end_s, text, text_norm, lang, confidence, words, avg_logprob)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: CurrentTranscript :one
SELECT * FROM transcripts WHERE video_id = $1 AND language = $2 AND is_current;

-- name: ListSegments :many
SELECT idx, start_s, end_s, text, text_norm, lang, confidence, words, avg_logprob
FROM segments WHERE transcript_id = $1 ORDER BY idx;

-- name: SetTranscriptVTT :exec
UPDATE transcripts SET vtt_key = $2 WHERE id = $1;

-- name: DeleteChunks :exec
DELETE FROM transcript_chunks WHERE transcript_id = $1;

-- name: InsertChunk :exec
INSERT INTO transcript_chunks
  (transcript_id, video_id, chunk_idx, start_s, end_s, text, text_norm, lang,
   seg_start_idx, seg_end_idx, embedding, embed_model, embed_dim)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13);

-- name: ListChunks :many
SELECT chunk_idx, start_s, end_s, text, text_norm, lang, seg_start_idx, seg_end_idx,
       embedding, embed_model, embed_dim
FROM transcript_chunks WHERE transcript_id = $1 ORDER BY chunk_idx;
