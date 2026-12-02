"""Well-known paths, so code does not depend on the current directory."""

from __future__ import annotations

from pathlib import Path

EVALS_DIR = Path(__file__).resolve().parent.parent
REPO_ROOT = EVALS_DIR.parent
CONTRACTS_DIR = REPO_ROOT / "contracts"
SCHEMAS_DIR = CONTRACTS_DIR / "schemas"
NORMALIZE_CASES = CONTRACTS_DIR / "normalize" / "cases.json"
