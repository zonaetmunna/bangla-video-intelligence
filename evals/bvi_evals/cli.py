"""Command line: ``python -m evals <command>`` (from the repo root) or
``python -m bvi_evals <command>`` (from ``evals/``).

Commands::

    asr run      transcribe a test set with a backend and score it
    asr score    score already transcribed pairs (JSONL: id, ref, hyp)
    asr report   make the Markdown table from results JSON files
    rag run      score RAG predictions against a golden set
    rag ask      collect predictions from the Go API
    normalize    print the normalised form of a text
"""

from __future__ import annotations

import argparse
import json
import sys
from collections.abc import Sequence
from pathlib import Path

from bvi_evals.paths import ASR_RESULTS_DIR, LLM_REPLAY_DIR, RAG_RESULTS_DIR


def _print(msg: str) -> None:
    print(msg, file=sys.stderr)


# ------------------------------------------------------------------------ asr


def cmd_asr_run(args: argparse.Namespace) -> int:
    from bvi_evals.asr import backends, data, runner

    utts = data.resolve(args.dataset)
    backend = backends.build_backend(args.backend, model=args.model, url=args.url)
    label = args.label or data.dataset_label(args.dataset)
    config = runner.RunConfig(
        dataset=label,
        dataset_arg=args.dataset,
        limit=args.limit,
        resamples=args.resamples,
        seed=args.seed,
        hardware=args.hardware,
        backend_kind=args.backend,
    )

    def progress(n: int, utt_id: str) -> None:
        if n % args.progress_every == 0:
            _print(f"  {n} done ({utt_id})")

    result = runner.run_benchmark(utts, backend, config, progress=progress)
    if args.model_label:
        result["model_id"] = result["model"]
        result["model"] = args.model_label
    path = runner.write_result(result, Path(args.out))
    _print_asr_summary(result, path)
    return 0


def cmd_asr_score(args: argparse.Namespace) -> int:
    from bvi_evals.asr import runner

    pairs = runner.read_jsonl(Path(args.pairs))
    config = runner.RunConfig(
        dataset=args.label, dataset_arg=f"pairs:{args.pairs}", resamples=args.resamples
    )
    result = runner.score_pairs(pairs, model=args.model, config=config)
    path = runner.write_result(result, Path(args.out))
    _print_asr_summary(result, path)
    return 0


def _print_asr_summary(result: dict, path: Path) -> None:
    m = result["metrics"]
    by_lang = m["wer_by_lang"]
    _print(
        f"{result['model']} on {result['dataset']}: n={m['n_utterances']} "
        f"WER={m['wer']} CER={m['cer']} WER_raw={m['wer_raw']} "
        f"WER_bn={by_lang.get('bn')} WER_en={by_lang.get('en')} "
        f"hallucinations={m['hallucinations']} failed={len(result['failed'])}"
    )
    _print(f"wrote {path}")


def cmd_asr_report(args: argparse.Namespace) -> int:
    from bvi_evals.asr import report

    out = report.write_report(Path(args.results), Path(args.out), with_ci=args.ci)
    _print(f"wrote {out}")
    return 0


# ------------------------------------------------------------------------ rag


def _make_judge(args: argparse.Namespace):  # noqa: ANN202 - returns a judge or None
    from bvi_evals.llm.factory import make_provider, with_cache
    from bvi_evals.rag.judge import FakeJudge, LLMJudge

    if args.judge == "none":
        return None
    if args.judge == "fake":
        return FakeJudge()
    provider = make_provider(args.llm_provider, model=args.llm_model, base_url=args.llm_base_url)
    return LLMJudge(with_cache(provider, args.replay, Path(args.replay_dir)))


