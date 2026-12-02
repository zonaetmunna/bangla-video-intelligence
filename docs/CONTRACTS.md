# Contracts

This file explains the shared contracts in `contracts/`. Every part of the project (Python inference, Go API, Python evals, Next.js web) reads and writes these shapes. If your code and a contract disagree, the contract wins.

`ZERO-COST.md` still overrides everything: no paid APIs, no paid GPUs, no card.

## 1. Rules

1. **Contract first.** To change a shape, change the schema or OpenAPI file first, update the example, run `make test-contracts`, then change the code.
2. **Versioning.** Every artifact file has `schema_version: "MAJOR.MINOR"`. Adding an optional field = MINOR. Removing or renaming a field, or changing its meaning = MAJOR. Readers must reject an unknown MAJOR.
3. **Tests never need the network.** No test may call a network LLM, need an API key, or download a model or dataset. Use the fake models below and recorded (replayed) LLM answers.
4. **Times are seconds** (number, up to 3 decimals) from the start of the video. A span is `[start_s, end_s)`: start included, end not included.
5. **Text is UTF-8.** Display text keeps punctuation. `text_norm` is the strict normalised form (see the normaliser rules in `DESIGN.md` section 3.2).
6. **Language codes:** `bn`, `en`, and `mixed` (Bangla with English words) for a single line. A whole track or transcript is `bn` or `en`.
7. **Errors:** RFC 9457 `application/problem+json` with a stable `code` field (for example `not_found`, `invalid_input`, `rate_limited`, `model_unavailable`, `unsupported_media`). The inference service also uses `upstream_error` (503, `audio_url` could not be fetched), `payload_too_large` (413) and `not_implemented` (501, `/vad` for now).

## 2. Layout and owners

| Path | Language | Owner | What |
|---|---|---|---|
| `contracts/` | JSON Schema, OpenAPI | everyone (change with care) | The shapes in this file |
| `services/inference/` | Python (FastAPI) | builder A | `/asr`, `/embed`, `/health` (and optional `/vad`) |
| `api/` | Go (chi, pgx, sqlc, Asynq) | builder B | HTTP API, workers, migrations |
| `evals/` | Python | builder C | ASR benchmark, normaliser twin, retrieval and RAG evals |
| `web/` | Next.js, React, TypeScript | builder D | Static demo and self-host UI (Shaka Player, MiniSearch) |
| `deploy/` | shell | shared | Small scripts used by Docker Compose |

This layout is a little different from `TASKS.md` (which says `apps/web`, `services/api`). The table above is the real layout. The player plugin can start inside `web/src/` and move to `packages/player-plugin/` later.

## 3. Files in `contracts/`

| File | What |
|---|---|
| `schemas/common.schema.json` | Shared types: `Seconds`, `Lang`, `Confidence`, `TimeSpan`, `Problem` |
| `schemas/transcript.schema.json` | `transcript.{lang}.json`: segments with start, end, text, lang, confidence |
| `schemas/chapters.schema.json` | `chapters.json` |
| `schemas/quiz.schema.json` | `quiz.json` |
| `schemas/search-index.schema.json` | `search-index.json` for the static demo (+ optional `vectors.bin`) |
| `schemas/ask-examples.schema.json` | `{video_id}/ask-examples.json`: pre-answered questions for the static demo |
| `schemas/bench.schema.json` | `bench.json`: the benchmark table shown on the demo home page |
| `schemas/job.schema.json` | Job and job step objects |
| `job-states.json` | Allowed job and step state changes (machine-readable) |
| `openapi/inference.yaml` | Python inference service HTTP API |
| `openapi/api.yaml` | Go API |
| `subtitles/example.bn.vtt` | A WebVTT file that follows section 5 |
| `normalize/cases.schema.json` | Format of the shared normaliser golden cases |
| `normalize/cases.json` | The golden cases (65 now). Go (`api/internal/normalize`), `evals/bvi_evals/normalize.py` and `bvi_text` all test against it |
| `examples/*.json` | One valid example per schema |
| `fakes/fake-hash-64.json` | Golden vectors for the fake embedder (section 6), so Go and Python agree |
| `tests/` | Pytest checks: schemas are valid, examples match, OpenAPI is valid, VTT rules |

Run the checks: `make test-contracts` (or `services/inference/.venv/bin/pytest -q contracts`).

## 4. Artifacts

### 4.1 transcript.json

One version of one transcript in one language. Segments:

- are sorted by `start_s`, do not overlap, and have `end_s > start_s`;
- have `idx` 0, 1, 2, ... with no gaps. `idx` is also the WebVTT cue id, so an English translation keeps the same times;
- have `confidence` in [0, 1] or `null`. For Whisper, `confidence = exp(avg_logprob)` clamped to [0, 1];
- may have `words` (word timestamps) and `text_norm`.

`source` is `asr`, `translation` or `human_edit`. `asr_model` is a model id with its revision, for example `mozilla-ai/whisper-large-v3-turbo-bn@<hf-commit>`, or `fake`.

### 4.2 chapters.json

