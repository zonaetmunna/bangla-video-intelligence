import io
import wave
from pathlib import Path

import httpx
import numpy as np
import pytest

from bvi_evals.asr.audio import wav_bytes, write_silence_wav
from bvi_evals.asr.backends import (
    BackendError,
    FakeBackend,
    HttpBackend,
    ScriptedBackend,
    build_backend,
    fake_segments,
)
from bvi_evals.asr.data import Utterance


def test_fake_segments_follow_contract() -> None:
    segs = fake_segments(12.0)
    assert [(s["start_s"], s["end_s"]) for s in segs] == [(0, 5), (5, 10), (10, 12)]
    assert [s["text"] for s in segs] == ["নমুনা বাক্য 1", "নমুনা বাক্য 2", "নমুনা বাক্য 3"]
    assert fake_segments(0) == []


def test_fake_backend() -> None:
    out = FakeBackend().transcribe(Utterance("u", "x", duration_s=7))
    assert out.text == "নমুনা বাক্য 1 নমুনা বাক্য 2"
    with pytest.raises(BackendError):
        FakeBackend().transcribe(Utterance("u", "x"))


def test_scripted_backend() -> None:
    b = ScriptedBackend({"a": "hello"})
    assert b.transcribe(Utterance("a", "")).text == "hello"
    with pytest.raises(BackendError):
        b.transcribe(Utterance("b", ""))


def test_wav_bytes_roundtrip() -> None:
    raw = wav_bytes(np.zeros(1600, dtype=np.float32), 16000)
    with wave.open(io.BytesIO(raw)) as w:
        assert w.getframerate() == 16000 and w.getnframes() == 1600 and w.getnchannels() == 1


def _mock_client(handler) -> httpx.Client:  # noqa: ANN001
    return httpx.Client(base_url="http://inference", transport=httpx.MockTransport(handler))


def test_http_backend_sends_multipart_and_reads_segments(tmp_path: Path) -> None:
    audio = tmp_path / "a.wav"
    write_silence_wav(audio, 1.0)
    seen: dict = {}

    def handler(req: httpx.Request) -> httpx.Response:
        seen["path"] = req.url.path
        seen["body"] = req.read()
        return httpx.Response(
            200,
            json={
                "model": "fake",
                "language": "bn",
                "duration_s": 1.0,
                "processing_s": 0.25,
                "model_revision": "abc",
                "segments": [
                    {
                        "idx": 0,
                        "start_s": 0,
                        "end_s": 1,
                        "text": " নমুনা ",
                        "lang": "bn",
                        "confidence": 1,
                    }
                ],
            },
        )

    b = HttpBackend("http://inference", "fake", client=_mock_client(handler))
    out = b.transcribe(Utterance("u", "", audio_path=audio, duration_s=1.0))
    assert seen["path"] == "/asr"
    assert b'name="model"' in seen["body"] and b'name="file"' in seen["body"]
    assert out.text == "নমুনা" and out.processing_s == 0.25 and out.model_revision == "abc"


def test_http_backend_in_memory_audio_and_errors() -> None:
    def handler(req: httpx.Request) -> httpx.Response:
        return httpx.Response(415, json={"code": "unsupported_media"})

    b = HttpBackend("http://inference", client=_mock_client(handler))
    utt = Utterance("u", "", audio_array=np.zeros(160), sampling_rate=16000)
    with pytest.raises(BackendError, match="415"):
        b.transcribe(utt)
    with pytest.raises(BackendError, match="no audio"):
        b.transcribe(Utterance("v", ""))


def test_build_backend() -> None:
    assert build_backend("fake").model_id == "fake"
    assert build_backend("faster-whisper", model="tiny").model_id == "tiny"  # lazy, no download
    with pytest.raises(BackendError):
        build_backend("faster-whisper")
    with pytest.raises(BackendError):
        build_backend("nope")
