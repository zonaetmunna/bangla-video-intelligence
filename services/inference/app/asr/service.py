"""Run an ASR backend on a file and turn the result into contract segments.

Output segments match ``transcript.schema.json#/$defs/Segment``:
sorted, no overlaps, ``end_s > start_s``, ``idx`` 0..n-1, times rounded to milliseconds,
display text normalised, ``text_norm`` strict, ``lang`` guessed per line (bn, en or mixed).
"""

from __future__ import annotations

import time
from collections.abc import Sequence
from dataclasses import dataclass
from typing import Any, Literal

from app.asr.base import AsrBackend, DecodeOptions, RawSegment
from app.audio import AudioFile
from app.chunking import merge_windows, plan_windows
from bvi_text import detect_lang, normalize_display, normalize_strict


@dataclass(frozen=True)
class ChunkPolicy:
    """When and how to cut long audio before calling the backend."""

    chunk_s: float = 30.0
    overlap_s: float = 5.0
    force_chunk_s: float | None = None  # set by the request: always chunk with this size

    def window_size(self, backend: AsrBackend, duration_s: float) -> float | None:
        """Window length to use, or None to send the whole file in one call."""
        size = self.force_chunk_s
        if size is None and backend.max_input_s is not None and duration_s > backend.max_input_s:
            size = self.chunk_s
        if size is None:
            return None
        if backend.max_input_s is not None:
            size = min(size, backend.max_input_s)
        return size


@dataclass(frozen=True)
class AsrResult:
    model: str
    model_revision: str | None
    language: Literal["bn", "en"]
    duration_s: float
    processing_s: float
    segments: list[dict[str, Any]]

    def to_json(self) -> dict[str, Any]:
        rtf = self.processing_s / self.duration_s if self.duration_s > 0 else 0.0
        return {
            "model": self.model,
            "model_revision": self.model_revision,
            "language": self.language,
            "duration_s": round(self.duration_s, 3),
            "processing_s": round(self.processing_s, 3),
            "rtf": round(rtf, 4),
            "segments": self.segments,
        }


def transcribe_file(
    backend: AsrBackend,
    audio: AudioFile,
    options: DecodeOptions,
    policy: ChunkPolicy,
    offset_s: float = 0.0,
) -> AsrResult:
    started = time.perf_counter()
    duration = audio.duration_s
    window = policy.window_size(backend, duration)
    if window is None:
        raw = backend.transcribe(audio, options)
    else:
        overlap = min(policy.overlap_s, window / 2)
        windows = plan_windows(duration, window, overlap)
        results = [
            [
                seg.shifted(w.start_s)
                for seg in backend.transcribe(audio.slice(w.start_s, w.end_s), options)
            ]
            for w in windows
        ]
        raw = merge_windows(windows, results)
    segments = to_contract_segments(
        raw,
        language=options.language,
        offset_s=offset_s,
        duration_s=duration,
        include_words=options.word_timestamps,
    )
    return AsrResult(
        model=backend.model_id,
        model_revision=backend.model_revision,
        language=options.language,
        duration_s=duration,
        processing_s=time.perf_counter() - started,
        segments=segments,
    )


def _ms(value: float) -> float:
    return round(value, 3)


def to_contract_segments(
    raw: Sequence[RawSegment],
    language: Literal["bn", "en"],
    offset_s: float = 0.0,
    duration_s: float | None = None,
    include_words: bool = False,
) -> list[dict[str, Any]]:
    """Clean backend output into contract segments (times shifted by ``offset_s``)."""
    out: list[dict[str, Any]] = []
    prev_end = 0.0
    for seg in sorted(raw, key=lambda s: (s.start_s, s.end_s)):
        text = normalize_display(seg.text)
        if not text:
            continue
        end = seg.end_s if duration_s is None else min(seg.end_s, duration_s)
        start = _ms(max(seg.start_s + offset_s, prev_end, 0.0))
        end = _ms(end + offset_s)
        if end <= start:
            continue
        item: dict[str, Any] = {
            "idx": len(out),
            "start_s": start,
            "end_s": end,
            "text": text,
            "text_norm": normalize_strict(text),
            "lang": detect_lang(text, default=language),
            "confidence": _clamp01(seg.confidence),
        }
        if seg.avg_logprob is not None:
            item["avg_logprob"] = seg.avg_logprob
        if include_words and seg.words:
            item["words"] = [
                {
                    "w": w.w,
                    "start_s": _ms(max(w.start_s + offset_s, 0.0)),
                    "end_s": _ms(max(w.end_s + offset_s, 0.0)),
                    "p": _clamp01(w.p),
                }
                for w in seg.words
            ]
        out.append(item)
        prev_end = end
    return out


def _clamp01(value: float | None) -> float | None:
    if value is None:
        return None
    return min(1.0, max(0.0, float(value)))
