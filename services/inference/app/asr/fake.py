"""Test backends. They need no model download and always work."""

from __future__ import annotations

import math
from collections.abc import Callable, Sequence

from app.asr.base import DecodeOptions, RawSegment
from app.audio import AudioClip

FAKE_ASR_MODEL = "fake"
FAKE_SEGMENT_S = 5.0


class FakeAsr:
    """The ``fake`` model from docs/CONTRACTS.md section 6.

    For audio of ``d`` seconds, segment ``n`` covers ``[5n, min(5n + 5, d))`` with the text
    ``নমুনা বাক্য {n+1}`` and confidence 1.0. It only reads the duration, never the samples.
    """

    model_id = FAKE_ASR_MODEL
    max_input_s: float | None = None

    @property
    def model_revision(self) -> str | None:
        return None

    def transcribe(self, clip: AudioClip, options: DecodeOptions) -> list[RawSegment]:
        duration = clip.duration_s
        count = math.ceil(duration / FAKE_SEGMENT_S) if duration > 0 else 0
        return [
            RawSegment(
                start_s=n * FAKE_SEGMENT_S,
                end_s=min((n + 1) * FAKE_SEGMENT_S, duration),
                text=f"নমুনা বাক্য {n + 1}",
                confidence=1.0,
            )
            for n in range(count)
        ]


class ScriptedAsr:
    """Returns segments from a function of the clip. For tests of chunking and merging.

    ``script(clip, call_number)`` returns the segments for one call (times relative to the clip).
    """

    def __init__(
        self,
        model_id: str,
        script: Callable[[AudioClip, int], Sequence[RawSegment]],
        max_input_s: float | None = None,
    ) -> None:
        self.model_id = model_id
        self.max_input_s = max_input_s
        self._script = script
        self.calls: list[float] = []  # duration of each clip we were given

    @property
    def model_revision(self) -> str | None:
        return "scripted"

    def transcribe(self, clip: AudioClip, options: DecodeOptions) -> list[RawSegment]:
        self.calls.append(clip.duration_s)
        return list(self._script(clip, len(self.calls) - 1))
