import json
from pathlib import Path

import pytest

from bvi_evals.asr.runner import read_jsonl
from bvi_evals.rag.golden import GoldenError, load_golden, load_golden_file
from bvi_evals.rag.judge import FakeJudge
from bvi_evals.rag.metrics import includes_all, percentile, prediction_from_dict
from bvi_evals.rag.runner import cited_contexts, evaluate, load_transcript, render_summary


@pytest.fixture
def golden(fixtures_dir: Path):
    return load_golden([fixtures_dir / "rag"])


@pytest.fixture
def preds(fixtures_dir: Path):
    rows = read_jsonl(fixtures_dir / "rag" / "predictions.jsonl")
    return {p.id: p for p in map(prediction_from_dict, rows)}


@pytest.fixture
def transcripts(fixtures_dir: Path):
    return dict([load_transcript(fixtures_dir / "rag" / "transcript.demo01.json")])


def test_golden_loads(golden) -> None:
    assert [g.id for g in golden] == [f"demo01-q0{i}" for i in range(1, 6)]
    assert golden[0].video_id == "demo01"
    assert golden[1].gold_spans[1].start_s == 90.0
    assert not golden[3].answerable


@pytest.mark.parametrize(
    "body, msg",
    [
        ("- {id: a, lang: bn, type: factual, question: q}", "need gold_spans"),
        (
            "- {id: a, lang: bn, type: unanswerable, question: q, "
            "gold_spans: [{start_s: 1, end_s: 2}]}",
            "no gold_spans",
        ),
        ("- {id: a, lang: fr, type: factual, question: q}", "lang"),
        ("- {id: a, lang: bn, type: trivia, question: q}", "type"),
        ("- {id: a, lang: bn, type: factual}", "question"),
        (
            "- {id: a, lang: bn, type: why, question: q, gold_spans: [{start_s: 5, end_s: 2}]}",
            "bad gold span",
        ),
        ("{a: 1}", "list"),
    ],
)
def test_golden_validation(tmp_path: Path, body: str, msg: str) -> None:
    p = tmp_path / "v.yaml"
    p.write_text(body, encoding="utf-8")
    with pytest.raises(GoldenError, match=msg):
        load_golden_file(p)


def test_duplicate_ids(tmp_path: Path, fixtures_dir: Path) -> None:
    src = (fixtures_dir / "rag" / "demo01.yaml").read_text(encoding="utf-8")
    (tmp_path / "copy.yaml").write_text(src, encoding="utf-8")
    with pytest.raises(GoldenError, match="duplicate"):
        load_golden([fixtures_dir / "rag" / "demo01.yaml", tmp_path / "copy.yaml"])


def test_metrics_on_fixture(golden, preds, transcripts) -> None:
    res = evaluate(golden, preds, judge=FakeJudge(), transcripts=transcripts)
    s = res["summary"]
    # q01: 1/1 citations correct; q02: 1/2 ([52,58) is within 10 s of [40,50)); q03 refused
    assert s["citation_accuracy"] == pytest.approx(2 / 3, abs=1e-4)
    assert s["citation_coverage"] == pytest.approx(2 / 3, abs=1e-4)
    assert s["recall@8"] == 0.5  # q01 hit, q02 miss (recall uses no tolerance)
    assert s["refusal_accuracy"] == 0.5  # q04 refused, q05 answered
    assert s["false_refusal_rate"] == pytest.approx(1 / 3, abs=1e-4)
    assert s["must_include_rate"] == 1.0
    # q01: 1 claim, supported. q02: "repeats code" supported, "invented in 1950" not.
    assert s["faithfulness"] == 0.75
    assert s["n_judged"] == 2 and s["n_judge_errors"] == 0
    assert s["latency_p95_ms"] == 2500
    q2 = next(r for r in res["questions"] if r["id"] == "demo01-q02")
    assert q2["citations"] == {"correct": 1, "total": 2}


def test_tolerance_zero_is_stricter(golden, preds) -> None:
    s = evaluate(golden, preds, tolerance_s=0)["summary"]
    assert s["citation_accuracy"] == pytest.approx(1 / 3, abs=1e-4)
    assert s["faithfulness"] is None  # no judge


def test_missing_predictions_are_reported(golden, preds) -> None:
    preds.pop("demo01-q01")
    res = evaluate(golden, preds)
    assert res["missing_predictions"] == ["demo01-q01"]
    assert res["summary"]["n_scored"] == 4


def test_cited_contexts_order(preds, transcripts) -> None:
    p = preds["demo01-q01"]
    assert cited_contexts(p, "demo01", transcripts) == ["বল ভরবেগের পরিবর্তনের হারের সমানুপাতিক।"]
    p.contexts = ["given"]
    assert cited_contexts(p, "demo01", transcripts) == ["given"]


def test_helpers() -> None:
    assert includes_all("The LOOP, repeats.", ["loop"])
    assert not includes_all("nothing", ["loop"])
    assert percentile([1, 2, 3, 4], 50) == 2
    assert percentile([], 95) is None
    with pytest.raises(ValueError):
        prediction_from_dict({"answer": "x"})


def test_render_summary(golden, preds) -> None:
    table = render_summary(evaluate(golden, preds))
    assert "| citation_accuracy | 66.7% | >= 80% |" in table
    assert "Judge: `none`" in table


def test_cli_rag_run(
    tmp_path: Path, fixtures_dir: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    from bvi_evals.cli import main

    rag = fixtures_dir / "rag"
    code = main(
        [
            "rag",
            "run",
            "--golden",
            str(rag / "demo01.yaml"),
            "--predictions",
            str(rag / "predictions.jsonl"),
            "--transcript",
            str(rag / "transcript.demo01.json"),
            "--judge",
            "fake",
            "--out",
            str(tmp_path),
            "--name",
            "t",
        ]
    )
    assert code == 0
    data = json.loads((tmp_path / "t.json").read_text(encoding="utf-8"))
    assert data["summary"]["faithfulness"] == 0.75
    assert (tmp_path / "t.md").is_file()
    assert "citation_accuracy" in capsys.readouterr().out
