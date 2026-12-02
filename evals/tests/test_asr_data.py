import builtins
import json
from pathlib import Path

import pytest

from bvi_evals.asr import data
from bvi_evals.asr.audio import duration_of, write_silence_wav


def make_lecture_dir(root: Path) -> Path:
    lec = root / "lecture"
    (lec / "phy01").mkdir(parents=True)
    write_silence_wav(lec / "phy01" / "audio.wav", 12.0)
    (lec / "phy01" / "reference.txt").write_text("নমুনা বাক্য এক", encoding="utf-8")
    (lec / "cs01").mkdir()
    write_silence_wav(lec / "cs01" / "audio.wav", 3.0)
    transcript = {"segments": [{"text": "এই function"}, {"text": "টা চালাও"}]}
    (lec / "cs01" / "reference.json").write_text(json.dumps(transcript), encoding="utf-8")
    write_silence_wav(lec / "flat01.wav", 1.5)
    (lec / "flat01.txt").write_text("ফ্ল্যাট", encoding="utf-8")
    (lec / "no_audio").mkdir()  # ignored: no audio file
    (lec / "manifest.yaml").write_text("items: []\n", encoding="utf-8")
    return lec


def test_duration_of_wav(tmp_path: Path) -> None:
    p = tmp_path / "a.wav"
    write_silence_wav(p, 2.5)
    assert duration_of(p) == pytest.approx(2.5)
    assert duration_of(tmp_path / "missing.wav") is None


def test_lecture_folder_both_layouts(tmp_path: Path) -> None:
    utts = list(data.load_lecture_folder(make_lecture_dir(tmp_path)))
    assert [u.id for u in utts] == ["cs01", "flat01", "phy01"]
    assert utts[0].reference == "এই function টা চালাও"
    assert utts[2].duration_s == pytest.approx(12.0)


def test_lecture_folder_errors(tmp_path: Path) -> None:
    with pytest.raises(data.DatasetError):
        list(data.load_lecture_folder(tmp_path / "nope"))
    (tmp_path / "empty").mkdir()
    with pytest.raises(data.DatasetError):
        list(data.load_lecture_folder(tmp_path / "empty"))


def test_common_voice_local(tmp_path: Path) -> None:
    (tmp_path / "clips").mkdir()
    (tmp_path / "test.tsv").write_text(
        "client_id\tpath\tsentence\nx\tcommon_voice_bn_1.mp3\tআমি ভাত খাই।\n", encoding="utf-8"
    )
    utts = list(data.load_common_voice_local(tmp_path))
    assert utts[0].id == "common_voice_bn_1"
    assert utts[0].reference == "আমি ভাত খাই।"
    assert utts[0].audio_path == tmp_path / "clips" / "common_voice_bn_1.mp3"


def test_registry_reads_datasets_yaml() -> None:
    reg = data.load_registry()
    assert reg["fleurs-bn"].hf_id == "google/fleurs"
    assert reg["fleurs-bn"].config == "bn_in"
    assert reg["fleurs-bn"].text_field == "raw_transcription"


def test_resolve(tmp_path: Path) -> None:
    lec = make_lecture_dir(tmp_path)
    assert len(list(data.resolve(f"lecture:{lec}"))) == 3
    with pytest.raises(data.DatasetError, match="unknown dataset"):
        data.resolve("nope")
    assert data.dataset_label(f"lecture:{lec}") == "bvi-lecture"
    assert data.dataset_label("fleurs-bn") == "fleurs-bn"


def test_hf_loader_needs_datasets_package(monkeypatch: pytest.MonkeyPatch) -> None:
    real_import = builtins.__import__

    def fake_import(name, *args, **kwargs):  # noqa: ANN001, ANN002, ANN003, ANN202
        if name == "datasets":
            raise ImportError("no datasets")
        return real_import(name, *args, **kwargs)

    monkeypatch.setattr(builtins, "__import__", fake_import)
    spec = data.load_registry()["fleurs-bn"]
    with pytest.raises(data.DatasetError, match="requirements-bench"):
        next(data.load_hf(spec))
