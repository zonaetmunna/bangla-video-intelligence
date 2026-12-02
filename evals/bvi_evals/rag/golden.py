"""RAG golden set: format and loader (docs/DESIGN.md section 6.5).

One YAML file per video: ``evals/rag/golden/<video_id>.yaml``. The file is a
list of questions::

    - id: phy01-q03
      lang: bn                  # question language: bn | en
      type: factual             # factual | why | compare | unanswerable | cross-lingual
      question: "..."
      answer: "..."             # reference answer (empty for unanswerable)
      must_include: ["..."]     # optional simple string checks
      gold_spans:               # where the answer is in the video (none for unanswerable)
        - { start_s: 312.0, end_s: 341.5 }

Spans are ``[start_s, end_s)`` in seconds, like everywhere else in the project.
"""

from __future__ import annotations

from collections.abc import Iterable
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

import yaml

from bvi_evals.rag.spans import Span

QUESTION_TYPES = ("factual", "why", "compare", "unanswerable", "cross-lingual")
LANGS = ("bn", "en")


class GoldenError(ValueError):
    """The golden file is not in the expected format."""


@dataclass(frozen=True, slots=True)
class GoldenItem:
    id: str
    video_id: str
    lang: str
    type: str
    question: str
    answer: str = ""
    must_include: tuple[str, ...] = ()
    gold_spans: tuple[Span, ...] = field(default_factory=tuple)

    @property
    def answerable(self) -> bool:
        return self.type != "unanswerable"


def _parse_item(raw: Any, video_id: str, where: str) -> GoldenItem:
    if not isinstance(raw, dict):
        raise GoldenError(f"{where}: each item must be a mapping")
    for key in ("id", "lang", "type", "question"):
        if not raw.get(key):
            raise GoldenError(f"{where}: missing '{key}'")
    item_id = str(raw["id"])
    if raw["lang"] not in LANGS:
        raise GoldenError(f"{where} ({item_id}): lang must be one of {LANGS}")
    if raw["type"] not in QUESTION_TYPES:
        raise GoldenError(f"{where} ({item_id}): type must be one of {QUESTION_TYPES}")
    spans: list[Span] = []
    for s in raw.get("gold_spans") or []:
        try:
            spans.append(Span(float(s["start_s"]), float(s["end_s"])))
        except (KeyError, TypeError, ValueError) as exc:
            raise GoldenError(f"{where} ({item_id}): bad gold span {s!r}: {exc}") from exc
    if raw["type"] == "unanswerable" and spans:
        raise GoldenError(f"{where} ({item_id}): unanswerable questions have no gold_spans")
    if raw["type"] != "unanswerable" and not spans:
        raise GoldenError(f"{where} ({item_id}): answerable questions need gold_spans")
    must = raw.get("must_include") or []
    if not isinstance(must, list):
        raise GoldenError(f"{where} ({item_id}): must_include must be a list")
    return GoldenItem(
        id=item_id,
        video_id=str(raw.get("video_id") or video_id),
        lang=str(raw["lang"]),
        type=str(raw["type"]),
        question=str(raw["question"]),
        answer=str(raw.get("answer") or ""),
        must_include=tuple(str(m) for m in must),
        gold_spans=tuple(spans),
    )


def load_golden_file(path: Path) -> list[GoldenItem]:
    data = yaml.safe_load(path.read_text(encoding="utf-8"))
    if data is None:
        return []
    if not isinstance(data, list):
        raise GoldenError(f"{path}: expected a YAML list of questions")
    return [_parse_item(raw, path.stem, f"{path}[{i}]") for i, raw in enumerate(data)]


def load_golden(paths: Iterable[Path]) -> list[GoldenItem]:
    """Load one or more files or folders (``*.yaml``). Ids must be unique."""
    items: list[GoldenItem] = []
    for p in paths:
        files = sorted(p.glob("*.yaml")) + sorted(p.glob("*.yml")) if p.is_dir() else [p]
        for f in files:
            items.extend(load_golden_file(f))
    seen: set[str] = set()
    for it in items:
        if it.id in seen:
            raise GoldenError(f"duplicate golden id {it.id!r}")
        seen.add(it.id)
    return items
