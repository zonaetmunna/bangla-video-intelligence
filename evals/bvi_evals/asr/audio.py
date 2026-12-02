"""Small audio helpers with no heavy dependencies.

- WAV is read and written with the standard library.
- Other formats (FLAC, MP3, OGG) use PyAV, which comes with faster-whisper.
  PyAV is imported lazily, so the harness works without it for WAV files.
- No ffmpeg binary is needed anywhere in the eval harness.
"""

from __future__ import annotations

import io
import shutil
import wave
from pathlib import Path
from typing import Any

AUDIO_EXTS = (".wav", ".flac", ".mp3", ".ogg", ".opus", ".m4a", ".webm")


def ffmpeg_available() -> bool:
    return shutil.which("ffmpeg") is not None


def duration_of(path: Path) -> float | None:
    """Audio length in seconds, or ``None`` if we cannot read it."""
    if path.suffix.lower() == ".wav":
        try:
            with wave.open(str(path), "rb") as w:
                return w.getnframes() / float(w.getframerate())
        except (wave.Error, EOFError, OSError):
            return None
    try:
        import av  # type: ignore[import-not-found]
    except ImportError:
        return None
    try:
        with av.open(str(path)) as container:
            if container.duration is not None:
                return container.duration / 1_000_000  # av.time_base
            stream = container.streams.audio[0]
            if stream.duration is not None and stream.time_base is not None:
                return float(stream.duration * stream.time_base)
    except Exception:  # noqa: BLE001 - PyAV raises many error types
        return None
    return None


def wav_bytes(samples: Any, sampling_rate: int) -> bytes:
    """Encode mono float samples in [-1, 1] as 16-bit PCM WAV bytes."""
    import numpy as np

    arr = np.asarray(samples, dtype=np.float32).reshape(-1)
    pcm = (np.clip(arr, -1.0, 1.0) * 32767.0).astype("<i2").tobytes()
    buf = io.BytesIO()
    with wave.open(buf, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(int(sampling_rate))
        w.writeframes(pcm)
    return buf.getvalue()


def write_silence_wav(path: Path, seconds: float, sampling_rate: int = 16000) -> None:
    """Write a silent mono WAV file (handy for tests and smoke runs)."""
    frames = int(round(seconds * sampling_rate))
    with wave.open(str(path), "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(sampling_rate)
        w.writeframes(b"\x00\x00" * frames)
