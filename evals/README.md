# evals (Python)

The eval harness. Owner: builder C. See `../docs/DESIGN.md` section 6.

It does three things:

1. **ASR benchmark.** Fair WER and CER for Bangla, with English (code-switched) words scored on their own.
2. **RAG evals.** Citation accuracy, coverage, refusals and answer faithfulness for "ask the lecture".
3. **The Bangla normaliser** (Python twin of the Go one), with shared golden cases.

Everything runs at $0. Tests never download data or models and never call a network LLM.

## Layout

```
evals/
  __main__.py            # lets you run "python -m evals" from the repo root
  bvi_evals/             # the Python package
    normalize.py         # Bangla normaliser (display and strict modes)
    align.py             # Levenshtein alignment (rapidfuzz, with a pure-Python fallback)
    textlang.py          # is a token Bangla or English? (by script)
    asr/                 # data loaders, backends, scoring, runner, report table
    llm/                 # LLM provider interface, free providers, replay cache
    rag/                 # golden set, spans, metrics, judges, runner, API client
    cli.py
  asr/
    datasets.yaml        # test sets (licence, source, fields)
    models.yaml          # models and decoding settings
    lecture/             # our lecture test set goes here (see format below)
    results/             # results JSON, one per (model, dataset), committed
  rag/golden/            # golden questions, one YAML file per video
  rag/results/
  fixtures/llm-replay/   # recorded LLM answers used by CI evals
  notebooks/
    asr_benchmark.ipynb  # Kaggle notebook (free GPU)
    make_notebook.py     # writes the notebook; edit this, not the .ipynb
  tests/
```

## Setup

```bash
cd evals
python3.14 -m venv .venv            # already created by the scaffold
.venv/bin/pip install -r requirements.txt
.venv/bin/pytest                    # about 300 tests, under 1 second
.venv/bin/ruff check . && .venv/bin/ruff format --check .
```

Optional extras:

- `requirements-bench.txt`: the `datasets` package, for Hugging Face test sets. Use it on Kaggle.
- `requirements-optional.txt`: real embeddings (large; not needed for these evals).

## Command line

Run from the repo root with `python -m evals ...`, or from `evals/` with `python -m bvi_evals ...`.

```bash
# ASR: transcribe a test set and score it
python -m evals asr run --dataset lecture:evals/asr/lecture/data --backend fake
python -m evals asr run --dataset fleurs-bn --backend faster-whisper --model large-v3-turbo --limit 200
python -m evals asr run --dataset cv-local:/data/cv-bn --backend http --url http://localhost:8000 --model tiny

# ASR: score transcripts you already have (JSONL lines: {"id", "ref", "hyp"})
python -m evals asr score --pairs hyps.jsonl --model my-model --label bvi-lecture

# ASR: build the Markdown table from all results files
python -m evals asr report --ci

# RAG: get answers from the Go API, then score them
python -m evals rag ask --golden evals/rag/golden --api-url http://localhost:8080 --out preds.jsonl
python -m evals rag run --golden evals/rag/golden --predictions preds.jsonl \
    --transcript web/public/demo/<video-id>/transcript.bn.json --judge llm --llm-provider groq

# RAG: try the metrics now on the test fixtures (no API, no LLM, no key)
python -m evals rag run --golden evals/tests/fixtures/rag/demo01.yaml \
    --predictions evals/tests/fixtures/rag/predictions.jsonl \
    --transcript evals/tests/fixtures/rag/transcript.demo01.json --judge fake --out /tmp/rag-demo

# Normaliser
python -m evals normalize "আমি Function-টা 3 বার কল করলাম।"     # -> আমি function টা ৩ বার কল করলাম
```

### ASR backends

| `--backend` | What it does | Download? |
|---|---|---|
| `fake` | The contract fake model (`docs/CONTRACTS.md` section 6). For tests and dry runs | No |
| `http` | Calls the inference service `POST /asr`. The same code path as the product | Whatever the service loads |
| `faster-whisper` | Runs Whisper in this process. Use it on Kaggle | Yes, the model |

All Whisper runs use: language `bn`, beam 5, temperature 0, no previous-text conditioning.
Use `--model-label` to give a model a short name in the table.

