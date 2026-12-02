-- Initial schema. Source: docs/DESIGN.md section 4.
CREATE EXTENSION IF NOT EXISTS vector;
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE videos (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  title           text NOT NULL,
  source_sha256   text UNIQUE,                   -- null until the upload is checked
  source_key      text NOT NULL,
  source_url      text,
  licence         text NOT NULL,
  attribution     text,
  duration_s      numeric(10,3),
  language        text NOT NULL DEFAULT 'bn',
  manifest_key    text,
  status          text NOT NULL DEFAULT 'new'
                  CHECK (status IN ('new','processing','ready','ready_partial','failed')),
  visibility      text NOT NULL DEFAULT 'private'
                  CHECK (visibility IN ('private','unlisted','public')),
  idempotency_key text UNIQUE,
  created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE jobs (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  video_id      uuid NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
  pipeline      text NOT NULL CHECK (pipeline IN ('full','reasr','reembed')),
  config        jsonb NOT NULL DEFAULT '{}'::jsonb,
  state         text NOT NULL DEFAULT 'queued'
                CHECK (state IN ('queued','running','retry_scheduled','ready','ready_partial','failed','cancelled')),
  est_cost_usd  numeric(10,4) NOT NULL DEFAULT 0,
  error         text,
  created_at    timestamptz NOT NULL DEFAULT now(),
  finished_at   timestamptz
);
CREATE INDEX jobs_video_created ON jobs (video_id, created_at DESC);
CREATE INDEX jobs_active ON jobs (state) WHERE state IN ('queued','running','retry_scheduled');

CREATE TABLE job_steps (
  job_id        uuid NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
  step          text NOT NULL,
  step_key      text NOT NULL,
  state         text NOT NULL DEFAULT 'pending'
                CHECK (state IN ('pending','running','succeeded','failed','skipped')),
  attempts      int  NOT NULL DEFAULT 0,
  started_at    timestamptz,
  finished_at   timestamptz,
  error         text,
  PRIMARY KEY (job_id, step)
);

CREATE TABLE artifacts (
  step_key      text PRIMARY KEY,
  object_key    text NOT NULL,
  bytes         bigint,
  meta          jsonb,
  created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE transcripts (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  video_id      uuid NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
  version       int  NOT NULL,
  language      text NOT NULL,
  asr_model     text,
  source        text NOT NULL CHECK (source IN ('asr','translation','human_edit')),
  is_current    boolean NOT NULL DEFAULT false,
  vtt_key       text,
  UNIQUE (video_id, language, version)
);
CREATE UNIQUE INDEX one_current_transcript ON transcripts (video_id, language) WHERE is_current;

CREATE TABLE segments (
  id            bigserial PRIMARY KEY,
  transcript_id uuid NOT NULL REFERENCES transcripts(id) ON DELETE CASCADE,
  idx           int  NOT NULL,
  start_s       numeric(10,3) NOT NULL,
  end_s         numeric(10,3) NOT NULL,
  text          text NOT NULL,
  text_norm     text NOT NULL,
  lang          text NOT NULL DEFAULT 'bn',
  confidence    real,
  words         jsonb,
  avg_logprob   real,
  tsv           tsvector GENERATED ALWAYS AS (to_tsvector('simple', text_norm)) STORED,
  UNIQUE (transcript_id, idx)
);
CREATE INDEX segments_tsv ON segments USING gin (tsv);
CREATE INDEX segments_trgm ON segments USING gin (text_norm gin_trgm_ops);
CREATE INDEX segments_time ON segments (transcript_id, start_s);

CREATE TABLE transcript_chunks (
  id            bigserial PRIMARY KEY,
  transcript_id uuid NOT NULL REFERENCES transcripts(id) ON DELETE CASCADE,
  video_id      uuid NOT NULL,
  start_s       numeric(10,3) NOT NULL,
  end_s         numeric(10,3) NOT NULL,
  text          text NOT NULL,
  embedding     vector(1024),
  embed_model   text NOT NULL,
  tsv           tsvector
);
CREATE INDEX chunks_hnsw ON transcript_chunks USING hnsw (embedding vector_cosine_ops);
CREATE INDEX chunks_tsv ON transcript_chunks USING gin (tsv);
CREATE INDEX chunks_video ON transcript_chunks (video_id);

CREATE TABLE chapters (
  id                 bigserial PRIMARY KEY,
  video_id           uuid NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
  transcript_version int NOT NULL,
  idx                int NOT NULL,
  start_s            numeric(10,3) NOT NULL,
  end_s              numeric(10,3) NOT NULL,
  title_bn           text NOT NULL,
  title_en           text,
  summary            text
);
CREATE INDEX chapters_video_start ON chapters (video_id, start_s);

CREATE TABLE quizzes (
  id             bigserial PRIMARY KEY,
  video_id       uuid NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
  chapter_id     bigint REFERENCES chapters(id) ON DELETE CASCADE,
  question       text NOT NULL,
  lang           text NOT NULL DEFAULT 'bn',
  options        jsonb NOT NULL,
  answer_idx     int  NOT NULL,
  explanation    text,
  source_start_s numeric(10,3) NOT NULL,
  source_end_s   numeric(10,3) NOT NULL,
  model          text NOT NULL
);

CREATE TABLE qa_log (
  id          bigserial PRIMARY KEY,
  video_id    uuid NOT NULL,
  question    text NOT NULL,
  answer      text,
  citations   jsonb,
  not_found   boolean NOT NULL DEFAULT false,
  model       text,
  latency_ms  int,
  tokens_in   int,
  tokens_out  int,
  created_at  timestamptz NOT NULL DEFAULT now()
);

-- Usage ledger. In the zero-cost setup usd is always 0, but tokens and seconds are still counted
-- so free-tier rate limits can be respected.
CREATE TABLE cost_ledger (
  id          bigserial PRIMARY KEY,
  job_id      uuid,
  kind        text NOT NULL,
  provider    text NOT NULL,
  quantity    numeric NOT NULL,
  usd         numeric(10,5) NOT NULL DEFAULT 0,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX cost_ledger_created ON cost_ledger (created_at);
