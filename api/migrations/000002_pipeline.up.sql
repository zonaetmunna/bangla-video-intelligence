-- Columns the Go pipeline needs on top of the DESIGN.md section 4 schema.

-- Transcripts: length and creation time, so transcript.json can be rebuilt from the DB.
ALTER TABLE transcripts
  ADD COLUMN duration_s numeric(10,3) NOT NULL DEFAULT 0,
  ADD COLUMN created_at timestamptz NOT NULL DEFAULT now();

-- Job steps: position in the pipeline, so the API lists them in order.
ALTER TABLE job_steps ADD COLUMN seq int NOT NULL DEFAULT 0;

-- RAG chunks: stable index, normalised text, the segments they cover and the real vector size.
-- Vectors smaller than 1024 (for example fake-hash-64) are zero-padded; padding does not change
-- cosine distance. embed_dim keeps the real size for the static export.
ALTER TABLE transcript_chunks
  ADD COLUMN chunk_idx     int  NOT NULL DEFAULT 0,
  ADD COLUMN text_norm     text NOT NULL DEFAULT '',
  ADD COLUMN lang          text NOT NULL DEFAULT 'bn',
  ADD COLUMN seg_start_idx int  NOT NULL DEFAULT 0,
  ADD COLUMN seg_end_idx   int  NOT NULL DEFAULT 0,
  ADD COLUMN embed_dim     int  NOT NULL DEFAULT 0;
DROP INDEX IF EXISTS chunks_tsv;
ALTER TABLE transcript_chunks DROP COLUMN tsv;
ALTER TABLE transcript_chunks
  ADD COLUMN tsv tsvector GENERATED ALWAYS AS (to_tsvector('simple', text_norm)) STORED;
CREATE INDEX chunks_tsv ON transcript_chunks USING gin (tsv);
CREATE INDEX chunks_trgm ON transcript_chunks USING gin (text_norm gin_trgm_ops);
CREATE UNIQUE INDEX chunks_transcript_idx ON transcript_chunks (transcript_id, chunk_idx);

-- Chapters and quizzes: which model made them, and stable ids for quiz.json.
ALTER TABLE chapters ADD COLUMN model text;
ALTER TABLE quizzes
  ADD COLUMN qid                text NOT NULL DEFAULT '',
  ADD COLUMN chapter_idx        int,
  ADD COLUMN transcript_version int  NOT NULL DEFAULT 1;
CREATE INDEX quizzes_video ON quizzes (video_id, transcript_version);
