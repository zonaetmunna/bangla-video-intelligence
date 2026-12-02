-- name: DeleteChapters :exec
DELETE FROM chapters WHERE video_id = $1;

-- name: InsertChapter :exec
INSERT INTO chapters (video_id, transcript_version, idx, start_s, end_s, title_bn, title_en, summary, model)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: ListChapters :many
SELECT * FROM chapters WHERE video_id = $1 ORDER BY idx;

-- name: DeleteQuiz :exec
DELETE FROM quizzes WHERE video_id = $1;

-- name: InsertQuizQuestion :exec
INSERT INTO quizzes (video_id, qid, chapter_idx, transcript_version, question, lang, options,
                     answer_idx, explanation, source_start_s, source_end_s, model)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: ListQuiz :many
SELECT * FROM quizzes WHERE video_id = $1 ORDER BY id;

-- name: InsertQALog :exec
INSERT INTO qa_log (video_id, question, answer, citations, not_found, model, latency_ms, tokens_in, tokens_out)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);