Sorted by `start_s`. Each start is snapped to a segment start. The pipeline aims for 3 to 15 chapters (the schema allows 1 to 15). `title_bn` is required, `title_en` and `summary` are optional.

### 4.3 quiz.json

Multiple-choice questions, 2 to 6 options, `answer_idx < options.length`. Every question has a `source` span so the UI can say "watch the source".

### 4.4 search-index.json (static demo)

- `videos`: metadata for each demo video, with licence and attribution (always shown under the player).
- `documents`: two kinds.
  - `segment` = one subtitle line, id `{video_id}:s{idx}`. Used for keyword search with MiniSearch.
  - `chunk` = a 45 to 60 s window with 15 s overlap, id `{video_id}:c{n}`. Used for semantic search and "ask".
- `minisearch`: options for `new MiniSearch(...)`. Default: search `text_norm`, store `video_id`, `start_s`, `end_s`, `text`, `lang`.
- `vectors` (optional): float32, little-endian, L2-normalised vectors in a separate file (`vectors.bin`). Row `i` belongs to `doc_ids[i]`. File size = `len(doc_ids) * dim * 4` bytes. Cosine similarity = dot product. Chunk vectors are made from the chunk's `text` (display form) as `kind: passage`. A query is embedded from the display-normalised query (NFC, spaces collapsed) as `kind: query`. The query must be embedded with the same model; in the browser this means the demo can only offer semantic search for pre-answered or pre-embedded queries, or with a small in-browser model (decide in week 4).

### 4.5 Job

See `job.schema.json` and `job-states.json`.

Job states: `queued -> running -> ready | ready_partial | failed | retry_scheduled | cancelled`, and `retry_scheduled -> running | failed | cancelled`. Final states: `ready`, `ready_partial`, `failed`, `cancelled`. `ready_partial` means subtitles are done but an AI step (embed, chapters, translate, quiz) failed.

Step states: `pending -> running | skipped`, `running -> succeeded | failed`, `failed -> running` (retry). `skipped` means a cache hit (the artifact for the step key already exists).

The Go package `api/internal/jobstate` has a test that fails if it drifts from `job-states.json`.

## 5. Subtitles (WebVTT)

Rules for every `.vtt` file the pipeline writes:

- First line `WEBVTT`. For HLS, the second line is `X-TIMESTAMP-MAP=LOCAL:00:00:00.000,MPEGTS:<n>`. `<n>` must match the first video PTS of the HLS segments (90 kHz clock). Use `MPEGTS:0` only when the packager starts at 0. Check this in week 3 with the real ffmpeg output. Side-loaded files for the static demo may skip this line.
- Cue id = segment `idx` (a plain number).
- Time format `HH:MM:SS.mmm --> HH:MM:SS.mmm`.
- Cues are sorted and never overlap.
- Each cue lasts 1 to 7 seconds. Split longer segments; merge or extend very short ones.
- At most 2 lines per cue, at most 42 characters per line. Break at a space, never inside a word.
- No styling tags. Plain text only (escape `&`, `<`, `>`).
- File name `{lang}.v{n}.vtt` in object storage (`vtt/{video_id}/bn.v3.vtt`), and `subtitles/{lang}.vtt` in the static demo.
- HLS track label: `Bangla (auto-generated)` / `English (auto-translated)`, `LANGUAGE="bn"` / `"en"`.

`contracts/tests/test_webvtt.py` checks these rules on the example file. Builders should reuse the same checks in their own tests.

## 6. Inference service API (`openapi/inference.yaml`)

| Method | Path | What |
|---|---|---|
| GET | `/health` | Status, device, whether ffmpeg is on PATH, model ids it accepts |
| POST | `/asr` | Audio (multipart upload or `audio_url`) -> segments (same shape as transcript segments) |
| POST | `/embed` | Up to 128 texts -> vectors |
| POST | `/vad` | Optional; may return 501. The Go `chunk` step falls back to fixed 30 s windows |

**Fake models (always available, used by every test):**

- ASR model `fake`: for audio of length `d` seconds, segment `n` covers `[5n, min(5n + 5, d))` with text `নমুনা বাক্য {n+1}`, `lang: "bn"`, `confidence: 1.0`. No download.
- Embedder `fake-hash-64`: 64 dims. Take the UTF-8 bytes of `"0:" + text` and `"1:" + text`, hash each with SHA-256, and join the two digests (64 bytes). Value `i` = `(byte_i - 127.5) / 127.5`. Then L2-normalise. It is deterministic in any language, so Go tests can compute the same vectors without the service. It has no meaning (not semantic).

Real models load lazily into `MODELS_DIR` and are never downloaded in tests (mark such tests `slow`).

## 7. Go API (`openapi/api.yaml`)

Base path `/api/v1`. `/healthz` and `/readyz` are at the root.

