DROP INDEX IF EXISTS quizzes_video;
ALTER TABLE quizzes DROP COLUMN transcript_version, DROP COLUMN chapter_idx, DROP COLUMN qid;
ALTER TABLE chapters DROP COLUMN model;

DROP INDEX IF EXISTS chunks_transcript_idx;
DROP INDEX IF EXISTS chunks_trgm;
DROP INDEX IF EXISTS chunks_tsv;
ALTER TABLE transcript_chunks DROP COLUMN tsv;
ALTER TABLE transcript_chunks ADD COLUMN tsv tsvector;
CREATE INDEX chunks_tsv ON transcript_chunks USING gin (tsv);
ALTER TABLE transcript_chunks
  DROP COLUMN embed_dim, DROP COLUMN seg_end_idx, DROP COLUMN seg_start_idx,
  DROP COLUMN lang, DROP COLUMN text_norm, DROP COLUMN chunk_idx;

ALTER TABLE job_steps DROP COLUMN seq;
ALTER TABLE transcripts DROP COLUMN created_at, DROP COLUMN duration_s;
