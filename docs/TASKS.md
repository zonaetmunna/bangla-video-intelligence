# Bangla Video Intelligence: Task Plan

Time: about 1.5 to 2 h on weekdays + about 4 to 6 h on weekend days. Roughly 20 to 22 h per week.
Start: early December 2026. Each task is 1 to 3 hours. See `DESIGN.md` for the details behind each task.

Rule: if a week runs late, cut scope using `DESIGN.md` section 10.2, never the "Never cut" list.

---

## Week 0: Setup and checks (3 to 4 days, about 8 h)

- [ ] Check your employment contract for side-project / IP rules. Use a personal laptop account and personal GitHub only (1 h)
- [ ] Create the GitHub repo, `LICENSE` (Apache-2.0), `NOTICE`, `.gitignore`, `.editorconfig`, gitleaks pre-commit hook (1 h)
- [ ] Monorepo layout: `apps/web`, `services/api` (Go), `services/inference` (Python), `packages/player-plugin`, `evals/`, `deploy/` (1 h)
- [ ] Licence check, write results into `docs/LICENCES.md`: whisper-large-v3-turbo, mozilla-ai/whisper-large-v3-turbo-bn, IndicConformer (accept HF gate), Silero VAD, BGE-M3, FLEURS, Common Voice, OOD-Speech, ShobdoSetu (2 h)
- [ ] Find 5 to 8 candidate CC-licensed Bangla lectures (Wikimedia Commons, archive.org, YouTube CC filter, open courseware). Record each in `evals/asr/lecture/manifest.yaml` with licence and attribution (2 h)
- [ ] Pick 1 to 2 topics for your own recorded lecture (backup if CC sources are weak) (0.5 h)
- [ ] Create free accounts, no card: Kaggle (verify phone for free GPU), Google AI Studio, GitHub Models, Groq. See `ZERO-COST.md` (1 h)

**Done when:** repo exists with licence and layout; licence table filled (no unknowns for the 3 core models); at least 3 usable lectures (about 3 h) are found.

---

## Week 1: ASR eval harness (about 20 h)

- [ ] `evals/asr/normalize`: Python normaliser (NFC, nukta forms, khanda ta, ZWJ/ZWNJ, punctuation, digits) + 40 golden cases in `cases.json` (2 h)
- [ ] `datasets.yaml` + loaders for FLEURS bn and Common Voice bn test (HF `datasets`, streaming) (2 h)
- [ ] OpenSLR 53 loader with a seeded 2,000-utterance subset; save the utterance id list in Git (1.5 h)
- [ ] `models.yaml` with pinned HF revisions; faster-whisper adapter (`language="bn"`, beam 5, temp 0) (2 h)
- [ ] Convert `mozilla-ai/whisper-large-v3-turbo-bn` to CTranslate2; test on 10 files (1.5 h)
- [ ] IndicConformer adapter (ONNX via HF remote code; NeMo only if ONNX fails). Timebox 4 h total (2 x 2 h)
- [ ] Scoring: WER/CER with `jiwer`, raw and normalised, bootstrap 95% CI, RTF, hallucination counter (2 h)
- [ ] Results JSON writer + `report.md` table generator (1 h)
- [ ] Public Kaggle notebook (free GPU): run all short-form sets, save results (2 h)
- [ ] First full short-form run on GPU; sanity-check 20 outputs by ear and eye (2 h)
- [ ] Download the chosen lectures, extract 16 kHz audio, run the best model to make draft transcripts (1.5 h)

**MVP done (week 1):** `make bench` produces a results table for 3 models x 3 short-form datasets, with CIs, from pinned model revisions. Draft transcripts exist for the lecture set.

---

## Week 2: Lecture test set, blog post, pipeline skeleton (about 22 h)

- [ ] Write `evals/asr/lecture/GUIDELINES.md` (code-switching, numbers, fillers, `[inaudible]`) (1 h)
- [ ] Hand-correct lecture transcripts, about 3 h of audio (split into sessions of 2 h; plan for about 10 h total)
- [ ] Second check on 10% of segments; record the disagreement rate (1 h)
- [ ] Long-form run: VAD (Silero) + chunker (15 to 30 s, cut at silence) in Python harness; WER on whole files; English-word WER (2 h)
- [ ] Publish BVI-Lecture-bn transcripts + manifest on GitHub and Hugging Face Datasets (CC-BY-4.0, no audio unless licence allows) (1 h)
- [ ] **Blog post:** "Benchmarking Bangla ASR on real lectures" (problem, related work: Bengali-Loop, ShobdoSetu; method, normalisation, table, error examples, cost, limits). Publish on your blog + dev.to, share on LinkedIn (3 h)
- [ ] Go module: chi API skeleton, config, `slog`, `/healthz`, goose migrations for `videos`, `jobs`, `job_steps`, `artifacts` (2 h)
- [ ] Docker Compose: postgres (pgvector), redis, minio, api, worker, asynqmon (1.5 h)

