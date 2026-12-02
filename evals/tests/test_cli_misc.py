import subprocess
import sys

import pytest

from bvi_evals.cli import main
from bvi_evals.paths import REPO_ROOT


def test_normalize_command(capsys: pytest.CaptureFixture[str]) -> None:
    assert main(["normalize", "Function-টা 3 বার।"]) == 0
    assert capsys.readouterr().out.strip() == "function টা ৩ বার"


def test_python_dash_m_evals_from_repo_root() -> None:
    out = subprocess.run(
        [sys.executable, "-m", "evals", "normalize", "--mode", "display", "  ক  খ "],
        cwd=REPO_ROOT,
        capture_output=True,
        text=True,
        check=True,
    )
    assert out.stdout.strip() == "ক খ"


def test_asr_score_command(tmp_path) -> None:  # noqa: ANN001
    pairs = tmp_path / "p.jsonl"
    pairs.write_text('{"id": "1", "ref": "ক খ", "hyp": "ক"}\n\n', encoding="utf-8")
    assert (
        main(
            [
                "asr",
                "score",
                "--pairs",
                str(pairs),
                "--model",
                "m",
                "--label",
                "x",
                "--resamples",
                "5",
                "--out",
                str(tmp_path),
            ]
        )
        == 0
    )
    assert (tmp_path / "m__x.json").is_file()
    pairs.write_text("{bad\n", encoding="utf-8")
    assert (
        main(
            [
                "asr",
                "score",
                "--pairs",
                str(pairs),
                "--model",
                "m",
                "--label",
                "x",
                "--out",
                str(tmp_path),
            ]
        )
        == 2
    )