| Method | Path | Auth | What |
|---|---|---|---|
| POST | `/videos` | admin | Create a video, get a presigned upload URL (needs `Idempotency-Key`) |
| POST | `/videos/{id}/process` | admin | Start the pipeline (ingest) |
| GET | `/videos`, `/videos/{id}` | public | List and get videos |
| GET | `/videos/{id}/transcript?lang=` | public | transcript.json |
| GET | `/videos/{id}/subtitles.vtt?lang=` | public | WebVTT |
| GET | `/videos/{id}/chapters` | public | chapters.json |
| GET | `/videos/{id}/quiz` | public | quiz.json |
| POST | `/videos/{id}/ask` | public, rate limited | Answer with citations (SSE or JSON) |
| GET | `/search?q=` | public | Hybrid search (RRF) |
| GET | `/jobs/{id}`, `/jobs/{id}/events`, POST `/jobs/{id}/cancel` | admin | Job status, SSE progress, cancel |

**Ask over SSE:** events `token` (`{"text": "..."}`), then `citations` (`[Citation]`), then `done` (an `AskResponse`) or `error` (a Problem). Citations are `[n]` markers in the answer, mapped by the server to time spans, and the server drops any citation that points to a chunk that was not in the prompt.

## 8. Static demo files

The demo website is static (see `ZERO-COST.md`). The web app reads:

```
web/public/demo/
  search-index.json          # search-index.schema.json
  vectors.bin                # optional
  {video_id}/
    transcript.bn.json       # transcript.schema.json
    transcript.en.json       # optional translation
    chapters.json
    quiz.json
    subtitles/bn.vtt
    subtitles/en.vtt
    hls/master.v{ms}.m3u8    # optional; small files only (cmd/process copies them here)
    ask-examples.json        # optional, ask-examples.schema.json (pre-answered questions)
  bench.json                 # optional, bench.schema.json (benchmark table)
```

`manifest_url` in `search-index.json` is relative to the site root: an HLS/DASH manifest or a plain MP4 file (the web app picks the player by file extension). Example: `demo/demo-sample/video.mp4`.

The Go exporter (`api/cmd/export`, `api/cmd/process`) writes everything above except `ask-examples.json` and `bench.json`. `scripts/check_bundle.py <dir>` checks a bundle against the schemas.

The same JSON shapes come from the Go API, so the web app can switch between "static" and "API" mode with one data-source interface.

## 9. Object storage keys (MinIO / S3)

```
src/{sha256}.{ext}            source video
audio/{sha256}.flac           16 kHz mono
vad/{sha256}.json
chunks/{sha256}.json
asr/{sha256}/{model}.json
vtt/{video_id}/{lang}.v{n}.vtt
hls/{video_id}/v{n}-{key8}/...     renditions, segments ({key8} = first 8 chars of the step key,
                                   so a new rendition config never overwrites old files)
hls/{video_id}/subs/{lang}.v{ms}.vtt and .m3u8   subtitle copies for the master playlist
hls/{video_id}/master.v{unix_ms}.m3u8
```

The `hls/` and `vtt/` prefixes are public-read (set by `deploy/minio-init.sh`), so a browser can play `manifest_url`.

Never edit an object in place. Write a new version and switch the pointer in Postgres.

## 10. LLM providers

One interface in Go (and one in Python for the evals). Providers: `fake`, `ollama` (local), `gemini` (Google AI Studio free tier), `github` (GitHub Models), `groq` (free tier), `openai_compatible` (any other endpoint). Choose with `LLM_PROVIDER`, `LLM_BASE_URL`, `LLM_MODEL`, `LLM_API_KEY`.

- `fake` is the default and returns deterministic answers.
- **Replay cache.** Each real call can be recorded as a JSON file: key = `sha256(provider + model + prompt_version + canonical JSON of the messages)`; body = `{key, provider, model, prompt_version, request, response, created_at}`. Recorded files that tests or CI evals need are committed under the part's `testdata/llm-replay/` (Go) or `evals/fixtures/llm-replay/` (Python). In replay mode a missing key is an error, never a network call.
- Free tiers have rate limits. Generate chapters, quizzes and translations once, store them, and serve the stored files.

## 11. Python version

Local venvs use **Python 3.14** (`services/inference/.venv`, `evals/.venv`). On 2026-12-02 every light dependency installed from wheels on 3.14, including faster-whisper 1.2.1, ctranslate2 4.9.1, onnxruntime 1.32.0 and PyAV 19.

**Fallback:** if a later dependency (for example NeMo for IndicConformer, or PyTorch for sentence-transformers) has no 3.14 wheel, do not fight it. Run that part in Docker on `python:3.12-slim`, or on a free Kaggle notebook. The inference `Dockerfile` already uses `python:3.12-slim` (the code is tested on 3.14 locally; 3.12 is not tested on this laptop). The code supports Python 3.12 and up (`requires-python = ">=3.12"`).

`sentence-transformers` is optional (`requirements-optional.txt`). It pulls PyTorch; install the CPU-only build to save about 4 GB.

## 12. ffmpeg

ffmpeg is needed for `extract_audio` and `hls_package`. It may be missing on a dev machine or in CI. Code must check for it (`exec.LookPath("ffmpeg")` in Go, `shutil.which("ffmpeg")` in Python) and fail with a clear error. Tests that need it must skip with the message `ffmpeg not installed`. The `api` Docker image installs ffmpeg as a separate binary. The inference service does not need the binary (PyAV decodes audio).
