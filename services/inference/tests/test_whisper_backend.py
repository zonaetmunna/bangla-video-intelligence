"""faster-whisper backend helpers. Real transcription is a `slow` test (downloads ~75 MB)."""

from __future__ import annotations

import math
from collections.abc import Callable
from pathlib import Path

import pytest

from app.asr.base import DecodeOptions
from app.asr.faster_whisper_backend import (
    FasterWhisperAsr,
    confidence_from_logprob,
    converted_dir,
    resolve_model,
)
from app.audio import AudioFile
from app.config import Settings
from app.errors import ModelUnavailable


def test_confidence_from_logprob() -> None:
    assert confidence_from_logprob(0.0) == 1.0
    assert confidence_from_logprob(0.5) == 1.0  # clamped
    assert confidence_from_logprob(-1.0) == pytest.approx(math.exp(-1))
    assert confidence_from_logprob(None) is None
    assert confidence_from_logprob(float("nan")) is None


def test_resolve_model(tmp_path: Path) -> None:
    assert resolve_model(tmp_path, "openai/whisper-large-v3-turbo") == "large-v3-turbo"
    assert resolve_model(tmp_path, "tiny") == "tiny"
    bn = "mozilla-ai/whisper-large-v3-turbo-bn"
    assert resolve_model(tmp_path, bn) == bn
    converted_dir(tmp_path, bn).mkdir(parents=True)
    assert resolve_model(tmp_path, bn) == str(
        tmp_path / "ct2" / "mozilla-ai__whisper-large-v3-turbo-bn"
    )


def test_missing_model_without_download_raises(
    tmp_path: Path, make_wav: Callable[..., Path]
) -> None:
    backend = FasterWhisperAsr(
        "mozilla-ai/whisper-large-v3-turbo-bn", Settings(models_dir=tmp_path, allow_download=False)
    )
    with pytest.raises(ModelUnavailable, match="ct2-transformers-converter"):
        backend.transcribe(AudioFile(make_wav(1.0)), DecodeOptions())


@pytest.mark.slow
def test_tiny_model_runs_on_cpu(make_wav: Callable[..., Path]) -> None:
    """Downloads whisper tiny (~75 MB) into ./models. Run with: pytest -m slow"""
    backend = FasterWhisperAsr("tiny", Settings(models_dir=Path("models")))
    segments = backend.transcribe(AudioFile(make_wav(3.0)), DecodeOptions(language="en"))
    assert isinstance(segments, list)