### ASR datasets

| `--dataset` | What |
|---|---|
| `lecture:<dir>` | Our hand-checked lecture set (format below) |
| `cv-local:<dir>` | Common Voice unpacked on disk (`test.tsv` + `clips/`) |
| `fleurs-bn` | FLEURS Bangla test split from Hugging Face (needs `requirements-bench.txt`) |
| `bvi-lecture` | Same as `lecture:evals/asr/lecture/data` |

As far as we know, Mozilla no longer serves Common Voice on Hugging Face, so download the Bangla
release from Mozilla and use `cv-local:`.

### Lecture test set format

One folder per lecture, or flat pairs. Both can be mixed.

```
asr/lecture/data/
  manifest.yaml            # licence, author, attribution, url, sha256 (ignored by the loader)
  phy01/
    audio.flac             # or .wav, .mp3, .ogg, .opus, .m4a, .webm
    reference.txt          # hand-checked text, or reference.json in transcript.json shape
  cs02.wav                 # flat layout: <id>.<audio ext> + <id>.txt
  cs02.txt
```

Audio is not committed unless its licence allows it. WAV duration uses the standard library;
other formats use PyAV (comes with faster-whisper). No ffmpeg binary is needed.

## How we score ASR (the fairness rules)

- **Strict normalisation on both sides** before WER and CER (`bvi_evals/normalize.py`, rules in
  `docs/DESIGN.md` section 3.2). We also report **raw** WER and CER (only spaces collapsed), so you can
  see the effect of normalisation.
- **Corpus WER** = all errors / all reference words. Not a mean of per-utterance WERs.
- **CER** counts Unicode code points after NFC, including single spaces (the same as jiwer).
- **Code-switching.** Each word is tagged `bn` (Bengali script), `en` (Latin script) or `other`.
  Hits, substitutions and deletions count for the language of the reference word. Insertions count
  for the language of the inserted word. `wer_by_lang.en` is the "English words in Bangla speech"
  number.
- **95% bootstrap CI** (1,000 resamples by utterance, fixed seed). With only 3 to 5 long lectures the
  CI is wide; say so in the report.
- **Hallucinations:** an output more than 2x longer than the reference, or one n-gram (n up to 4)
  repeated 4 or more times in a row.
- **RTF** = processing time / audio time, only when every utterance has both.
- A failed utterance is scored as an **empty output** (all deletions) and listed under `failed`, so a
  crashing model never looks better.
- A whole lecture (30k words) is aligned in about 4 seconds with rapidfuzz.

Each run writes `asr/results/<model>__<dataset>.json` with the settings, git commit, hardware,
corpus metrics and every utterance (reference, output, normalised forms, counts).

## Normaliser golden cases

`tests/fixtures/normalize/cases.json` has 41 hand-written cases (display and strict output for each
input). They follow `contracts/normalize/cases.schema.json`. The shared file
`contracts/normalize/cases.json` has these 41 plus the 24 cases from `bvi_text` (65 in total). The Go
normaliser, this one and `bvi_text` (inference) all pass every case. The tests here run both files.

Three rules were aligned with `bvi_text`: the soft hyphen, word joiner and LRM/RLM marks are removed
in both modes; `|` counts as a dari (punctuation) in strict mode; and NFC runs again at the end, so
removing a ZWJ inside a vowel sign gives the composed vowel sign.

Choices worth knowing:

- Nukta letters (`য়`, `ড়`, `ঢ়`) become **base letter + nukta**, because that is what NFC gives.
  So the output is always NFC and the normaliser is idempotent.
- In strict mode, punctuation becomes a space (`API-টা` becomes `api টা`). `%` is Unicode punctuation,
  so it is removed. A decimal point splits a number (`3.14` becomes `৩ ১৪`). The transcription
  guidelines say to write numbers and symbols as spoken, so this matters little.

## RAG evals

### Golden set format

One file per video: `rag/golden/<video_id>.yaml`.

