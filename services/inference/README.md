# services/inference (Python)

FastAPI service for speech recognition (ASR) and embeddings. Owner: builder A.
Contract: `../../contracts/openapi/inference.yaml`. Licence: Apache-2.0.

It runs on CPU and costs nothing. Every test uses fake models, so tests need no network, no
API key and no model download.

## Endpoints

| Method | Path | What |
|---|---|---|
| GET | `/health` | Status, device, ffmpeg on PATH, accepted ASR and embedding model ids |
| POST | `/asr` | Audio (multipart `file`, or JSON with `audio_url`) to segments |
| POST | `/embed` | 1 to 128 texts to vectors |
| POST | `/vad` | Not done yet: returns 501. The Go `chunk` step uses fixed 30 s windows |

Errors are `application/problem+json` with a stable `code`: `invalid_input` (400),
`payload_too_large` (413), `unsupported_media` (415), `not_implemented` (501),
`model_unavailable` (503), `upstream_error` (503, the `audio_url` could not be fetched).

### POST /asr

```bash
# upload
curl -F file=@lecture.wav -F model=fake -F offset_s=30 localhost:8000/asr
# URL (for example a MinIO presigned URL)
curl -H 'content-type: application/json' \
  -d '{"audio_url": "http://minio:9000/bvi/audio/abc.flac", "model": "tiny"}' localhost:8000/asr
```

Options (form fields or JSON keys): `model` (default `fake`), `language` (`bn` or `en`),
`beam_size` (1 to 10, default 5), `temperature` (default 0), `word_timestamps`, `offset_s`.
Two extra options are not in the contract yet: `vad_filter` (faster-whisper's built-in
Silero VAD) and `chunk_s` (force long-audio chunking with this window size).

The response segments follow `transcript.schema.json#/$defs/Segment`: sorted, no overlaps,
`idx` 0, 1, 2, ..., times rounded to milliseconds, display text normalised, `text_norm` in
strict form, and `lang` set per line (`bn`, `en` or `mixed`).

### ASR models

| Model id | Backend | Notes |
|---|---|---|
| `fake` | `FakeAsr` | Contract fake: a segment every 5 s, text `নমুনা বাক্য {n}`. Reads only the duration |
| `tiny`, `small`, `openai/whisper-large-v3-turbo` | faster-whisper | Downloaded on first use into `MODELS_DIR`. `openai/whisper-*` ids map to faster-whisper names |
| `mozilla-ai/whisper-large-v3-turbo-bn` | faster-whisper | Not in CTranslate2 format. Convert it once into `MODELS_DIR/ct2/mozilla-ai__whisper-large-v3-turbo-bn` (see below) |
| ids in `ASR_INDIC_MODELS` | `IndicConformerAsr` | Stub (returns 503). TODO week 2 |

Convert a Hugging Face Whisper model (needs `transformers` and `torch`, so do it once, on
Kaggle or in a separate venv):

```bash
ct2-transformers-converter --model mozilla-ai/whisper-large-v3-turbo-bn \
  --output_dir models/ct2/mozilla-ai__whisper-large-v3-turbo-bn --quantization int8
```

Decoding follows DESIGN.md section 6.3: language forced (no auto-detect), beam 5,
temperature 0, no previous-text conditioning.

**Add a new ASR engine:** write a class with `model_id`, `max_input_s`, `model_revision` and
`transcribe(clip, options) -> list[RawSegment]` (see `app/asr/base.py`), then register it in
`app/asr/registry.py`.

### Long audio

A backend with `max_input_s` (IndicConformer: 30 s) gets the audio in overlapping windows
(`ASR_CHUNK_S`, default 30 s, with `ASR_CHUNK_OVERLAP_S`, default 5 s). The results are
merged in `app/chunking.py`: each segment belongs to the window that holds its midpoint, the
cut is the middle of the overlap, overlaps are clipped, and the same words heard twice are
dropped. faster-whisper handles long audio itself, so it is only chunked when the request
sets `chunk_s`.

### POST /embed

```bash
curl -H 'content-type: application/json' -d '{"texts": ["আজ আমরা loop শিখব"]}' localhost:8000/embed
```

| Model id | Notes |
|---|---|
| `fake-hash-64` (default) | Deterministic SHA-256 based, 64 dims, CONTRACTS.md section 6. Same vectors in Go |
| `BAAI/bge-m3`, `intfloat/multilingual-e5-small` | Optional. Needs `requirements-optional.txt` (CPU-only PyTorch). e5 gets the `query: ` / `passage: ` prefix from `kind` |

Without sentence-transformers, real models return 503 `model_unavailable`.

## Shared Bangla text package

`libs/bvi-text` (`import bvi_text`) holds the normaliser and the WebVTT writer. It has no
dependencies and is shared with `evals/`. See `libs/bvi-text/README.md` for the rules and
how the eval harness imports it.

## Audio

16-bit PCM WAV is read with the standard library. Other formats (FLAC, MP3, MP4, ...) are
decoded with PyAV, which comes with faster-whisper and has its own FFmpeg libraries. The
service does not need the `ffmpeg` binary; `/health` still reports whether it is on PATH.

Note: we do not use `faster_whisper.audio.decode_audio`, because faster-whisper 1.2.1 calls
`av.open(..., metadata_errors=...)`, which PyAV 19 removed.

## Setup and tests

```bash
cd services/inference
python3.14 -m venv .venv            # already created by the scaffold
.venv/bin/pip install -r requirements.txt   # also installs libs/bvi-text (needed by uvicorn)
.venv/bin/pytest                    # fast tests only (no model downloads), under 2 s
.venv/bin/pytest -m slow            # downloads whisper tiny (about 75 MB) and runs it
.venv/bin/ruff check . && .venv/bin/ruff format --check .
.venv/bin/uvicorn app.main:app --reload --port 8000
```

Rules for tests:

- Use the `fake` ASR model and the `fake-hash-64` embedder, or `ScriptedAsr` for custom
  output. The test settings set `allow_download=False`, so a real model can never download.
- Mark tests that download a model with `@pytest.mark.slow`. They do not run by default.
- ffmpeg may be missing. Mark tests that need it with `@pytest.mark.ffmpeg` and
  `@pytest.mark.skipif(not ffmpeg_available(), reason="ffmpeg not installed")`.

## Settings

All settings are environment variables. See `.env.example`. The most important ones:
`MODELS_DIR`, `ALLOW_MODEL_DOWNLOAD`, `ASR_COMPUTE_TYPE` (int8), `ASR_MAX_CONCURRENCY`
(default 1, because RAM is small), `MAX_UPLOAD_MB`, `AUDIO_URL_ALLOWED_HOSTS`.

## Docker

```bash
docker compose --profile inference up --build
```

The image is `python:3.12-slim` with CPU-only packages (no CUDA, no PyTorch). It installs
`requirements-runtime.txt` and `libs/bvi-text`. Models are not baked in; they go to the
`/models` volume on first use.

## Layout

```
app/
  main.py            FastAPI app and routes (create_app)
  config.py          settings from environment variables
  errors.py          problem+json errors
  audio.py           WAV / PyAV loading, 16 kHz mono
  audio_input.py     save upload or download audio_url (size limit, host allow-list)
  chunking.py        long-audio windows and merging
  schemas.py         request and response models
  asr/               base interface, fake, faster-whisper, IndicConformer stub, registry, service
  embed/             base interface, fake-hash-64, sentence-transformers, registry
libs/bvi-text/       shared normaliser + WebVTT writer (installable package)
tests/               pytest, no network
```
