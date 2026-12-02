"""Run an ASR backend on a test set and write a results JSON file."""

from __future__ import annotations

import json
import platform
import re
import subprocess
from collections.abc import Callable, Iterable
from dataclasses import dataclass
from datetime import UTC, datetime
from itertools import islice
from pathlib import Path
from typing import Any

from bvi_evals.asr.backends import AsrBackend, BackendError
from bvi_evals.asr.data import Utterance
from bvi_evals.asr.scoring import UtteranceScore, corpus_metrics, score_utterance
from bvi_evals.normalize import normalize_strict
from bvi_evals.paths import REPO_ROOT

RESULT_SCHEMA = "bvi-asr-result"
RESULT_SCHEMA_VERSION = "1.0"
NORMALISER_ID = "bvi-normalize-strict@1"

ProgressFn = Callable[[int, str], None]


@dataclass(slots=True)
class RunConfig:
    dataset: str  # label used in the table, e.g. "fleurs-bn"
    dataset_arg: str | None = None  # what the user typed, e.g. "lecture:asr/lecture/data"
    limit: int | None = None
    resamples: int = 1000
    seed: int = 0
    hardware: str | None = None
    backend_kind: str | None = None


def git_sha(cwd: Path = REPO_ROOT) -> str | None:
    try:
        out = subprocess.run(
            ["git", "rev-parse", "--short", "HEAD"],
            cwd=cwd,
            capture_output=True,
            text=True,
            timeout=5,
            check=False,
        )
    except (OSError, subprocess.SubprocessError):
        return None
    sha = out.stdout.strip()
    return sha or None


def default_hardware() -> str:
    return f"{platform.system()} {platform.machine()} ({platform.processor() or 'cpu'})"


def slug(text: str) -> str:
    return re.sub(r"[^A-Za-z0-9._-]+", "_", text).strip("_") or "x"


def run_benchmark(
    utterances: Iterable[Utterance],
    backend: AsrBackend,
    config: RunConfig,
    *,
    normalizer: Callable[[str], str] = normalize_strict,
    progress: ProgressFn | None = None,
) -> dict[str, Any]:
    """Transcribe and score every utterance. Returns the results document.

    A failed utterance is scored with an empty hypothesis (all deletions) and
    listed under ``failed``, so a crashing model never looks better.
    """
    scores: list[UtteranceScore] = []
    failed: list[dict[str, str]] = []
    revision: str | None = None
    items = islice(utterances, config.limit) if config.limit else utterances
    for i, utt in enumerate(items):
        try:
            out = backend.transcribe(utt)
            hyp, proc, dur = out.text, out.processing_s, out.duration_s or utt.duration_s
            revision = revision or out.model_revision
        except BackendError as exc:
            failed.append({"id": utt.id, "error": str(exc)})
            hyp, proc, dur = "", None, utt.duration_s
        scores.append(
            score_utterance(
                utt.id,
                utt.reference,
                hyp,
                normalizer=normalizer,
                duration_s=dur,
                processing_s=proc,
            )
        )
        if progress:
            progress(i + 1, utt.id)
    return build_result(
        scores,
        model=backend.model_id,
        model_revision=revision,
        config=config,
        failed=failed,
    )


def build_result(
    scores: list[UtteranceScore],
    *,
    model: str,
    config: RunConfig,
    model_revision: str | None = None,
    failed: list[dict[str, str]] | None = None,
) -> dict[str, Any]:
    metrics = corpus_metrics(scores, resamples=config.resamples, seed=config.seed)
    return {
        "schema": RESULT_SCHEMA,
        "schema_version": RESULT_SCHEMA_VERSION,
        "model": model,
        "model_revision": model_revision,
        "backend": config.backend_kind,
        "dataset": config.dataset,
        "dataset_arg": config.dataset_arg,
        "limit": config.limit,
        "normaliser": NORMALISER_ID,
        "settings": {
            "language": "bn",
            "beam_size": 5,
            "temperature": 0,
            "condition_on_previous_text": False,
            "bootstrap_resamples": config.resamples,
            "seed": config.seed,
        },
        "created_at": datetime.now(UTC).isoformat(timespec="seconds"),
        "git_sha": git_sha(),
        "hardware": config.hardware or default_hardware(),
        "metrics": metrics.to_dict(),
        "failed": failed or [],
        "utterances": [s.to_dict() for s in scores],
    }


def score_pairs(
    pairs: Iterable[dict[str, Any]], *, model: str, config: RunConfig
) -> dict[str, Any]:
    """Score already transcribed pairs (``{"id", "ref", "hyp"}``), no audio needed."""
    scores = [
        score_utterance(
            str(p["id"]),
            str(p["ref"]),
            str(p.get("hyp") or ""),
            duration_s=p.get("duration_s"),
            processing_s=p.get("processing_s"),
        )
        for p in pairs
    ]
    return build_result(scores, model=model, config=config)


def read_jsonl(path: Path) -> list[dict[str, Any]]:
    rows: list[dict[str, Any]] = []
    with path.open(encoding="utf-8") as fh:
        for n, line in enumerate(fh, 1):
            line = line.strip()
            if not line:
                continue
            try:
                rows.append(json.loads(line))
            except json.JSONDecodeError as exc:
                raise ValueError(f"{path}:{n}: bad JSON: {exc}") from exc
    return rows


def write_result(result: dict[str, Any], results_dir: Path) -> Path:
    results_dir.mkdir(parents=True, exist_ok=True)
    path = results_dir / f"{slug(result['model'])}__{slug(result['dataset'])}.json"
    path.write_text(json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    return path
