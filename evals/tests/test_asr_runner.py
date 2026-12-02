import json
from pathlib import Path

import pytest

from bvi_evals.asr.backends import AsrOutput, BackendError, ScriptedBackend
from bvi_evals.asr.data import Utterance
from bvi_evals.asr.report import load_results, render_table, write_report
from bvi_evals.asr.runner import RunConfig, run_benchmark, score_pairs, write_result
from bvi_evals.cli import main
from tests.test_asr_data import make_lecture_dir


class FlakyBackend:
    model_id = "flaky"

    def transcribe(self, utt: Utterance) -> AsrOutput:
        if utt.id == "bad":
            raise BackendError("boom")
        return AsrOutput(utt.reference, [], 1.0, 0.1)


def test_failed_utterance_counts_as_deletions() -> None:
    utts = [Utterance("ok", "ক খ", duration_s=1.0), Utterance("bad", "গ ঘ", duration_s=1.0)]
    res = run_benchmark(utts, FlakyBackend(), RunConfig(dataset="t", resamples=10))
    assert res["metrics"]["wer"] == 0.5
    assert res["failed"] == [{"id": "bad", "error": "boom"}]


def test_limit_and_result_shape() -> None:
    utts = [Utterance(str(i), "ক", duration_s=1.0) for i in range(5)]
    backend = ScriptedBackend({str(i): "ক" for i in range(5)})
    res = run_benchmark(utts, backend, RunConfig(dataset="t", limit=2, resamples=10))
    assert res["metrics"]["n_utterances"] == 2
    assert res["schema"] == "bvi-asr-result" and res["normaliser"].startswith("bvi-normalize")
    assert len(res["utterances"]) == 2


def test_pairs_write_and_report(tmp_path: Path) -> None:
    pairs = [
        {"id": "1", "ref": "এই function টা", "hyp": "এই ফাংশন টা"},
        {"id": "2", "ref": "আমি ভাত খাই", "hyp": "আমি ভাত খাই"},
    ]
    res = score_pairs(pairs, model="m1", config=RunConfig(dataset="bvi-lecture", resamples=10))
    path = write_result(res, tmp_path)
    assert path.name == "m1__bvi-lecture.json"
    res2 = score_pairs(pairs[1:], model="m1", config=RunConfig(dataset="fleurs-bn", resamples=10))
    write_result(res2, tmp_path)
    (tmp_path / "junk.json").write_text("{}")  # ignored: not a result file

    loaded = load_results(tmp_path)
    assert len(loaded) == 2
    table = render_table(loaded)
    header = table.splitlines()[0]
    assert header.index("fleurs-bn") < header.index("bvi-lecture")  # known order
    row = table.splitlines()[2]
    assert "`m1`" in row and "0.0 / 0.0" in row
    assert "100.0 (1 words)" in row  # English-word WER from the lecture set
    out = write_report(tmp_path, tmp_path / "report.md", with_ci=True)
    assert out.read_text(encoding="utf-8").startswith("# ASR benchmark results")


def test_empty_report() -> None:
    assert "No results" in render_table([])


def test_cli_asr_run_with_fake_backend(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    lec = make_lecture_dir(tmp_path)
    out = tmp_path / "results"
    code = main(
        [
            "asr",
            "run",
            "--dataset",
            f"lecture:{lec}",
            "--backend",
            "fake",
            "--resamples",
            "20",
            "--out",
            str(out),
        ]
    )
    assert code == 0
    res = json.loads((out / "fake__bvi-lecture.json").read_text(encoding="utf-8"))
    assert res["metrics"]["n_utterances"] == 3
    by_id = {u["id"]: u for u in res["utterances"]}
    # phy01 is 12 s -> 3 fake segments; reference has 3 words, 2 match ("নমুনা বাক্য")
    assert by_id["phy01"]["hyp"] == "নমুনা বাক্য 1 নমুনা বাক্য 2 নমুনা বাক্য 3"
    assert res["metrics"]["rtf"] == 0.0
    assert "fake on bvi-lecture" in capsys.readouterr().err


def test_cli_reports_bad_dataset(capsys: pytest.CaptureFixture[str]) -> None:
    assert main(["asr", "run", "--dataset", "nope"]) == 2
    assert "unknown dataset" in capsys.readouterr().err
