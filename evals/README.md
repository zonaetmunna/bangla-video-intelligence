# evals (Python)

Eval harness. Owner: builder C. See `../docs/DESIGN.md` section 6.

```
evals/
  bvi_evals/        # Python package (normaliser twin, scoring, adapters, LLM providers)
  asr/results/      # results JSON per (model, dataset), committed
  rag/golden/       # golden questions per video
  rag/results/
  search/           # search queries
  tests/
```

## Setup

```bash
cd evals
python3.14 -m venv .venv            # already created by the scaffold
.venv/bin/pip install -r requirements.txt
.venv/bin/pytest
```

Rules:
- Tests never call a network LLM and never need an API key. Use the fake provider and the response cache (replay).
- Tests never download a dataset or a large model. Mark those runs `@pytest.mark.slow` or `@pytest.mark.network`.
- The normaliser golden cases live in `../contracts/normalize/cases.json` and are shared with the Go code.
- Heavy runs (full benchmark) go to a public Kaggle notebook (free GPU). See `../docs/ZERO-COST.md`.
