# Bangla Video Intelligence (draft)

> A self-hosted Bangla lecture intelligence kit for edtechs and universities.
> Brand name options: **Shrutilipi**, **Bhashyo**, **Kothamala** (to be decided).

**Status:** early build. The monorepo and the shared contracts are in place. See [`docs/DESIGN.md`](docs/DESIGN.md), [`docs/TASKS.md`](docs/TASKS.md), [`docs/ZERO-COST.md`](docs/ZERO-COST.md) and [`docs/CONTRACTS.md`](docs/CONTRACTS.md).

## What it does

Give it a lecture video. You get:

- **Bangla subtitles** (and English translation) as WebVTT tracks inside an HLS stream
- **AI chapters** with Bangla and English titles
- A **searchable, clickable transcript** (Postgres full-text + pgvector, hybrid)
- **"Ask the lecture"**: answers with timestamp citations that jump the player
- **Quizzes** per chapter, each linked to the moment in the video
- A **player plugin** for Shaka, hls.js and Video.js, so you can add all this to your own player

## Why

Zero-shot Whisper is weak on Bangla, and lecture speech is hard: long, technical, full of English words. Long-form Bangla benchmarks exist (Bengali-Loop, ShobdoSetu), but for other domains. This project publishes the **first public Bangla lecture ASR + RAG eval**:

- WER / CER of 3+ open models on FLEURS-bn, Common Voice bn, OpenSLR 53 and **BVI-Lecture-bn**, our own set of CC-licensed lectures with hand-checked transcripts
- WER on English words inside Bangla speech (code-switching)
- RAG faithfulness and citation accuracy, run in CI

Results table: _coming in week 2_.

## Architecture (short)

```
Next.js + Shaka  ->  Go API (chi)  ->  Asynq workers (Redis)  ->  Python inference (faster-whisper, IndicConformer, Silero VAD, BGE-M3)
                        |                     |                           CPU locally, free Kaggle GPU for batch runs
                   Postgres + pgvector    S3 / MinIO (HLS, VTT)     LLM adapter (Ollama / free tiers: Gemini, GitHub Models, Groq)
```

## Repository layout

```
contracts/            JSON Schemas + OpenAPI files shared by every part (see docs/CONTRACTS.md)
services/inference/   Python FastAPI: ASR (faster-whisper) and embeddings
api/                  Go: HTTP API (chi), workers (Asynq), Postgres (pgx, sqlc, migrations)
evals/                Python: ASR benchmark, retrieval and RAG evals
web/                  Next.js + Shaka Player + MiniSearch: static demo and UI
deploy/               small scripts for Docker Compose
```

## Quick start (development)

Needs: Go 1.27+, Python 3.12+ (3.14 works), Node 24+ with pnpm, Docker.

```bash
cp .env.example .env
make test                      # all unit tests (no Docker, no network LLM, no model downloads)
docker compose up -d           # Postgres (pgvector), Redis, MinIO
docker compose --profile app up -d --build        # + Go API, worker, web
docker compose --profile inference up -d --build  # + Python inference (CPU)
```

Everything runs on CPU with no API keys: a fake LLM provider and a fake ASR model are the defaults.

## Related work and credits

- [hades874/bytx](https://github.com/hades874/bytx): local Bangla/English transcription with cited answers (MIT). Great for single users; this project adds a server pipeline, HLS, chapters, quizzes and public evals.
- AI4Bharat **Chitralekha**: transcription and subtitles with human review.
- **Bengali-Loop** (arXiv 2602.14291) and **ShobdoSetu** (arXiv 2603.19256): long-form Bangla ASR benchmarks.
- Models: OpenAI Whisper, Mozilla.ai Bangla fine-tune, AI4Bharat IndicConformer, Silero VAD, BGE-M3.

## Licences

- Code: Apache-2.0
- Benchmark results and BVI-Lecture-bn transcripts: CC-BY-4.0
- Models and datasets keep their own licences (see `docs/DESIGN.md` section 8.3). Datasets are downloaded at run time, not re-hosted.
- Demo videos: CC-licensed or the author's own, with attribution under each video.

## Privacy note

If you use a hosted LLM, transcript text is sent to that provider. Use the local (OpenAI-compatible) adapter to keep everything on your servers.
