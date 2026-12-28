# Bangla Video Intelligence

> A self-hosted Bangla lecture kit for edtechs and universities: subtitles, chapters, search,
> "ask the lecture" with timestamp citations, and quizzes. Plus the first public **Bangla lecture**
> ASR + RAG evaluation.

**Live demo (static, one sample lecture):** https://zonaetmunna.github.io/bangla-video-intelligence/

**Status (December 2026):** the whole pipeline runs end to end on fake models, and every part has
unit tests. **No real benchmark has been run yet**, so there are no WER numbers in this README. Read
[Limitations](#limitations) before you trust anything here.

## What it does

Give it a lecture video. You get:

- **Bangla subtitles** (and an English translation) as WebVTT tracks inside an HLS stream
- **AI chapters** with Bangla titles
- A **searchable, clickable transcript** (keyword + vector search, fused with RRF)
- **"Ask the lecture"**: answers with `[n]` citations that jump the player to the right moment
- **Quizzes** per chapter, each linked to the moment that answers it
- A **static demo site** (no server) that reads the same files the API serves

## Why

Zero-shot Whisper is weak on Bangla, and lecture speech is hard: it is long, technical, and full of
English words. Long-form Bangla ASR benchmarks already exist, but for other kinds of speech:

- **Bengali-Loop** (arXiv 2602.14291): 158.6 h of YouTube drama and entertainment.
- **ShobdoSetu** (arXiv 2603.19256): a long-form Bangla ASR benchmark.

We do **not** claim to be the first long-form Bangla benchmark. What nobody publishes yet is numbers
for **lecture speech**, and nobody measures the **answer quality** of a lecture Q&A system built on
top of the transcript. This project aims to publish both:

- WER / CER of 3+ open models on FLEURS bn, Common Voice bn and **BVI-Lecture-bn** (our own set of
  CC-licensed lectures with hand-checked transcripts)
- WER on **English words inside Bangla speech** (code-switching), scored on their own
- RAG metrics: citation accuracy, coverage, refusal accuracy and faithfulness

How we will run it, and the empty results table: [`docs/BENCHMARK.md`](docs/BENCHMARK.md).

### Related work and credits

| Project | What it does well | What this project adds |
|---|---|---|
| [hades874/bytx](https://github.com/hades874/bytx) (MIT) | Local Bangla/English transcription, subtitles, cited answers with Ollama, a WER/CER bench | Server pipeline, HLS, chapters, quizzes, lecture domain, evals in CI |
| AI4Bharat **Chitralekha** | Transcription, translation and subtitles with human review | Search, RAG and quizzes; Bangladesh edtech focus |
| **Bengali-Loop**, **ShobdoSetu** | Long-form Bangla ASR benchmarks | Lecture speech, code-switch WER, RAG evals |

Models we use or test: OpenAI Whisper, the Mozilla.ai Bangla Whisper fine-tune, AI4Bharat
IndicConformer, Silero VAD, BGE-M3.

## Architecture

```mermaid
flowchart LR
  subgraph Browser
    W["Next.js + Shaka Player<br/>MiniSearch (static demo)"]
  end
  subgraph Go["Go (api/)"]
    A["HTTP API (chi)<br/>search, ask (SSE), jobs"]
    K["Asynq workers<br/>15 pipeline steps"]
    X["exporter<br/>(static bundle)"]
  end
  subgraph Py["Python"]
    I["inference service (FastAPI)<br/>/asr faster-whisper, /embed"]
    E["evals<br/>ASR + RAG benchmark"]
  end
  L["LLM adapter<br/>fake, Ollama, Gemini, GitHub Models, Groq"]
  PG[("Postgres + pgvector")]
  R[("Redis")]
  S3[("MinIO / S3<br/>HLS, VTT")]

  W -- "API mode" --> A
  W -- "static mode" --> B["web/public/demo/*.json"]
  A --> PG
  A --> R
  K --> R
  K --> PG
  K --> S3
  K -- "/asr, /embed" --> I
  K --> L
  A --> L
  X --> B
  E -- "/asr" --> I
  E -- "/ask" --> A
```

The pipeline steps, in order: `ingest, extract_audio, vad, chunk, asr, normalise, align, webvtt,
hls_package, manifest_update, embed, chapters, translate, quiz, index`. Every step has a cache key, so
a re-run skips work that is already done. If only an AI step fails, the job ends `ready_partial`: the
subtitles still work.

All parts share the JSON Schemas and OpenAPI files in [`contracts/`](contracts/) (explained in
[`docs/CONTRACTS.md`](docs/CONTRACTS.md)). The full design is in [`docs/DESIGN.md`](docs/DESIGN.md).

## Repository layout

```
contracts/            JSON Schemas, OpenAPI files, normaliser golden cases, contract tests
services/inference/   Python FastAPI: ASR (faster-whisper) and embeddings; libs/bvi-text (normaliser, WebVTT)
api/                  Go: HTTP API, Asynq workers, Postgres (pgx, sqlc), exporter, cmd/process
evals/                Python: ASR benchmark, RAG evals, Kaggle notebook
web/                  Next.js + Shaka Player + MiniSearch: static demo
scripts/              smoke.sh (end-to-end test), check_bundle.py (contract check for a demo bundle)
deploy/               small scripts for Docker Compose
docs/                 design, contracts, zero-cost plan, benchmark plan
```

## Quick start

Needs: Go 1.27+ (`api/go.mod`), Python 3.12+ (tested on 3.14), Node 24+ with pnpm 12
(`web/package.json` `packageManager`). Docker only for the full stack. ffmpeg is optional (without it,
HLS packaging is skipped and those tests skip). Step by step with troubleshooting:
[`docs/how-to-run.md`](docs/how-to-run.md).

### 1. Install

```bash
git clone https://github.com/zonaetmunna/bangla-video-intelligence.git
cd bangla-video-intelligence
cp .env.example .env
python3 -m venv services/inference/.venv
(cd services/inference && .venv/bin/pip install -r requirements.txt -r ../../contracts/requirements.txt)
python3 -m venv evals/.venv
evals/.venv/bin/pip install -r evals/requirements.txt
(cd web && pnpm install)
```

### 2. Run all tests (no Docker, no network LLM, no model downloads)

```bash
make test        # contracts + Go + inference + evals + web unit tests
make lint
make smoke       # end-to-end run with the fake models, about 10 seconds
```

`make smoke` (`scripts/smoke.sh`) makes a 23 s WAV with Python, starts the inference service, runs
the whole Go pipeline on it (fake ASR, fake-hash-64 embeddings, fake LLM), exports the static bundle,
checks it against the JSON Schemas, and builds the static web site from it. Add `SMOKE_VIDEO=1` to
also test the HLS path (needs ffmpeg).

### 3. Process your own file (no Docker)

```bash
cd services/inference && .venv/bin/uvicorn app.main:app --port 8000 &   # inference service
cd api && go run ./cmd/process -in ~/lecture.mp4 -slug my-lecture -title "My lecture" \
  -asr-model fake -out /tmp/bundle
```

Use `-asr-model tiny` (75 MB download) or a bigger Whisper model for real text. Set `LLM_PROVIDER`
(see below) for real chapters, quiz and translation. To show it in the demo, write the bundle to
`web/public/demo` (this replaces the SAMPLE lecture) and run `cd web && pnpm dev`.

### 4. Full stack (Docker)

```bash
docker compose up -d                                 # Postgres (pgvector), Redis, MinIO
docker compose --profile app up -d --build           # + Go API, worker, web
docker compose --profile inference up -d --build     # + Python inference (CPU)
```

The laptop this was built on has 14 GB RAM. Start only what you need.

## Environment variables

Two files. Every value in them is a safe local default, so `cp .env.example .env` is enough for tests
and the fake pipeline. Free LLM keys go in `.env` only.

Docker Compose reads the root `.env` by itself. The Go and Python programs do not load `.env` files:
when you run them without Docker, export the values first (`set -a; . ./.env; set +a`). Every
variable has a default in code, so the fake pipeline also runs without this.

**Root `.env`** (Go API and worker, Docker Compose, web build):

| Name | Required | What it is | Example (fake) |
|---|---|---|---|
| `COMPOSE_PROFILES` | no | Extra compose profiles: `app`, `inference`, `tools` | empty |
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | for Docker | Postgres container login | `bvi` |
| `DATABASE_URL` | no (local default) | Postgres + pgvector URL | `postgres://bvi:bvi@localhost:5432/bvi?sslmode=disable` |
| `TEST_DATABASE_URL` | no | Postgres for Go integration tests | empty = default above |
| `REDIS_ADDR` | no (local default) | Redis for the Asynq job queue | `localhost:6379` |
| `S3_ENDPOINT`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`, `S3_BUCKET`, `S3_USE_SSL` | no (local default) | MinIO / S3 storage for HLS and VTT | `localhost:9000`, `minioadmin`, `minioadmin`, `bvi`, `false` |
| `S3_PUBLIC_ENDPOINT`, `S3_PUBLIC_BASE_URL` | no (local default) | Host and URL the browser uses for files | `localhost:9000`, `http://localhost:9000/bvi` |
| `STORAGE_DIR` | no | Store files on disk instead of MinIO | empty |
| `HTTP_ADDR` | no | API listen address | `:8080` |
| `ADMIN_TOKEN` | for admin routes | Bearer token for create/process/jobs routes; empty turns them off | `change-me-local-only` |
| `INFERENCE_URL` | no (local default) | Python inference service | `http://localhost:8000` |
| `IMPORT_ALLOWED_HOSTS` | no | Hosts allowed for `source_url` imports | `archive.org` |
| `ASK_RATE_PER_HOUR` | no | Ask requests per client per hour | `10` |
| `SHUTDOWN_TIMEOUT` | no | Graceful stop time | `10s` |
| `WORKER_CONCURRENCY` | no | Jobs at once | `2` |
| `WORK_DIR` | no | Temp folder | empty = system temp |
| `EMBED_MODEL` | no | `fake-hash-64`, `BAAI/bge-m3`, `intfloat/multilingual-e5-small` | `fake-hash-64` |
| `LLM_PROVIDER` | no | `fake`, `ollama`, `gemini`, `github`, `groq`, `openai_compatible` | `fake` |
| `LLM_BASE_URL`, `LLM_MODEL`, `LLM_API_KEY` | for a real LLM | Provider URL, model and free-tier key (Google AI Studio, GitHub, Groq) | empty |
| `LLM_REPLAY_MODE`, `LLM_REPLAY_DIR` | no | Replay cache: `off`, `replay`, `auto`, `record` | `off`, `testdata/llm-replay` |
| `MODELS_DIR`, `ASR_DEVICE`, `ASR_COMPUTE_TYPE` | no | Inference settings (also used by compose) | `./models`, `cpu`, `int8` |
| `NEXT_PUBLIC_API_URL` | no | Build arg in compose; the web code does not read it yet | `http://localhost:8080/api/v1` |
| `NEXT_PUBLIC_ASK_ENDPOINT` | no | Live ask URL for the static demo (`{video_id}` is replaced) | empty |
| `NEXT_BASE_PATH` | no | Sub-path, for GitHub Pages | `/bangla-video-intelligence` |
| `NEXT_OUTPUT` | no | `export` (static) or `standalone` (Docker) | empty |
| `BVI_DEMO_DIR` | no | Build-time folder for the demo bundle | empty = `web/public/demo` |

**`services/inference/.env`** (Python inference service; all optional): `MODELS_DIR`,
`ALLOW_MODEL_DOWNLOAD`, `ASR_DEVICE`, `ASR_COMPUTE_TYPE`, `ASR_CPU_THREADS`, `ASR_MAX_CONCURRENCY`,
`ASR_MODELS`, `ASR_INDIC_MODELS`, `ASR_CHUNK_S`, `ASR_CHUNK_OVERLAP_S`, `EMBED_MODELS`,
`MAX_UPLOAD_MB`, `AUDIO_URL_TIMEOUT_S`, `AUDIO_URL_ALLOWED_HOSTS`. Each one is explained in
`services/inference/.env.example`.

## Zero-cost setup

This project must cost $0: no paid GPU, no paid API, no credit card ([`docs/ZERO-COST.md`](docs/ZERO-COST.md)).

| Need | Free option |
|---|---|
| GPU for the benchmark | **Kaggle Notebooks** (free GPU quota, phone check, no card). The notebook is `evals/notebooks/asr_benchmark.ipynb` |
| ASR for demo lectures | Run once, offline (Kaggle or the laptop overnight). Store the results |
| LLM (chapters, quiz, translation, ask) | `LLM_PROVIDER=ollama` (local), `gemini` (Google AI Studio free tier), `github` (GitHub Models), `groq` (free tier), or any `openai_compatible` endpoint |
| Repeatable LLM answers | Replay cache: `LLM_REPLAY_MODE=record` once, then `replay` in CI. A missing answer is an error, never a network call |
| Embeddings | `BAAI/bge-m3` or `intfloat/multilingual-e5-small` on CPU, once per video |
| Demo website | Static Next.js export on **GitHub Pages** (`.github/workflows/pages.yml`) |
| Search in the demo | In the browser: MiniSearch + precomputed `vectors.bin` |

Free tiers change often. Check the limits on the day you sign up. Free keys go in `.env` only, never
in Git.

## Limitations

Be honest with yourself before you show this to anyone:

- **No benchmark numbers yet.** The harness, scoring and Kaggle notebook are built and unit tested,
  but no real model has been scored. The lecture test set (BVI-Lecture-bn) does not exist yet.
- **Real Bangla ASR quality is untested here.** The only real model run used Whisper tiny on a test
  tone. It proves the plumbing, not the quality.
- **The demo data is a SAMPLE.** `web/public/demo` holds a hand-made 60 s sample, clearly marked.
- **Semantic search in the browser uses `fake-hash-64`**, which has no meaning. It only proves the
  code path. A real small in-browser embedding model is still to be chosen.
- **The Postgres integration test has not run** (it needs the pgvector Docker image). The unit tests
  use an in-memory store.
- **No reconciler:** if Redis loses the queue, a job can stay `running`. Restart it with
  `POST /videos/{id}/process`.
- `/vad` returns 501 (the pipeline falls back to fixed 30 s windows). IndicConformer is a stub.
- Without ffmpeg, ASR gets the whole file in one call (slow and memory hungry for long lectures).
- The ask cache and rate limits live in one API process. Put a trusted proxy in front, or the
  per-IP limit can be bypassed with `X-Forwarded-For`.
- The Docker images were not built on the dev laptop (only `docker build --check`).

## Roadmap

1. **Benchmark (week 1 to 2):** pin model revisions, run FLEURS bn and Common Voice bn on Kaggle,
   build BVI-Lecture-bn (3 to 5 CC lectures, hand-checked), publish the table and a blog post.
2. **Real demo (week 3):** process 3 to 5 CC lectures with the best model and a free LLM tier, record
   the LLM answers, and deploy the static demo on GitHub Pages.
3. **RAG evals in CI (week 4):** a golden question set per lecture, recorded answers, retrieval evals
   on every PR.
4. **Polish (week 5):** Playwright tests, `/vad` with Silero, a reconciler for stuck jobs, an
   in-browser embedding model, the player plugin as its own package.

## Licences

- Code: Apache-2.0 (see `LICENSE` and `NOTICE`)
- Benchmark results and BVI-Lecture-bn transcripts: CC-BY-4.0
- Models and datasets keep their own licences (`docs/DESIGN.md` section 8.3). Datasets are
  downloaded at run time, not re-hosted.
- Demo videos: CC-licensed or the author's own, with attribution under each video.
- Noto Sans Bengali (in `web/src/app/fonts`): SIL Open Font License.

## Privacy note

If you use a hosted LLM, transcript text is sent to that provider. Use Ollama (or another local
OpenAI-compatible server) to keep everything on your own machine.
