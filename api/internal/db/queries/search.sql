-- name: SearchSegmentsText :many
-- Full-text (simple config) plus trigram matches on current transcripts. Best first.
SELECT t.video_id, s.idx, s.start_s, s.end_s, s.text,
       (ts_rank_cd(s.tsv, plainto_tsquery('simple', sqlc.arg(q)::text))
        + similarity(s.text_norm, sqlc.arg(q)::text))::float8 AS score
FROM segments s
JOIN transcripts t ON t.id = s.transcript_id
JOIN videos v ON v.id = t.video_id
WHERE t.is_current
  AND (v.visibility = 'public' OR (v.visibility = 'unlisted' AND t.video_id = sqlc.narg(video_id)::uuid)
       OR sqlc.arg(include_private)::boolean)
  AND (sqlc.narg(video_id)::uuid IS NULL OR t.video_id = sqlc.narg(video_id)::uuid)
  AND (sqlc.narg(lang)::text IS NULL OR t.language = sqlc.narg(lang)::text)
  AND (s.tsv @@ plainto_tsquery('simple', sqlc.arg(q)::text) OR s.text_norm % sqlc.arg(q)::text)
ORDER BY score DESC, s.start_s
LIMIT sqlc.arg(lim);

-- name: SearchChunksText :many
SELECT c.video_id, c.chunk_idx, c.seg_start_idx, c.start_s, c.end_s, c.text,
       (ts_rank_cd(c.tsv, plainto_tsquery('simple', sqlc.arg(q)::text))
        + similarity(c.text_norm, sqlc.arg(q)::text))::float8 AS score
FROM transcript_chunks c
JOIN transcripts t ON t.id = c.transcript_id
JOIN videos v ON v.id = c.video_id
WHERE t.is_current
  AND (v.visibility = 'public' OR (v.visibility = 'unlisted' AND c.video_id = sqlc.narg(video_id)::uuid)
       OR sqlc.arg(include_private)::boolean)
  AND (sqlc.narg(video_id)::uuid IS NULL OR c.video_id = sqlc.narg(video_id)::uuid)
  AND (sqlc.narg(lang)::text IS NULL OR t.language = sqlc.narg(lang)::text)
  AND (c.tsv @@ plainto_tsquery('simple', sqlc.arg(q)::text) OR c.text_norm % sqlc.arg(q)::text)
ORDER BY score DESC, c.start_s
LIMIT sqlc.arg(lim);

-- name: SearchChunksVector :many
-- Cosine distance on pgvector. Lower distance is better.
SELECT c.video_id, c.chunk_idx, c.seg_start_idx, c.start_s, c.end_s, c.text,
       (c.embedding <=> sqlc.arg(embedding)::vector)::float8 AS distance
FROM transcript_chunks c
JOIN transcripts t ON t.id = c.transcript_id
JOIN videos v ON v.id = c.video_id
WHERE t.is_current
  AND c.embedding IS NOT NULL
  AND c.embed_model = sqlc.arg(embed_model)::text
  AND (v.visibility = 'public' OR (v.visibility = 'unlisted' AND c.video_id = sqlc.narg(video_id)::uuid)
       OR sqlc.arg(include_private)::boolean)
  AND (sqlc.narg(video_id)::uuid IS NULL OR c.video_id = sqlc.narg(video_id)::uuid)
  AND (sqlc.narg(lang)::text IS NULL OR t.language = sqlc.narg(lang)::text)
ORDER BY c.embedding <=> sqlc.arg(embedding)::vector
LIMIT sqlc.arg(lim);