**MVP done (week 2):** blog post is live with the results table and a link to the repo. The lecture test set is public. `docker compose up` starts the API, DB, Redis and MinIO.

---

## Week 3: Pipeline end to end, player (about 22 h)

- [ ] Python inference service (FastAPI): `/vad`, `/transcribe`, `/embed`, reusing harness adapters; CPU and GPU Dockerfiles (2.5 h)
- [ ] Upload flow: `POST /videos` with `Idempotency-Key`, presigned PUT to MinIO, `ffprobe` validation (2 h)
- [ ] Asynq tasks + step runner with idempotency keys, artifact cache, retries, job state machine (3 h)
- [ ] Steps: `extract_audio`, `vad`, `chunk`, `asr` (call inference service) (2 h)
- [ ] Go normaliser (port) + shared golden tests from `cases.json`; `align` + WebVTT writer with property tests (2.5 h)
- [ ] `hls_package` (ffmpeg CMAF, 360p + 720p) + versioned `manifest_update` with subtitle `EXT-X-MEDIA` (2.5 h)
- [ ] Next.js app: video list + watch page with Shaka, Bangla subtitle track (2 h)
- [ ] `packages/player-plugin`: core (transcript list, highlight current line, click to seek, keyboard support) + Shaka adapter; use it in the web app (3 h)
- [ ] Process the first demo lecture end to end on the rented GPU; fix bugs (2 h)

**MVP done (week 3):** upload a lecture, and a few minutes later watch it in the web app with Bangla subtitles from HLS and a clickable transcript that seeks the player.

---

## Week 4: Search, ask, chapters, evals in CI (about 22 h)

- [ ] Migrations: `transcripts`, `segments` (tsv + trigram), `transcript_chunks` (pgvector HNSW), `chapters`, `qa_log`, `cost_ledger` (1.5 h)
- [ ] `embed` step (45 to 60 s windows, 15 s overlap) + `index` step (1.5 h)
- [ ] `GET /search` with RRF fusion; search UI with result clicks that seek (2.5 h)
- [ ] LLM provider interface (Anthropic, OpenAI, OpenAI-compatible, fake) + cost logging + budget guard (2.5 h)
- [ ] `POST /videos/{id}/ask` with SSE, "not found" threshold, citation validation; Ask panel with citation buttons (3 h)
- [ ] `chapters` step with JSON validation and snapping; chapter list in the plugin (2 h)
- [ ] RAG golden set: 12 to 15 questions per lecture, about 60 total, with gold spans (3 h)
- [ ] `evals/rag/run.py`: recall@8, citation accuracy, coverage, refusal accuracy, LLM-judge faithfulness; hand-check 20 judge calls (2.5 h)
- [ ] GitHub Actions: `ci.yml` (lint, unit, integration), `evals-retrieval.yml` on every PR, `evals-rag.yml` on label / nightly (2.5 h)

**MVP done (week 4):** search and "ask" work on 3+ lectures with clickable timestamp citations. Chapters show in the player. Retrieval evals run on every PR; RAG evals produce a results table.

---

## Week 5: Translation, quiz, deploy, polish (about 20 h)

- [ ] `translate` step (batched cues, keep times) + English track in the manifest (2 h)
- [ ] Quiz generation endpoint + simple quiz UI with "watch the source" links (2 h)
- [ ] OpenTelemetry: Go + Python traces, Asynq trace propagation, Jaeger in Compose; basic metrics (2.5 h)
- [ ] Security pass: rate limits, URL allow-list + SSRF block, upload limits, prompt-injection test lecture (2 h)
- [ ] Deploy the static demo (precomputed subtitles, chapters, search index) on GitHub Pages or Vercel Hobby; record a video of the full Docker Compose stack running locally. No VPS, no R2.
- [ ] Playwright e2e tests (player loads, subtitle track, click to seek, ask returns citations) (2 h)
- [ ] Accessibility check: keyboard only, screen reader on transcript, contrast, `lang` attributes (1.5 h)
- [ ] README: demo GIF, results tables (ASR + RAG), architecture diagram, quick start, credits (bytx, Chitralekha, Bengali-Loop) (2 h)
- [ ] 2-minute demo video + second short post ("Ask a Bangla lecture: RAG with timestamp citations and evals") (2 h)
- [ ] Optional: hls.js and Video.js adapters for the plugin; publish the plugin to npm (2 h)

**MVP done (week 5 / project done):** public demo URL works without sign-up; README shows both eval tables; CI is green; demo video and two posts are published; the project is on your CV and LinkedIn.

---

## Stretch (only after week 5)

- [ ] MCP server: `search_lectures`, `get_transcript`, `generate_quiz`
- [ ] Transcript editor in the UI (`PATCH` segments, re-embed range)
- [ ] Speaker diarization
- [ ] Rust (axum + sqlx) search service as a performance comparison
- [ ] Expo mobile player using the plugin core
