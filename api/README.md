# api (Go)

The Go HTTP API, the Asynq workers and the static demo exporter. Owner: builder B.

Everything here follows `../contracts/` (OpenAPI, JSON Schemas, `job-states.json`).
If the code and a contract disagree, the contract wins.

## Commands

| Command | What it does |
|---|---|
| `cmd/api` | HTTP server (chi). Routes follow `../contracts/openapi/api.yaml`. |
| `cmd/worker` | Asynq worker. Runs one pipeline step per task. |
| `cmd/export` | Writes the fully static demo bundle for the web app. |
| `cmd/process` | Runs the whole pipeline on one local file in one process (in-memory store, no Postgres, Redis or MinIO) and writes the static bundle. Used by `scripts/smoke.sh`. |

```bash
go test ./...                    # unit tests: no Docker, no network, no API key
go test -tags integration ./internal/store/   # needs: docker compose up -d postgres
sqlc generate                    # after you change a query or a migration
go run ./cmd/api                 # needs Postgres + Redis (+ MinIO, or STORAGE_DIR)
go run ./cmd/worker
```

## Packages

| Package | What |
|---|---|
| `internal/config` | Settings from env vars. Safe defaults; the fake LLM is the default. |
| `internal/app` | Builds storage, LLM provider and embedder from the config. |
| `internal/artifact` | Go types for transcript, chapters, quiz and search-index JSON, with checks. |
| `internal/normalize` | Bangla normaliser (display and strict). Twin of `evals/bvi_evals/normalize.py`. |
| `internal/vtt` | WebVTT writer and checker, and `Resegment` (shapes lines into 1 to 7 s, 2 x 42 chars). |
| `internal/chunk` | ASR audio windows (up to 30 s) and RAG text chunks (45 to 60 s, 15 s overlap). |
| `internal/embed` | Embedder interface and the contract fake `fake-hash-64`. |
| `internal/inference` | Client for the Python service (`/asr`, `/embed`, `/vad`, `/health`). |
| `internal/llm` | One interface for all LLM providers, retries, and the replay cache. |
| `internal/aitasks` | Prompts and strict answer checks for chapters, quiz and translation. |
| `internal/media` | ffmpeg and ffprobe wrapper, HLS playlists. |
| `internal/storage` | Object store: MinIO/S3, or a local folder. |
| `internal/store` | Data layer: Postgres (sqlc) and an in-memory store for tests. |
| `internal/jobstate` | Job and step state machine. A test checks it against `job-states.json`. |
| `internal/pipeline` | The job pipeline, step keys, cache hits, retries, job states. |
| `internal/queue` | Asynq tasks, handler and retry delays. |
| `internal/search` | Hybrid search: full-text + trigram + pgvector, fused with RRF. |
| `internal/rag` | "Ask the lecture" with `[n]` citations mapped to time spans. |
| `internal/demo`, `internal/exporter` | Static demo bundle (from the DB or from JSON files). |
| `internal/httpapi` | Routes, auth, rate limits, SSE. |
| `internal/db`, `migrations/` | pgx pool, golang-migrate, sqlc queries. Migrations run on start. |

## The pipeline

One job = one row in `jobs` + one row per step in `job_steps`. Each step is one Asynq task.

```
ingest -> extract_audio -> vad -> chunk -> asr -> normalise -> align -> webvtt
       -> hls_package -> manifest_update -> embed -> chapters -> translate -> quiz -> index
```

- **Idempotent.** Every step has a step key: a hash of its inputs, settings, model and code
  version. If `artifacts` has the key, the step is `skipped` (cache hit) and only its cheap
  database writes run again. A re-run with the same input calls no model and no LLM.
- **Retries.** Each step type has its own attempts, backoff and timeout (`pipeline.PolicyFor`).
  Bad input (for example a 415 from ASR, or a host that is not in the allow-list) is not retried.
- **Job states** follow `contracts/job-states.json`. If only AI steps (`embed`, `chapters`,
  `translate`, `quiz`) fail, the job ends `ready_partial`: subtitles still work.
- **Cancel.** `POST /jobs/{id}/cancel` sets `cancelled`. The worker drops the next step.

### When ffmpeg is missing

ffmpeg is optional. The worker checks for it on start.