def cmd_rag_run(args: argparse.Namespace) -> int:
    from bvi_evals.asr.runner import read_jsonl
    from bvi_evals.rag.golden import load_golden
    from bvi_evals.rag.metrics import prediction_from_dict
    from bvi_evals.rag.runner import evaluate, load_transcript, render_summary

    golden = load_golden([Path(p) for p in args.golden])
    preds = {p.id: p for p in map(prediction_from_dict, read_jsonl(Path(args.predictions)))}
    transcripts = dict(load_transcript(Path(t)) for t in args.transcript or [])
    result = evaluate(
        golden,
        preds,
        judge=_make_judge(args),
        transcripts=transcripts,
        k=args.k,
        tolerance_s=args.tolerance,
    )
    out_dir = Path(args.out)
    out_dir.mkdir(parents=True, exist_ok=True)
    (out_dir / f"{args.name}.json").write_text(
        json.dumps(result, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    table = render_summary(result)
    (out_dir / f"{args.name}.md").write_text(
        f"# RAG eval: {args.name}\n\n{table}", encoding="utf-8"
    )
    print(table)
    _print(f"wrote {out_dir / (args.name + '.json')}")
    if result["judge_errors"]:
        _print(f"{len(result['judge_errors'])} judge error(s); first: {result['judge_errors'][0]}")
        return 1
    return 0


def cmd_rag_ask(args: argparse.Namespace) -> int:
    from bvi_evals.rag.ask_client import ask_all
    from bvi_evals.rag.golden import load_golden

    golden = load_golden([Path(p) for p in args.golden])
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    with out.open("w", encoding="utf-8") as fh:
        for row in ask_all(golden, base_url=args.api_url):
            fh.write(json.dumps(row, ensure_ascii=False) + "\n")
    _print(f"wrote {out}")
    return 0


def cmd_normalize(args: argparse.Namespace) -> int:
    from bvi_evals.normalize import normalize

    text = args.text if args.text is not None else sys.stdin.read()
    print(normalize(text, args.mode))
    return 0


# --------------------------------------------------------------------- parser


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(prog="evals", description="BVI eval harness")
    sub = p.add_subparsers(dest="command", required=True)

    asr = sub.add_parser("asr", help="ASR benchmark").add_subparsers(dest="asr_cmd", required=True)

    run = asr.add_parser("run", help="transcribe a test set and score it")
    run.add_argument(
        "--dataset", required=True, help="lecture:<dir>, cv-local:<dir> or a datasets.yaml name"
    )
    run.add_argument("--backend", default="fake", choices=["fake", "http", "faster-whisper"])
    run.add_argument("--model", help="model id (http, faster-whisper)")
    run.add_argument("--model-label", help="short model name for the table (default: --model)")
    run.add_argument("--url", default="http://localhost:8000", help="inference service URL (http)")
    run.add_argument("--label", help="dataset label in the results table")
    run.add_argument("--limit", type=int, help="only the first N utterances")
    run.add_argument("--resamples", type=int, default=1000, help="bootstrap resamples")
    run.add_argument("--seed", type=int, default=0)
    run.add_argument("--hardware", help='for the report, e.g. "Kaggle T4, float16"')
    run.add_argument("--out", default=str(ASR_RESULTS_DIR))
    run.add_argument("--progress-every", type=int, default=50)
    run.set_defaults(func=cmd_asr_run)

    score = asr.add_parser("score", help="score JSONL pairs {id, ref, hyp}")
    score.add_argument("--pairs", required=True)
    score.add_argument("--model", required=True)
    score.add_argument("--label", required=True, help="dataset label")
    score.add_argument("--resamples", type=int, default=1000)
    score.add_argument("--out", default=str(ASR_RESULTS_DIR))
    score.set_defaults(func=cmd_asr_score)

    rep = asr.add_parser("report", help="Markdown table from results JSON")
    rep.add_argument("--results", default=str(ASR_RESULTS_DIR))
    rep.add_argument("--out", default=str(ASR_RESULTS_DIR.parent / "report.md"))
    rep.add_argument("--ci", action="store_true", help="show the WER 95%% CI in each cell")
    rep.set_defaults(func=cmd_asr_report)

    rag = sub.add_parser("rag", help="RAG evals").add_subparsers(dest="rag_cmd", required=True)

    rrun = rag.add_parser("run", help="score predictions against a golden set")
    rrun.add_argument("--golden", nargs="+", required=True, help="golden YAML files or folders")
    rrun.add_argument("--predictions", required=True, help="JSONL: AskResponse + id per line")
    rrun.add_argument(
        "--transcript", nargs="*", help="transcript.json files (cited text for the judge)"
    )
    rrun.add_argument("--judge", default="fake", choices=["none", "fake", "llm"])
    rrun.add_argument(
        "--llm-provider", help="fake, ollama, gemini, github, groq, openai_compatible"
    )
    rrun.add_argument("--llm-model")
    rrun.add_argument("--llm-base-url")
    rrun.add_argument("--replay", default="auto", choices=["replay", "auto", "record", "off"])
    rrun.add_argument("--replay-dir", default=str(LLM_REPLAY_DIR))
    rrun.add_argument("--k", type=int, default=8)
    rrun.add_argument("--tolerance", type=float, default=10.0, help="seconds")
    rrun.add_argument("--name", default="rag", help="results file name")
    rrun.add_argument("--out", default=str(RAG_RESULTS_DIR))
    rrun.set_defaults(func=cmd_rag_run)

    ask = rag.add_parser("ask", help="collect predictions from the Go API")
    ask.add_argument("--golden", nargs="+", required=True)
    ask.add_argument("--api-url", default="http://localhost:8080")
    ask.add_argument("--out", required=True, help="JSONL file to write")
    ask.set_defaults(func=cmd_rag_ask)

    norm = sub.add_parser("normalize", help="normalise a text (stdin if no text)")
    norm.add_argument("text", nargs="?")
    norm.add_argument("--mode", default="strict", choices=["strict", "display"])
    norm.set_defaults(func=cmd_normalize)
    return p


def main(argv: Sequence[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    try:
        return int(args.func(args))
    except (RuntimeError, ValueError, FileNotFoundError) as exc:
        _print(f"error: {exc}")
        return 2
