# services/inference (Python)

FastAPI service for ASR (faster-whisper) and embeddings. Owner: builder A.
Contract: `../../contracts/openapi/inference.yaml`.

## Setup

```bash
cd services/inference
python3.14 -m venv .venv            # already created by the scaffold
.venv/bin/pip install -r requirements.txt
.venv/bin/pytest                    # fast tests only (no model downloads)
.venv/bin/uvicorn app.main:app --reload --port 8000
```

Rules:
- The `fake` ASR model and the `fake-hash-64` embedder must always work, with no download. Tests use only these.
- Real models load lazily and are cached in `MODELS_DIR` (default `./models`, git-ignored).
- Mark tests that download a model with `@pytest.mark.slow`. They do not run by default.
- ffmpeg may be missing. Check `ffmpeg_available()` and skip with `pytest.mark.skipif(not ffmpeg_available(), reason="ffmpeg not installed")`.
- Optional real embeddings: see `requirements-optional.txt` (CPU-only PyTorch).
