"""Well-known paths, so code does not depend on the current directory."""

from __future__ import annotations

from pathlib import Path

EVALS_DIR = Path(__file__).resolve().parent.parent
REPO_ROOT = EVALS_DIR.parent
CONTRACTS_DIR = REPO_ROOT / "contracts"
SCHEMAS_DIR = CONTRACTS_DIR / "schemas"
NORMALIZE_CASES = CONTRACTS_DIR / "normalize" / "cases.json"
ASR_DIR = EVALS_DIR / "asr"
ASR_DATASETS_YAML = ASR_DIR / "datasets.yaml"
ASR_MODELS_YAML = ASR_DIR / "models.yaml"
ASR_RESULTS_DIR = ASR_DIR / "results"
RAG_DIR = EVALS_DIR / "rag"
RAG_GOLDEN_DIR = RAG_DIR / "golden"
RAG_RESULTS_DIR = RAG_DIR / "results"
LLM_REPLAY_DIR = EVALS_DIR / "fixtures" / "llm-replay"
