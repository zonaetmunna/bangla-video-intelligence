"""Audio loading. No ffmpeg binary needed.

- 16-bit PCM WAV is read with the standard library ``wave`` module (fast, exact).
- Every other format is decoded with PyAV, which ships its own FFmpeg libraries inside the
  wheel (it comes with faster-whisper).

Audio that neither can read raises :class:`~app.errors.UnsupportedMedia` (HTTP 415).
"""

from __future__ import annotations

import shutil
import wave
from functools import cached_property
from pathlib import Path
from typing import Protocol

import numpy as np

from app.errors import UnsupportedMedia

SAMPLE_RATE = 16_000


def ffmpeg_available() -> bool:
    """True if the ffmpeg binary is on PATH. This service does not need it (PyAV decodes)."""
    return shutil.which("ffmpeg") is not None


class AudioClip(Protocol):
    """Audio given to an ASR backend: 16 kHz mono float32 samples, loaded lazily."""

    @property
    def duration_s(self) -> float: ...

    def samples(self) -> np.ndarray: ...


class ArrayClip:
    """A clip backed by an in-memory array (16 kHz mono float32)."""

    def __init__(self, samples: np.ndarray) -> None:
        self._samples = np.asarray(samples, dtype=np.float32)

    @property
    def duration_s(self) -> float:
        return len(self._samples) / SAMPLE_RATE

    def samples(self) -> np.ndarray:
        return self._samples


class AudioFile:
    """A clip backed by a file. Duration is read without decoding when possible."""

    def __init__(self, path: Path) -> None:
        self.path = path
        self._samples: np.ndarray | None = None

    @cached_property
    def duration_s(self) -> float:
        wav = _wav_duration(self.path)
        if wav is not None:
            return wav
        return _av_duration(self.path)

    def samples(self) -> np.ndarray:
        if self._samples is None:
            self._samples = decode_audio(self.path)
        return self._samples

    def slice(self, start_s: float, end_s: float) -> ArrayClip:
        data = self.samples()
        lo = max(0, int(round(start_s * SAMPLE_RATE)))
        hi = min(len(data), int(round(end_s * SAMPLE_RATE)))
        return ArrayClip(data[lo:hi])


def _open_pcm_wav(path: Path) -> wave.Wave_read | None:
    try:
        wav = wave.open(str(path), "rb")
    except (wave.Error, EOFError, OSError):
        return None
    if wav.getsampwidth() != 2:
        wav.close()
        return None
    return wav


def _wav_duration(path: Path) -> float | None:
    wav = _open_pcm_wav(path)
    if wav is None:
        return None
    with wav:
        rate = wav.getframerate()
        return wav.getnframes() / rate if rate else None


def _av_duration(path: Path) -> float:
    try:
        import av
    except ImportError as exc:  # pragma: no cover - av comes with faster-whisper
        raise UnsupportedMedia("only 16-bit PCM WAV is supported (PyAV is not installed)") from exc
    try:
        with av.open(str(path)) as container:
            if not container.streams.audio:
                raise UnsupportedMedia("the file has no audio stream")
            if container.duration is not None:
                return float(container.duration) / av.time_base
            stream = container.streams.audio[0]
            total = 0.0
            for frame in container.decode(stream):
                total += frame.samples / (frame.sample_rate or SAMPLE_RATE)
            return total
    except UnsupportedMedia:
        raise
    except Exception as exc:  # PyAV raises many error types for bad input
        raise UnsupportedMedia(f"cannot decode audio: {exc}") from exc


def _read_pcm_wav(path: Path) -> np.ndarray | None:
    wav = _open_pcm_wav(path)
    if wav is None:
        return None
    with wav:
        rate, channels = wav.getframerate(), wav.getnchannels()
        raw = wav.readframes(wav.getnframes())
    data = np.frombuffer(raw, dtype="<i2").astype(np.float32) / 32768.0
    if channels > 1:
        data = data.reshape(-1, channels).mean(axis=1)
    if rate != SAMPLE_RATE and len(data):
        # Linear resampling is fine for speech at these rates; PyAV is used for other formats.
        n_out = int(round(len(data) * SAMPLE_RATE / rate))
        x_old = np.linspace(0.0, 1.0, num=len(data), endpoint=False)
        x_new = np.linspace(0.0, 1.0, num=n_out, endpoint=False)
        data = np.interp(x_new, x_old, data).astype(np.float32)
    return data


def _av_decode(path: Path) -> np.ndarray:
    """Decode with PyAV and resample to 16 kHz mono.

    We do not use ``faster_whisper.audio.decode_audio``: faster-whisper 1.2.1 passes
    ``metadata_errors`` to ``av.open``, which PyAV 19 no longer accepts.
    """
    try:
        import av
    except ImportError as exc:  # pragma: no cover - av comes with faster-whisper
        raise UnsupportedMedia("only 16-bit PCM WAV is supported (PyAV is not installed)") from exc
    resampler = av.AudioResampler(format="s16", layout="mono", rate=SAMPLE_RATE)
    parts: list[np.ndarray] = []
    try:
        with av.open(str(path)) as container:
            if not container.streams.audio:
                raise UnsupportedMedia("the file has no audio stream")
            for frame in container.decode(container.streams.audio[0]):
                frame.pts = None  # let the resampler make its own timestamps
                parts.extend(f.to_ndarray().reshape(-1) for f in resampler.resample(frame))
            parts.extend(f.to_ndarray().reshape(-1) for f in resampler.resample(None))
    except UnsupportedMedia:
        raise
    except Exception as exc:  # PyAV raises many error types for bad input
        raise UnsupportedMedia(f"cannot decode audio: {exc}") from exc
    if not parts:
        return np.zeros(0, dtype=np.float32)
    return np.concatenate(parts).astype(np.float32) / 32768.0


def decode_audio(path: Path) -> np.ndarray:
    """Decode a file to 16 kHz mono float32 in [-1, 1]."""
    data = _read_pcm_wav(path)
    if data is not None:
        return data
    return _av_decode(path)
