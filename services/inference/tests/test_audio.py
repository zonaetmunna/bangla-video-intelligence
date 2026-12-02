"""Audio loading without the ffmpeg binary (stdlib wave + PyAV)."""

from __future__ import annotations

import subprocess
import wave
from collections.abc import Callable
from pathlib import Path

import numpy as np
import pytest

from app.audio import SAMPLE_RATE, AudioFile, decode_audio, ffmpeg_available
from app.errors import UnsupportedMedia


def test_wav_duration_and_samples(make_wav: Callable[..., Path]) -> None:
    audio = AudioFile(make_wav(2.5))
    assert audio.duration_s == 2.5
    samples = audio.samples()
    assert samples.dtype == np.float32 and len(samples) == int(2.5 * SAMPLE_RATE)
    assert np.abs(samples).max() <= 1.0


def test_wav_is_resampled_and_mixed_to_mono(make_wav: Callable[..., Path]) -> None:
    samples = decode_audio(make_wav(1.0, rate=8_000, channels=2))
    assert len(samples) == SAMPLE_RATE


def test_slice(make_wav: Callable[..., Path]) -> None:
    clip = AudioFile(make_wav(10.0)).slice(2.0, 5.0)
    assert clip.duration_s == pytest.approx(3.0)


def test_8bit_wav_goes_through_pyav(tmp_path: Path) -> None:
    pytest.importorskip("av")
    path = tmp_path / "u8.wav"
    with wave.open(str(path), "wb") as wav:
        wav.setnchannels(1)
        wav.setsampwidth(1)
        wav.setframerate(16_000)
        wav.writeframes(bytes([128]) * 16_000)
    audio = AudioFile(path)
    assert audio.duration_s == pytest.approx(1.0, abs=0.01)
    assert len(audio.samples()) == pytest.approx(SAMPLE_RATE, abs=10)


def test_flac_made_with_pyav(tmp_path: Path) -> None:
    av = pytest.importorskip("av")
    path = tmp_path / "tone.flac"
    with av.open(str(path), "w") as container:
        stream = container.add_stream("flac", rate=16_000, layout="mono")
        data = (np.sin(np.arange(32_000) / 10) * 3000).astype("<i2").reshape(1, -1)
        frame = av.AudioFrame.from_ndarray(data, format="s16", layout="mono")
        frame.sample_rate = 16_000
        for packet in stream.encode(frame):
            container.mux(packet)
        for packet in stream.encode(None):
            container.mux(packet)
    audio = AudioFile(path)
    assert audio.duration_s == pytest.approx(2.0, abs=0.05)
    assert len(audio.samples()) == pytest.approx(32_000, abs=200)


def test_garbage_raises_unsupported_media(tmp_path: Path) -> None:
    path = tmp_path / "x.bin"
    path.write_bytes(b"\x00\x01garbage" * 50)
    with pytest.raises(UnsupportedMedia):
        _ = AudioFile(path).duration_s
    with pytest.raises(UnsupportedMedia):
        decode_audio(path)


@pytest.mark.ffmpeg
@pytest.mark.skipif(not ffmpeg_available(), reason="ffmpeg not installed")
def test_mp3_made_with_ffmpeg(tmp_path: Path, make_wav: Callable[..., Path]) -> None:
    src = make_wav(3.0)
    dst = tmp_path / "a.mp3"
    subprocess.run(
        ["ffmpeg", "-loglevel", "error", "-y", "-i", str(src), str(dst)], check=True, timeout=60
    )
    assert AudioFile(dst).duration_s == pytest.approx(3.0, abs=0.1)
