# Benchmark: Bangla lecture ASR + RAG

> **RESULTS: NOT RUN YET.** Every number in the tables below is a placeholder. Do not quote them.
> This file explains how the benchmark will be run, so anyone can repeat it for $0.

The harness lives in `evals/` (see `evals/README.md` for every command and option). The scoring
rules are fixed **before** any model is run, so the numbers cannot be tuned to look good.

## 1. What we measure

### ASR

| Metric | How |
|---|---|
| WER, CER (normalised) | Corpus level. Both sides go through the strict Bangla normaliser (`contracts/normalize/cases.json` holds the shared golden cases) |
| WER, CER (raw) | Only spaces collapsed, to show the effect of normalisation |
| English-word WER | Words in Latin script inside Bangla speech (code-switching), scored on their own |
| 95% CI | Bootstrap, 1,000 resamples by utterance, fixed seed |
| Hallucinations | Output more than 2x the reference length, or an n-gram repeated 4+ times in a row |
| RTF | Processing time / audio time, with the hardware written next to it |

A failed utterance counts as an empty output (all deletions), so a model that crashes never looks
better.

### RAG ("ask the lecture")

Citation accuracy, citation coverage, recall@8, refusal accuracy, false refusal rate, faithfulness
(LLM judge, prompt `faithfulness-v1`) and latency p95. Targets are in `evals/README.md`.

## 2. Models and datasets

| Model | Notes |
|---|---|
| `openai/whisper-large-v3-turbo` | Zero-shot baseline |
| `mozilla-ai/whisper-large-v3-turbo-bn` | Bangla fine-tune. Trained on Common Voice bn train, so CV test is in-domain for it: say so next to its CV number |
| Whisper `small` | The CPU-only self-host option |
| AI4Bharat IndicConformer | Only if the ONNX path works (timeboxed) |

Pin every model by its Hugging Face commit before publishing (`evals/asr/models.yaml`, now
`TODO-pin-hf-commit`).

| Dataset | Source | Notes |
|---|---|---|
| FLEURS bn (test) | Hugging Face, streamed | Read speech |
| Common Voice bn (test) | Download from Mozilla, use `cv-local:<dir>` | Read speech. Mozilla no longer serves it on the Hub, as far as we know |
| BVI-Lecture-bn | Our own: 3 to 5 CC-licensed lectures, hand-checked | **Does not exist yet.** The real goal of this benchmark |

Same decoding for every Whisper model: language `bn`, beam 5, temperature 0, no previous-text
conditioning.

## 3. How to run it on Kaggle (free GPU)

1. Make a Kaggle account and verify your phone number (needed for GPU; no card).
2. Push this repo to a **public** GitHub repo. The notebook clones it. (Or upload the repo as a
   private Kaggle dataset and change the clone cell to copy it from `/kaggle/input/`.)
3. In Kaggle: **Create > New notebook > File > Import notebook**, and pick
   `evals/notebooks/asr_benchmark.ipynb`.
4. **Settings > Accelerator > GPU T4 x2** (or P100), and **Settings > Internet > On**.
5. In the first code cell, set `REPO_URL` to your repo, and choose `MODELS`, `DATASETS` and `LIMIT`.
   Start with `LIMIT = 200` to check that everything works, then set `LIMIT = None`.
6. **Run all.** Each (model, dataset) pair writes `results/<model>__<dataset>.json`; the last cells
   write `report.md` and `bvi-asr-results.zip`.
7. Download the zip from the **Output** tab. Copy the JSON files to `evals/asr/results/` and run:

   ```bash
   python -m evals asr report --ci     # rebuilds the Markdown table from all results files
   ```

8. Paste the table into section 5 below, with the date, the model commits and the hardware. Then
   update `web/public/demo/bench.json` (set `"status": "final"`), so the demo shows the numbers.

To use the Bangla fine-tune, uncomment the conversion cell in the notebook first (it makes a
CTranslate2 copy for faster-whisper). Check the model card licence before you publish results.

### On the laptop (CPU, small runs only)

```bash
cd evals
.venv/bin/python -m bvi_evals asr run --dataset lecture:asr/lecture/data \
    --backend http --url http://localhost:8000 --model small --limit 20
```

`--backend http` sends audio to the inference service, the same code path as the product. Large
models on CPU are slow: run them overnight, one at a time (14 GB RAM).

## 4. RAG evals

1. Write the golden questions: `evals/rag/golden/<video_id>.yaml` (12 to 15 per lecture, with gold
   time spans and some questions the lecture cannot answer).
2. Get answers from the Go API: `python -m evals rag ask --golden evals/rag/golden --api-url http://localhost:8080 --out preds.jsonl`
3. Score them: `python -m evals rag run --golden evals/rag/golden --predictions preds.jsonl --judge llm --llm-provider groq`
4. The first time, add `--replay record` to record the judge's LLM answers. Commit them under
   `evals/fixtures/llm-replay/`; CI then runs with `--replay replay` (no network, no key).

## 5. Results

> **NOT RUN YET.** Placeholders only. Last updated: 2026-12-02.

### ASR (normalised WER / CER, %, 95% CI)

| Model | FLEURS bn | Common Voice bn | BVI-Lecture-bn | English-word WER (lectures) | RTF (hardware) |
|---|---|---|---|---|---|
| whisper-large-v3-turbo | not run | not run | not run | not run | not run |
| whisper-large-v3-turbo-bn | not run | not run (in-domain) | not run | not run | not run |
| whisper-small | not run | not run | not run | not run | not run |
| IndicConformer | not run | not run | not run | not run | not run |

### RAG (lecture Q&A)

| Setup | Citation accuracy | Coverage | Recall@8 | Refusal accuracy | Faithfulness | p95 latency |
|---|---|---|---|---|---|---|
| BGE-M3 + hybrid search + free-tier LLM | not run | not run | not run | not run | not run | not run |

## 6. Known limits of this benchmark

- With 3 to 5 lectures, the confidence intervals will be wide. We will say so next to the table.
- The Bangla fine-tune saw Common Voice train data, so its CV number is not a fair comparison.
- The LLM judge is checked by hand on 20 calls before its faithfulness number is published.
- The normaliser splits decimals (`3.14` becomes `৩ ১৪`) and removes `%`. The transcription
  guidelines say to write numbers as spoken, so this should matter little, but check the error
  examples.