```yaml
- id: phy01-q03
  lang: bn                    # question language: bn | en
  type: factual               # factual | why | compare | unanswerable | cross-lingual
  question: "নিউটনের দ্বিতীয় সূত্রে বল কীসের সমানুপাতিক?"
  answer: "ভরবেগের পরিবর্তনের হারের"
  must_include: ["ভরবেগ"]     # optional
  gold_spans:                 # [start_s, end_s) in seconds; none for unanswerable
    - { start_s: 312.0, end_s: 341.5 }
```

### Predictions format

JSONL, one line per question: an `AskResponse` from the API (`contracts/openapi/api.yaml`) plus `id`.
Optional extras: `retrieved` (ranked spans, for recall@k), `contexts` (the cited text), `latency_ms`.

```json
{"id": "phy01-q03", "answer": "... [1]", "not_found": false, "citations": [{"n": 1, "start_s": 315, "end_s": 330}], "model": "fake"}
```

### Metrics

| Metric | Meaning | Target |
|---|---|---|
| Citation accuracy | Citations that overlap a gold span (10 s tolerance), on answered answerable questions | 80% or more |
| Citation coverage | Answerable questions with at least one citation | 95% or more |
| Recall@8 | A top-8 retrieved span overlaps a gold span (only rows with `retrieved`) | 90% or more |
| Refusal accuracy | Unanswerable questions answered "not found" | 85% or more |
| False refusal rate | Answerable questions answered "not found" | low |
| must_include rate | Answer contains every `must_include` string (after strict normalising) | |
| Faithfulness | Judge splits the answer into claims; supported / total; mean over answers | 90% or more |
| Latency p95 | From `latency_ms` | under 3 s |

Spans are `[start, end)`, so `[0, 10)` and `[10, 20)` do not overlap.

### Judges and LLM providers

- `--judge fake`: a word-overlap rule. Deterministic, no model. Good for CI plumbing, **not** a real
  faithfulness score.
- `--judge llm`: an LLM judge. Providers: `ollama` (local), `gemini`, `github`, `groq`, `openai_compatible`.
  All of them use the OpenAI chat format. Set `LLM_PROVIDER`, `LLM_MODEL`, `LLM_BASE_URL`, `LLM_API_KEY`
  (or `GEMINI_API_KEY`, `GROQ_API_KEY`, `GITHUB_TOKEN`). Never commit keys. The default model names in
  `bvi_evals/llm/factory.py` are a guess; check what each free tier offers today.
- **Replay cache** (`--replay`): `auto` (default: use a recorded answer if there is one, else call and
  record), `replay` (never call; a missing answer is an error; use this in CI), `record`, `off`.
  Recordings go to `fixtures/llm-replay/<key>.json`; the key is defined in `docs/CONTRACTS.md` section 10.
- The judge prompt is versioned (`faithfulness-v1`). A changed prompt gets a new version, so old
  recordings are not reused by mistake.

`rag run` exits with code 1 if any judge call failed, so CI notices a missing recording.

## Kaggle notebook

`notebooks/asr_benchmark.ipynb` runs the benchmark on a free Kaggle GPU:

1. Turn on **GPU** and **Internet** in the notebook settings.
2. Set `REPO_URL`, `MODELS`, `DATASETS` and `LIMIT` in the first code cell.
3. Run all. Download `results/` and `report.md` from the Output tab and commit them under `asr/`.

To change the notebook, edit `notebooks/make_notebook.py` and run it. A test checks that the two match.

## Rules

- Tests never call a network LLM and never need an API key. Use the fake provider and replay.
- Tests never download a dataset or a model. Mark those tests `@pytest.mark.slow` and
  `@pytest.mark.network`; they are skipped by default.
- Heavy runs (full benchmark) go to the Kaggle notebook. See `../docs/ZERO-COST.md`.

## Known limits

- The Hugging Face loaders are not tested against the real Hub here (no downloads in tests).
  The FLEURS Parquet branch and the Common Voice Hub id are marked `[unverified]` in `datasets.yaml`.
- OpenSLR 53 (2,000-utterance seeded subset) has no loader yet.
- Long-form VAD and chunking for whole lectures is not in the harness yet. Today a lecture is sent as
  one file, and the backend (faster-whisper or the inference service) does its own chunking.
- Retrieval-only evals (`search/queries.yaml`) are not written yet.
