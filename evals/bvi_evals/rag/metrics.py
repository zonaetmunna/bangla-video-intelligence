"""RAG metrics (docs/DESIGN.md section 6.5). No LLM in this module.

Definitions used here:

- **Citation accuracy**: over answerable questions that were not refused, the
  share of citations whose span overlaps a gold span (with a tolerance,
  default 10 s). Unanswerable questions are covered by refusal accuracy.
- **Citation coverage**: share of answerable questions with at least one
  citation (a refusal counts as no citation).
- **Recall@k**: share of answerable questions where any of the top ``k``
  retrieved spans overlaps a gold span. Only questions with retrieval data.
- **Refusal accuracy**: share of unanswerable questions answered "not found".
- **False refusals**: share of answerable questions answered "not found".
- **must_include**: share of answerable, not refused questions whose answer
  contains every ``must_include`` string (strict normalised, so case and
  punctuation do not matter).
- **Latency p95**: 95th percentile of ``latency_ms`` (time to first token).
"""

from __future__ import annotations

import math
from collections.abc import Sequence
from dataclasses import dataclass, field
from typing import Any

from bvi_evals.normalize import normalize_strict
from bvi_evals.rag.golden import GoldenItem
from bvi_evals.rag.spans import Span, overlaps_any

DEFAULT_TOLERANCE_S = 10.0
DEFAULT_K = 8


@dataclass(frozen=True, slots=True)
class Citation:
    span: Span
    n: int | None = None
    quote: str | None = None


@dataclass(slots=True)
class Prediction:
    id: str
    answer: str
    not_found: bool
    citations: list[Citation] = field(default_factory=list)
    retrieved: list[Span] | None = None
    contexts: list[str] | None = None
    model: str | None = None
    latency_ms: float | None = None


def _span(raw: Any) -> Span:
    return Span(float(raw["start_s"]), float(raw["end_s"]))


def prediction_from_dict(raw: dict[str, Any]) -> Prediction:
    """Read one prediction row (an AskResponse plus ``id`` and optional extras)."""
    if "id" not in raw:
        raise ValueError(f"prediction row without 'id': {str(raw)[:200]}")
    cites = [Citation(_span(c), c.get("n"), c.get("quote")) for c in raw.get("citations") or []]
    retrieved = raw.get("retrieved")
    return Prediction(
        id=str(raw["id"]),
        answer=str(raw.get("answer") or ""),
        not_found=bool(raw.get("not_found", False)),
        citations=cites,
        retrieved=[_span(r) for r in retrieved] if retrieved is not None else None,
        contexts=[str(c) for c in raw["contexts"]] if raw.get("contexts") else None,
        model=raw.get("model"),
        latency_ms=raw.get("latency_ms"),
    )


def citation_hits(pred: Prediction, gold: GoldenItem, tolerance_s: float) -> tuple[int, int]:
    """(correct citations, all citations)."""
    hits = sum(1 for c in pred.citations if overlaps_any(c.span, gold.gold_spans, tolerance_s))
    return hits, len(pred.citations)


def recall_at_k(
    pred: Prediction, gold: GoldenItem, k: int, tolerance_s: float = 0.0
) -> bool | None:
    if pred.retrieved is None:
        return None
    return any(overlaps_any(s, gold.gold_spans, tolerance_s) for s in pred.retrieved[:k])


def includes_all(answer: str, must_include: Sequence[str]) -> bool:
    norm = normalize_strict(answer)
    return all(normalize_strict(m) in norm for m in must_include)


def percentile(values: Sequence[float], q: float) -> float | None:
    """Nearest-rank percentile, q in (0, 100]."""
    if not values:
        return None
    ordered = sorted(values)
    rank = max(1, math.ceil(q / 100 * len(ordered)))
    return ordered[rank - 1]


def ratio(num: int, den: int) -> float | None:
    return None if den == 0 else round(num / den, 4)
