# How to run

Last checked: 28 Dec 2026 (by reading the code; not run in this check)

The short version is in the README "Quick start". This page has every step.

## 1. Tools

| Tool | Version | Needed for |
|---|---|---|
| Go | 1.27.4+ (`api/go.mod`) | API, worker, `cmd/process` |
| Python | 3.12+ (tested on 3.14) | inference service, evals, contract tests |
| Node.js | 24+ | web |
| pnpm | 12 (`corepack enable`) | web |
| ffmpeg | any recent | optional: HLS packaging and audio extraction |
| Docker + Compose | recent | optional: full stack (Postgres, Redis, MinIO) |

## 2. Get the code and install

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

Real embedding models (`BAAI/bge-m3`, `multilingual-e5-small`) also need
`services/inference/requirements-optional.txt`.

## 3. Tests (no Docker, no network, no model downloads)

```bash
make test        # contracts, Go, inference, evals, web
make lint
make smoke       # full pipeline on fake models, about 10 s
```

Smoke options: `SMOKE_VIDEO=1 make smoke` also tests HLS (needs ffmpeg).

Go integration tests need Postgres: `make test-go-integration` (starts the Docker Postgres first).

## 4. Process one lecture without Docker

```bash
# terminal 1: inference service
cd services/inference && .venv/bin/uvicorn app.main:app --port 8000

# terminal 2: run the pipeline on a file
cd api && go run ./cmd/process -in ~/lecture.mp4 -slug my-lecture -title "My lecture" \
  -asr-model fake -out /tmp/bundle
```

- `-asr-model tiny` downloads a 75 MB Whisper model for real text. Bigger models are better and slower.
- For real chapters, quiz and translation, set `LLM_PROVIDER` and its key (export them first: `set -a; . ./.env; set +a`).
- To see the result in the demo, use `-out ../web/public/demo/...` (replaces the sample lecture) and run step 5.

## 5. Web demo

```bash
cd web
pnpm dev                 # http://localhost:3000, reads web/public/demo
pnpm build:static        # static export (what GitHub Pages serves)
```

## 6. Full stack with Docker

```bash
make up          # or: docker compose up -d            (Postgres + pgvector, Redis, MinIO)
make up-app      # or: docker compose --profile app up -d --build   (+ Go API, worker, web)
docker compose --profile inference up -d --build      # + Python inference (CPU)
make down
```

- API: http://localhost:8080 (routes under `/api/v1`)
- Web: http://localhost:3000
- MinIO console: http://localhost:9001 (login: `S3_ACCESS_KEY` / `S3_SECRET_KEY`, default `minioadmin`)

Admin routes (create video, process, jobs) need `Authorization: Bearer <ADMIN_TOKEN>`.

The machine this was built on has 14 GB RAM. Start only the profiles you need.

## 7. Benchmark (free GPU)

Open `evals/notebooks/asr_benchmark.ipynb` on Kaggle (free GPU). Details: [BENCHMARK.md](BENCHMARK.md).

## Deploy

`.github/workflows/pages.yml` builds the static demo and deploys it to GitHub Pages
(https://zonaetmunna.github.io/bangla-video-intelligence/). There is no hosted API.

## Troubleshooting

- `make smoke` fails at the inference step: the venv is missing. Redo step 2.
- HLS tests skipped: ffmpeg is not installed. This is fine.
- `is docker compose up -d postgres running?` in Go tests: start Postgres (`make up`).
- Admin routes are rejected: `ADMIN_TOKEN` is empty (routes off) or the `Authorization: Bearer` header is wrong.
- Model download is slow or fails: set `ALLOW_MODEL_DOWNLOAD=0` and use `fake` models, or pre-download into `MODELS_DIR`.
- Out of memory: lower `WORKER_CONCURRENCY` and `ASR_MAX_CONCURRENCY`, use a smaller Whisper model.