- `extract_audio` passes the source file through. The inference service decodes it with PyAV.
- `asr` sends the whole file in one call (no cutting into windows).
- `hls_package` and `manifest_update` do nothing. Subtitles still work side-loaded.
- Tests that need ffmpeg skip with the message `ffmpeg not installed`.

## LLM providers ($0 only)

Set `LLM_PROVIDER` to `fake` (default), `ollama`, `gemini`, `github`, `groq` or
`openai_compatible`, plus `LLM_MODEL`, `LLM_BASE_URL` and `LLM_API_KEY` when needed.
Free tiers only, never a card.

`LLM_REPLAY_MODE` (`off`, `record`, `replay`, `auto`) and `LLM_REPLAY_DIR` turn on the
replay cache (see `testdata/llm-replay/README.md`). In `replay` mode a missing answer is an
error, never a network call.

## Embeddings

`EMBED_MODEL=fake-hash-64` (default) runs in the Go process, no service needed. Any other value
(for example `BAAI/bge-m3`) calls the inference service. Vectors are stored in
`transcript_chunks.embedding vector(1024)`. Smaller vectors are padded with zeros, which does not
change cosine distance; `embed_dim` keeps the real size for the export.

## Static demo export

From the database, after the pipeline ran (slugs are optional):

```bash
go run ./cmd/export -db -out ../web/public/demo -videos <uuid>=loop-lecture
```

From a folder, with no database at all. Each video is a folder `{slug}/` with `video.json`
(`title`, `licence`, `attribution`) and `transcript.bn.json`. Optional: `transcript.en.json`,
`chapters.json`, `quiz.json`.

```bash
go run ./cmd/export -from ./demo-input -out ../web/public/demo -llm -embed fake-hash-64
```

`-llm` makes missing chapters and quizzes with `LLM_PROVIDER`. `-embed` writes `vectors.bin`.

From one local media file, with no database, queue or MinIO (the inference service must run):

```bash
go run ./cmd/process -in lecture.wav -slug my-lecture -title "My lecture" -out /tmp/bundle
```

Flags: `-asr-model` (default `fake`), `-embed` (default `EMBED_MODEL`), `-embed-remote` (send
fake-hash-64 through the inference service too), `-no-ai` (skip chapters, translation and quiz),
`-no-ffmpeg`. With ffmpeg and a video file, the HLS files are copied to `{slug}/hls/` and
`manifest_url` is set to `demo/{slug}/hls/master.v{ms}.m3u8`. It writes a new `search-index.json`
for this one video, so writing into `../web/public/demo` replaces the SAMPLE data.

## Environment

| Variable | Default | What |
|---|---|---|
| `DATABASE_URL` | local compose URL | Postgres |
| `REDIS_ADDR` | `localhost:6379` | Asynq |
| `INFERENCE_URL` | `http://localhost:8000` | Python service |
| `S3_*` | MinIO defaults | Object store |
| `S3_PUBLIC_ENDPOINT` | same as `S3_ENDPOINT` | Host in presigned upload URLs |
| `S3_PUBLIC_BASE_URL` | `http://{endpoint}/{bucket}` | Base of `manifest_url` |
| `STORAGE_DIR` | empty | Use a local folder instead of MinIO |
| `ADMIN_TOKEN` | empty | Admin endpoints are off when empty |
| `IMPORT_ALLOWED_HOSTS` | `archive.org` | Hosts allowed for `source_url` |
| `ASK_RATE_PER_HOUR` | `10` | "Ask" limit per IP |
| `EMBED_MODEL` | `fake-hash-64` | Embedding model |
| `LLM_*` | `fake` | See above |
| `WORKER_CONCURRENCY` | `2` | Laptop friendly |
| `WORK_DIR` | system temp | Temporary files for ffmpeg |

## Known limits

- The `X-TIMESTAMP-MAP` line uses `MPEGTS:0`. Check it against real HLS output (week 3).
- HLS output goes to `hls/{video_id}/v{n}-{key}/`. A short key is added so a new config never
  overwrites old files.
- The "ask" answer cache and the rate limits live in process memory (one API instance).
- No reconciler yet: if Redis loses the queue, start the job again with `POST /videos/{id}/process`.
- The Postgres integration test has not been run on this machine (no pgvector image here).
