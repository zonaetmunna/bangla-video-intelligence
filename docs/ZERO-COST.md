# Bangla Video Intelligence: zero-cost plan ($0)

**Rule: this project must cost $0.** No paid GPU, no paid API, no credit card, no paid hosting. This file overrides any cost or provider choice in `DESIGN.md` and `TASKS.md`.

> Free tiers change often. Check each one's current limits on the day you sign up, and never add a credit card.

## Your machine
Ryzen 5 7540U (12 threads), 14 GB RAM, no NVIDIA GPU. Good for: the Go API, workers, Postgres in Docker, ffmpeg, embeddings (BGE-M3 on CPU), and **small ASR runs** with faster-whisper on CPU (int8). Large models on CPU are slow, so let them run overnight.

## What replaces each paid part

| Part | Paid plan in DESIGN.md | $0 replacement |
|---|---|---|
| GPU for ASR benchmark | Modal / RunPod | **Kaggle Notebooks** (free GPU, weekly quota, phone verification, no card) and **Google Colab free** (T4, session limits). Bonus: a **public Kaggle notebook makes the benchmark reproducible** for anyone. |
| ASR for the demo videos | Rented GPU | Run **once, offline** (Kaggle or laptop overnight) and store the results. The demo never runs ASR live. |
| LLM (chapters, quiz, translation, "ask") | Claude / OpenAI | **Free API tiers, no card:** Google AI Studio (Gemini Flash free tier), GitHub Models, Groq free tier. **Ollama** with a small model on the laptop for development. Generate chapters and quizzes **once** and store them. |
| Embeddings | API | **BGE-M3 (or multilingual-e5) locally on CPU**. Done once per video. |
| Video storage + HLS | Cloudflare R2 | **GitHub Pages** (static files; keep the total size small: 3–5 short CC lectures, 480p/720p) or a **Hugging Face dataset/Space** repo. R2 needs a card, so don't use it. |
| Demo website | VPS | **Static site**: Next.js export with the Shaka player, subtitles, chapters and transcript, on GitHub Pages / Vercel Hobby / Cloudflare Pages. |
| Search in the demo | Postgres + pgvector server | **In the browser**: a precomputed index (keyword search with MiniSearch/Orama + precomputed embeddings for semantic search). No server needed. |
| "Ask the lecture" live | API server | A tiny **free serverless function** (Cloudflare Workers or Vercel free tier) calling a free LLM tier, with a strict rate limit. Or show **pre-answered example questions** if limits are a problem. |
| Full self-host stack | VPS | **Docker Compose** (Go API, Asynq, Postgres, Redis, MinIO, Python worker): anyone runs it on their own machine. You demo it in a recorded video, not a paid server. |
| CI evals | GitHub Actions | Free for **public** repos. Run RAG evals on a small golden set with cached LLM answers. |

## The demo becomes "static + precomputed"
1. Process the demo lectures offline (Kaggle GPU or laptop).
2. Commit the outputs: WebVTT subtitles, chapters JSON, transcript JSON, search index, quiz JSON.
3. The website just reads those files. It costs nothing to serve.
4. The Go + Python stack is what self-hosters run; your demo video shows it working.

## Changes to TASKS.md
- Week 0: accounts on **Kaggle** (verify phone for GPU), Google AI Studio, GitHub Models, Groq. No Modal, RunPod or Cloudflare R2. No card anywhere.
- Week 1–2: the benchmark runs in a **public Kaggle notebook**.
- Week 4: deploy the **static demo** (GitHub Pages or Vercel Hobby) + a recorded video of the full self-host stack. No VPS.
