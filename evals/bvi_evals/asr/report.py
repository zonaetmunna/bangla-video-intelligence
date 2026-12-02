"""Make the Markdown results table (docs/DESIGN.md section 6.4) from results JSON."""

from __future__ import annotations

import json
from collections.abc import Iterable
from pathlib import Path
from typing import Any

from bvi_evals.asr.runner import RESULT_SCHEMA

# Known datasets come first, in this order. Others follow alphabetically.
DATASET_ORDER = ["fleurs-bn", "cv-bn", "cv-bn-hf", "slr53-bn", "bvi-lecture"]
LECTURE_PREFIX = "bvi-lecture"


def load_results(results_dir: Path) -> list[dict[str, Any]]:
    out: list[dict[str, Any]] = []
    for path in sorted(results_dir.glob("*.json")):
        try:
            data = json.loads(path.read_text(encoding="utf-8"))
        except json.JSONDecodeError:
            continue
        if isinstance(data, dict) and data.get("schema") == RESULT_SCHEMA:
            out.append(data)
    return out


def _pct(x: float | None) -> str:
    return "n/a" if x is None else f"{x * 100:.1f}"


def _ci(ci: list[float] | tuple[float, float] | None) -> str:
    return "" if not ci else f" [{ci[0] * 100:.1f}-{ci[1] * 100:.1f}]"


def _dataset_key(name: str) -> tuple[int, str]:
    return (
        (DATASET_ORDER.index(name), name) if name in DATASET_ORDER else (len(DATASET_ORDER), name)
    )


def render_table(results: Iterable[dict[str, Any]], *, with_ci: bool = False) -> str:
    results = list(results)
    if not results:
        return "_No results yet. Run `python -m evals asr run ...` first._\n"
    datasets = sorted({r["dataset"] for r in results}, key=_dataset_key)
    models = sorted({r["model"] for r in results})
    by_key = {(r["model"], r["dataset"]): r for r in results}

    header = ["Model", *[f"{d} WER / CER" for d in datasets], "EN-word WER*", "RTF"]
    lines = ["| " + " | ".join(header) + " |", "|" + "|".join("---" for _ in header) + "|"]
    for model in models:
        row = [f"`{model}`"]
        rtfs: list[float] = []
        en_cell = "n/a"
        for d in datasets:
            r = by_key.get((model, d))
            if r is None:
                row.append("")
                continue
            m = r["metrics"]
            cell = f"{_pct(m['wer'])} / {_pct(m['cer'])}"
            if with_ci:
                cell += _ci(m.get("wer_ci95"))
            row.append(cell)
            if m.get("rtf") is not None:
                rtfs.append(m["rtf"])
            en = m.get("wer_by_lang", {}).get("en")
            if en is not None and (d.startswith(LECTURE_PREFIX) or en_cell == "n/a"):
                en_cell = f"{_pct(en)} ({m['ref_words_by_lang'].get('en', 0)} words)"
        row.append(en_cell)
        row.append(f"{sum(rtfs) / len(rtfs):.3f}" if rtfs else "n/a")
        lines.append("| " + " | ".join(row) + " |")

    shas = sorted({r.get("git_sha") or "unknown" for r in results})
    hw = sorted({r.get("hardware") or "unknown" for r in results})
    dates = sorted({str(r.get("created_at", ""))[:10] for r in results})
    notes = [
        "",
        "All numbers in %, strictly normalised (docs/DESIGN.md section 3.2). "
        "95% bootstrap CIs are in the results JSON files.",
        "\\* WER on English (Latin-script) words only. Taken from the lecture set when present.",
        f"Code version: {', '.join(shas)}. Hardware: {'; '.join(hw)}. Date: {', '.join(dates)}.",
    ]
    return "\n".join(lines + notes) + "\n"


def write_report(results_dir: Path, out: Path, *, with_ci: bool = False) -> Path:
    body = "# ASR benchmark results\n\n" + render_table(load_results(results_dir), with_ci=with_ci)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(body, encoding="utf-8")
    return out
