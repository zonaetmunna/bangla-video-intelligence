"""Score RAG predictions against a golden set and write results."""

from __future__ import annotations

import json
from collections.abc import Mapping, Sequence
from datetime import UTC, datetime
from pathlib import Path
from typing import Any

from bvi_evals.asr.runner import git_sha
from bvi_evals.rag.golden import GoldenItem
from bvi_evals.rag.judge import FaithfulnessJudge, JudgeError, JudgeInput
from bvi_evals.rag.metrics import (
    DEFAULT_K,
    DEFAULT_TOLERANCE_S,
    Prediction,
    citation_hits,
    includes_all,
    percentile,
    ratio,
    recall_at_k,
)
from bvi_evals.rag.spans import Span, overlaps

RESULT_SCHEMA = "bvi-rag-result"
RESULT_SCHEMA_VERSION = "1.0"

# video_id -> transcript segments (contract shape: start_s, end_s, text)
Transcripts = Mapping[str, Sequence[Mapping[str, Any]]]


def load_transcript(path: Path) -> tuple[str, list[dict[str, Any]]]:
    data = json.loads(path.read_text(encoding="utf-8"))
    return str(data["video_id"]), list(data["segments"])


def cited_contexts(pred: Prediction, video_id: str, transcripts: Transcripts) -> list[str]:
    """The text the answer cites. Order of preference:

    1. ``contexts`` given in the prediction row,
    2. the citation ``quote`` fields,
    3. transcript segments that overlap each cited span.
    """
    if pred.contexts:
        return list(pred.contexts)
    quotes = [c.quote for c in pred.citations if c.quote]
    if quotes and len(quotes) == len(pred.citations):
        return quotes
    segments = transcripts.get(video_id, [])
    out: list[str] = []
    for c in pred.citations:
        texts = [
            str(s["text"])
            for s in segments
            if overlaps(Span(float(s["start_s"]), float(s["end_s"])), c.span)
        ]
        if texts:
            out.append(" ".join(texts))
        elif c.quote:
            out.append(c.quote)
    return out


def evaluate(
    golden: Sequence[GoldenItem],
    predictions: Mapping[str, Prediction],
    *,
    judge: FaithfulnessJudge | None = None,
    transcripts: Transcripts | None = None,
    k: int = DEFAULT_K,
    tolerance_s: float = DEFAULT_TOLERANCE_S,
) -> dict[str, Any]:
    transcripts = transcripts or {}
    rows: list[dict[str, Any]] = []
    cite_hits = cite_total = 0
    covered = answerable = 0
    recall_hits = recall_n = 0
    refused_ok = unanswerable = false_refusals = 0
    include_ok = include_n = 0
    faith_scores: list[float] = []
    judge_errors: list[dict[str, str]] = []
    latencies: list[float] = []
    missing: list[str] = []

    for g in golden:
        pred = predictions.get(g.id)
        if pred is None:
            missing.append(g.id)
            continue
        row: dict[str, Any] = {
            "id": g.id,
            "type": g.type,
            "lang": g.lang,
            "not_found": pred.not_found,
        }
        if pred.latency_ms is not None:
            latencies.append(float(pred.latency_ms))
        if not g.answerable:
            unanswerable += 1
            refused_ok += int(pred.not_found)
            row["refusal_correct"] = pred.not_found
            rows.append(row)
            continue

        answerable += 1
        if pred.not_found:
            false_refusals += 1
            row["false_refusal"] = True
            rows.append(row)
            continue

        hits, total = citation_hits(pred, g, tolerance_s)
        cite_hits += hits
        cite_total += total
        covered += int(total > 0)
        row["citations"] = {"correct": hits, "total": total}

        rec = recall_at_k(pred, g, k)
        if rec is not None:
            recall_n += 1
            recall_hits += int(rec)
            row[f"recall@{k}"] = rec

        if g.must_include:
            include_n += 1
            ok = includes_all(pred.answer, g.must_include)
            include_ok += int(ok)
            row["must_include"] = ok

        if judge is not None:
            contexts = cited_contexts(pred, g.video_id, transcripts)
            try:
                verdict = judge.judge(JudgeInput(g.question, pred.answer, tuple(contexts)))
            except JudgeError as exc:
                judge_errors.append({"id": g.id, "error": str(exc)})
            else:
                faith_scores.append(verdict.score)
                row["faithfulness"] = verdict.to_dict()
        rows.append(row)

    summary = {
        "n_golden": len(golden),
        "n_scored": len(rows),
        "n_missing_predictions": len(missing),
        "citation_accuracy": ratio(cite_hits, cite_total),
        "citation_coverage": ratio(covered, answerable),
        f"recall@{k}": ratio(recall_hits, recall_n),
        "refusal_accuracy": ratio(refused_ok, unanswerable),
        "false_refusal_rate": ratio(false_refusals, answerable),
        "must_include_rate": ratio(include_ok, include_n),
        "faithfulness": round(sum(faith_scores) / len(faith_scores), 4) if faith_scores else None,
        "n_judged": len(faith_scores),
        "n_judge_errors": len(judge_errors),
        "latency_p95_ms": percentile(latencies, 95),
        "counts": {
            "answerable": answerable,
            "unanswerable": unanswerable,
            "citations": cite_total,
            "recall_questions": recall_n,
        },
    }
    return {
        "schema": RESULT_SCHEMA,
        "schema_version": RESULT_SCHEMA_VERSION,
        "created_at": datetime.now(UTC).isoformat(timespec="seconds"),
        "git_sha": git_sha(),
        "settings": {"k": k, "tolerance_s": tolerance_s, "judge": judge.id if judge else None},
        "summary": summary,
        "missing_predictions": missing,
        "judge_errors": judge_errors,
        "questions": rows,
    }


TARGETS: dict[str, tuple[float, str]] = {
    "citation_accuracy": (0.80, ">="),
    "citation_coverage": (0.95, ">="),
    "recall@8": (0.90, ">="),
    "refusal_accuracy": (0.85, ">="),
    "faithfulness": (0.90, ">="),
}


def render_summary(result: Mapping[str, Any]) -> str:
    s = result["summary"]
    lines = ["| Metric | Value | Target |", "|---|---|---|"]
    for key, value in s.items():
        if isinstance(value, dict):
            continue
        target = TARGETS.get(key)
        if isinstance(value, float) and key != "latency_p95_ms":
            shown = f"{value * 100:.1f}%"
        else:
            shown = "n/a" if value is None else str(value)
        lines.append(
            f"| {key} | {shown} | {f'{target[1]} {target[0] * 100:.0f}%' if target else ''} |"
        )
    judge = result["settings"].get("judge") or "none"
    lines.append("")
    lines.append(f"Judge: `{judge}`. Code version: {result.get('git_sha') or 'unknown'}.")
    return "\n".join(lines) + "\n"
